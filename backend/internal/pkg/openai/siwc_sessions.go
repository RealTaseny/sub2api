package openai

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

var (
	ErrSessionInvalid     = errors.New("invalid or expired SIWC session")
	ErrSessionUnavailable = errors.New("SIWC session storage unavailable")
)

// A worker that claims the callback may differ from the one that initiated
// login or the one handling the administrator's poll. A single encrypted value
// holds the entire authorization, with atomic transitions and a fixed Redis TTL.
type SessionStore struct {
	client *redis.Client
	cipher cipher.AEAD
	idKey  []byte
}

type sessionAdminKey struct{}

// WithSessionAdmin binds a sign-in to the authenticated administrator. The
// separate, unauthenticated loopback listener can exchange but cannot claim it.
func WithSessionAdmin(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, sessionAdminKey{}, id)
}

func SessionAdmin(ctx context.Context) int64 {
	id, _ := ctx.Value(sessionAdminKey{}).(int64)
	return id
}

func (a *authorization) ownedBy(ctx context.Context) bool {
	return a.Session.AdminUserID == 0 || a.Session.AdminUserID == SessionAdmin(ctx)
}

type authorization struct {
	Session     OAuthSession
	Status      string
	Credentials map[string]any
}

func NewSessionStore(client *redis.Client, secret string) (*SessionStore, error) {
	if client == nil || len(secret) < 32 {
		return nil, ErrSessionUnavailable
	}
	// Bootstrap supplies the same persistent secret to all workers. Derive
	// independent keys for signing the session identifier and sealing the value.
	key, err := hkdf.Key(sha256.New, []byte(secret), nil, "sub2api/siwc/authorization/v1", 64)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key[:32])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &SessionStore{client: client, cipher: aead, idKey: key[32:]}, nil
}

// The browser receives both the public state and a separate, unpredictable
// identifier. Knowing just the state from a redirect cannot claim a login.
func (s *SessionStore) id(state string) string {
	mac := hmac.New(sha256.New, s.idKey)
	_, _ = mac.Write([]byte(state))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func authorizationKey(id string) string {
	digest := sha256.Sum256([]byte(id))
	return "openai:siwc:authorization:" + base64.RawURLEncoding.EncodeToString(digest[:])
}

func (s *SessionStore) seal(key string, a *authorization) (string, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return "", ErrSessionUnavailable
	}
	nonce := make([]byte, s.cipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", ErrSessionUnavailable
	}
	return string(s.cipher.Seal(nonce, nonce, raw, []byte(key))), nil
}

func (s *SessionStore) Create(ctx context.Context, session *OAuthSession) (string, error) {
	if session == nil || session.State == "" {
		return "", ErrSessionInvalid
	}
	id := s.id(session.State)
	key := authorizationKey(id)
	payload, err := s.seal(key, &authorization{Session: *session, Status: "pending"})
	if err != nil {
		return "", err
	}
	ttl := time.Until(session.CreatedAt.Add(SessionTTL))
	if ttl < time.Millisecond || ttl > SessionTTL {
		return "", ErrSessionInvalid
	}
	created, err := s.client.SetNX(ctx, key, payload, ttl).Result()
	if err != nil {
		return "", ErrSessionUnavailable
	}
	if !created {
		return "", ErrSessionInvalid
	}
	return id, nil
}

func (s *SessionStore) read(ctx context.Context, id string) (*authorization, string, error) {
	if len(id) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return nil, "", ErrSessionInvalid
	}
	key := authorizationKey(id)
	raw, err := s.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return nil, "", ErrSessionInvalid
	}
	if err != nil {
		return nil, "", ErrSessionUnavailable
	}
	n := s.cipher.NonceSize()
	if len(raw) < n+s.cipher.Overhead() {
		return nil, "", ErrSessionInvalid
	}
	data, err := s.cipher.Open(nil, []byte(raw[:n]), []byte(raw[n:]), []byte(key))
	var a authorization
	if err != nil || json.Unmarshal(data, &a) != nil {
		return nil, "", ErrSessionInvalid
	}
	if time.Since(a.Session.CreatedAt) >= SessionTTL {
		return nil, "", ErrSessionInvalid
	}
	return &a, raw, nil
}

var commitAuthorization = redis.NewScript(`
if redis.call('GET',KEYS[1]) ~= ARGV[1] then return 0 end
if ARGV[2] == '' then return redis.call('DEL',KEYS[1]) end
redis.call('SET',KEYS[1],ARGV[2],'KEEPTTL')
return 1
`)

// Losing the comparison means another worker already consumed or expired the
// record. Never retry the issuer grant or extend the original login window.
func (s *SessionStore) commit(ctx context.Context, id, previous string, next *authorization) error {
	key := authorizationKey(id)
	var payload string
	var err error
	if next != nil {
		payload, err = s.seal(key, next)
		if err != nil {
			return err
		}
	}
	result, err := commitAuthorization.Run(ctx, s.client, []string{key}, previous, payload).Int()
	if err != nil {
		return ErrSessionUnavailable
	}
	if result != 1 {
		return ErrSessionInvalid
	}
	return nil
}

// PeekPending returns a decrypted snapshot without consuming it or renewing
// its TTL. Only trusted server code may use the returned authorization data.
func (s *SessionStore) PeekPending(ctx context.Context, id string) (*OAuthSession, error) {
	a, _, err := s.read(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.Status != "pending" {
		return nil, ErrSessionInvalid
	}
	return &a.Session, nil
}

func (s *SessionStore) Status(ctx context.Context, id string) (string, error) {
	a, _, err := s.read(ctx, id)
	if errors.Is(err, ErrSessionInvalid) {
		return "expired", nil
	}
	if err != nil {
		return "", err
	}
	if !a.ownedBy(ctx) {
		return "expired", nil
	}
	if a.Status == "exchanging" {
		return "pending", nil
	}
	return a.Status, nil
}

func (s *SessionStore) consume(ctx context.Context, id, state string, accountID *int64) (*OAuthSession, error) {
	a, raw, err := s.read(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.Status != "pending" || state == "" || subtle.ConstantTimeCompare([]byte(a.Session.State), []byte(state)) != 1 ||
		(accountID != nil && (!a.ownedBy(ctx) || a.Session.AccountID != *accountID)) {
		return nil, ErrSessionInvalid
	}
	var next *authorization
	if accountID == nil {
		// Strip PKCE and proxy secrets immediately. Retain just the immutable
		// account binding needed to claim a locally completed authorization.
		session := a.Session
		next = &authorization{Status: "exchanging", Session: OAuthSession{
			AdminUserID: session.AdminUserID, Codex: session.Codex, ExpectedCodexVersion: session.ExpectedCodexVersion,
			CreatedAt: session.CreatedAt, AccountID: session.AccountID, ProxyID: session.ProxyID,
			ExpectedTokenVersion: session.ExpectedTokenVersion, ExpectedClientID: session.ExpectedClientID,
			ExpectedSubject: session.ExpectedSubject,
		}}
	}
	if err := s.commit(ctx, id, raw, next); err != nil {
		return nil, err
	}
	return &a.Session, nil
}

func (s *SessionStore) ConsumeByID(ctx context.Context, id, state string, accountID int64) (*OAuthSession, error) {
	return s.consume(ctx, id, state, &accountID)
}

func (s *SessionStore) ConsumeByState(ctx context.Context, state string) (string, *OAuthSession, error) {
	id := s.id(state)
	session, err := s.consume(ctx, id, state, nil)
	if err != nil {
		return "", nil, err
	}
	return id, session, nil
}

func (s *SessionStore) FinishCallback(ctx context.Context, id string, credentials map[string]any) error {
	a, raw, err := s.read(ctx, id)
	if err != nil {
		return err
	}
	if a.Status != "exchanging" {
		return ErrSessionInvalid
	}
	a.Status = "failed"
	if credentials != nil {
		a.Credentials = credentials
		a.Status = "authorized"
	}
	return s.commit(ctx, id, raw, a)
}

func (s *SessionStore) ClaimCallback(ctx context.Context, id string, accountID int64) (*OAuthSession, map[string]any, error) {
	a, raw, err := s.read(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if a.Status != "authorized" || !a.ownedBy(ctx) || a.Session.AccountID != accountID {
		return nil, nil, ErrSessionInvalid
	}
	if err := s.commit(ctx, id, raw, nil); err != nil {
		return nil, nil, err
	}
	return &a.Session, a.Credentials, nil
}
