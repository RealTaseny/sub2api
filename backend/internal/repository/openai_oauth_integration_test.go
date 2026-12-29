//go:build integration

package repository

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestSIWCConcurrentInstallationsAgreeOnHostID(t *testing.T) {
	ctx := t.Context()
	repo := &settingRepository{client: testEntClient(t)}
	const count = 8
	var ids [count]string
	var failures [count]error
	var wg sync.WaitGroup
	for i := range count {
		wg.Go(func() {
			ids[i], failures[i] = repo.EnsureSIWCHostID(ctx, uuid.New().URN())
		})
	}
	wg.Wait()
	for i := range ids {
		require.NoError(t, failures[i])
		require.Equal(t, ids[0], ids[i])
		require.NotEmpty(t, ids[i])
	}
}

// Only issuer HTTP traffic is stubbed. Exercise real JWT validation, the Redis
// lock and token cache, PostgreSQL CAS + outbox, and a restarted sweeper.
func TestSIWCVerificationOutageAndLateCacheWrite(t *testing.T) {
	ctx := t.Context()
	tx := testEntTx(t)
	repo := newAccountRepositoryWithSQL(tx.Client(), tx, nil)
	cache := NewOAuthTokenCache(testRedis(t))
	account := mustCreateAccount(t, tx.Client(), &service.Account{
		Name: "siwc-jwks-recovery",
		Credentials: map[string]any{
			"_token_version": 1, "siwc_state": "ready", "subject": "person",
			"scope": openai.SIWCDirectScope, "client_id": "issued", "ext_agent_host_id": uuid.New().URN(),
			"access_token": "first", "refresh_token": "rotate", "expires_at": time.Now().Add(time.Hour).Unix(),
		},
	})
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	public, err := private.PublicKey.Bytes()
	require.NoError(t, err)
	encode := base64.RawURLEncoding.EncodeToString
	jwks := fmt.Sprintf(`{"keys":[{"kty":"EC","kid":"ec","crv":"P-256","x":%q,"y":%q}]}`, encode(public[1:33]), encode(public[33:]))
	token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"iss": openai.SIWCIssuer, "aud": "issued", "sub": "person", "exp": time.Now().Add(time.Hour).Unix(),
	})
	token.Header["kid"] = "ec"
	signed, err := token.SignedString(private)
	require.NoError(t, err)
	var grants, lookups atomic.Int32
	client := &http.Client{Transport: siwcTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case "https://auth.openai.com/.well-known/openid-configuration":
			return siwcHTTPResponse(200, `{"issuer":"https://auth.openai.com","token_endpoint":"https://auth.openai.com/api/accounts/oauth/token","jwks_uri":"https://auth.openai.com/.well-known/jwks.json","revocation_endpoint":"https://auth.openai.com/api/accounts/oauth/revoke"}`), nil
		case "https://auth.openai.com/api/accounts/oauth/token":
			grants.Add(1)
			return siwcHTTPResponse(200, fmt.Sprintf(`{"access_token":"second","refresh_token":"rotated","id_token":%q,"expires_in":3600}`, signed)), nil
		case "https://auth.openai.com/.well-known/jwks.json":
			if lookups.Add(1) == 1 {
				return siwcHTTPResponse(503, ""), nil
			}
			return siwcHTTPResponse(200, jwks), nil
		case "https://auth.openai.com/api/accounts/oauth/revoke":
			return siwcHTTPResponse(200, ""), nil
		}
		return nil, fmt.Errorf("unexpected request: %s", req.URL)
	})}
	cfg := new(config.Config)
	cfg.JWT.Secret = strings.Repeat("s", 32)
	newAPI := func() *service.OAuthRefreshAPI {
		issuer := &openaiOAuthService{client: func(string) (*http.Client, error) { return client, nil }}
		return service.NewOAuthRefreshAPI(repo, cache, nil, issuer, cfg)
	}
	api := newAPI()
	provider := service.NewOpenAITokenProvider(repo, cache, api)
	first, err := provider.GetAccessToken(ctx, account)
	require.NoError(t, err)
	require.Equal(t, "first", first)
	key := service.OpenAITokenCacheKey(account)
	oldCache, err := cache.GetAccessToken(ctx, key)
	require.NoError(t, err)
	_, err = api.RefreshAccount(ctx, account)
	require.Error(t, err)
	pending, err := repo.GetByID(ctx, account.ID)
	require.NoError(t, err)
	require.Equal(t, "verifying", pending.GetCredential("siwc_state"))
	require.Equal(t, "rotated", pending.GetCredential("refresh_token"))
	require.Equal(t, int64(2), pending.GetCredentialAsInt64("_token_version"))
	require.False(t, pending.Schedulable)
	_, err = cache.GetAccessToken(ctx, key)
	require.ErrorIs(t, err, redis.Nil)

	// A pre-rotation reader can still put a stale value back after eviction.
	require.NoError(t, cache.SetAccessToken(ctx, key, oldCache, time.Minute))
	_, err = provider.GetAccessToken(ctx, account)
	require.ErrorIs(t, err, service.ErrSIWCNotReady)
	_, err = provider.GetAccessTokenReadOnly(ctx, pending)
	require.ErrorIs(t, err, service.ErrSIWCNotReady)

	disabled := false
	n, err := repo.BulkUpdate(ctx, []int64{account.ID}, service.AccountBulkUpdate{
		Schedulable: &disabled, Credentials: map[string]any{"model_mapping": map[string]any{"alias": "gpt-5.4"}},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	restarted := newAPI()
	sweeper := service.NewTokenRefreshService(restarted, cfg)
	defer sweeper.Stop()
	require.NoError(t, sweeper.RecoverPendingSIWCVerifications(ctx))
	require.Equal(t, int32(1), grants.Load())
	require.Equal(t, int32(2), lookups.Load())
	ready, err := repo.GetByID(ctx, account.ID)
	require.NoError(t, err)
	require.Equal(t, "ready", ready.GetCredential("siwc_state"))
	require.Equal(t, int64(3), ready.GetCredentialAsInt64("_token_version"))
	require.Equal(t, "gpt-5.4", ready.GetMappedModel("alias"))
	require.Equal(t, true, ready.Extra["admin_paused"])
	require.False(t, ready.Schedulable)
	_, err = cache.GetAccessToken(ctx, key)
	require.ErrorIs(t, err, redis.Nil)
	second, err := provider.GetAccessToken(ctx, ready)
	require.NoError(t, err)
	require.Equal(t, "second", second)
	latestCache, err := cache.GetAccessToken(ctx, key)
	require.NoError(t, err)

	applied, err := repo.UpdateOpenAIOAuthTerminalErrorIfCredentialsUnchanged(ctx, account.ID, account.Credentials, nil, map[string]any{"subject": "person", "client_id": "issued"}, "invalid_grant")
	require.NoError(t, err)
	require.False(t, applied, "an error from an older grant cannot revoke the rotated credentials")
	store, err := ProvideSIWCSessionStore(testRedis(t), cfg, tx.Client())
	require.NoError(t, err)
	oauth := service.ProvideOpenAIOAuthService(restarted, nil, cfg, store)
	require.NoError(t, oauth.RevokeAccountTokens(ctx, ready, false))
	_, err = cache.GetAccessToken(ctx, key)
	require.ErrorIs(t, err, redis.Nil)
	require.NoError(t, cache.SetAccessToken(ctx, key, latestCache, time.Minute))
	_, err = provider.GetAccessToken(ctx, ready)
	require.ErrorIs(t, err, service.ErrSIWCNotReady)
	revoked, err := repo.GetByID(ctx, ready.ID)
	require.NoError(t, err)
	require.Equal(t, "reauth_required", revoked.GetCredential("siwc_state"))
	require.Equal(t, "person", revoked.GetCredential("subject"))
	require.Equal(t, "gpt-5.4", revoked.GetMappedModel("alias"))
	require.NotContains(t, revoked.Credentials, "id_token")
	require.NotContains(t, revoked.Credentials, "access_token")
	require.NotContains(t, revoked.Credentials, "refresh_token")
	require.False(t, revoked.Schedulable)
}

// Observe contention on the real Redis lease before letting the issuer
// complete the in-flight grant. Avoid sleeps and process-local serialization.
type observedSIWCLock struct {
	service.OAuthTokenCache
	blocked chan struct{}
	once    sync.Once
}

func (c *observedSIWCLock) AcquireRefreshLock(ctx context.Context, key string, ttl time.Duration) (string, bool, error) {
	owner, acquired, err := c.OAuthTokenCache.AcquireRefreshLock(ctx, key, ttl)
	if err == nil && !acquired {
		c.once.Do(func() { close(c.blocked) })
	}
	return owner, acquired, err
}

type rotatingSIWCIssuer struct {
	service.OpenAIOAuthClient
	started, finish chan struct{}
	revoked         chan string
	rotations       atomic.Int32
}

func (s *rotatingSIWCIssuer) RefreshToken(ctx context.Context, id, refresh, proxy string) (*openai.TokenResponse, error) {
	if s.rotations.Add(1) != 1 || refresh != "before" {
		return nil, fmt.Errorf("repeated rotation")
	}
	close(s.started)
	select {
	case <-s.finish:
		return &openai.TokenResponse{AccessToken: "second", RefreshToken: "after", IDToken: "verified", ExpiresIn: 3600}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (s *rotatingSIWCIssuer) VerifyIDToken(context.Context, string, string, string, string) (*openai.SIWCClaims, error) {
	return &openai.SIWCClaims{RegisteredClaims: jwt.RegisteredClaims{Subject: "person"}}, nil
}
func (s *rotatingSIWCIssuer) RevokeToken(_ context.Context, id, token, hint, proxy string) error {
	s.revoked <- token
	return nil
}

func TestSIWCLogoutSerializesAcrossInstancesWithRotation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	tx := testEntTx(t)
	repo := newAccountRepositoryWithSQL(tx.Client(), tx, nil)
	a := mustCreateAccount(t, tx.Client(), &service.Account{
		Name: "siwc-concurrent-logout",
		Credentials: map[string]any{"_token_version": 1, "siwc_state": "ready", "scope": openai.SIWCDirectScope,
			"client_id": "issued", "ext_agent_host_id": uuid.New().URN(), "subject": "person",
			"access_token": "first", "refresh_token": "before", "expires_at": time.Now().Add(time.Hour).Unix()},
	})
	cfg := new(config.Config)
	cfg.JWT.Secret = strings.Repeat("s", 32)
	cache := NewOAuthTokenCache(testRedis(t))
	contended := &observedSIWCLock{OAuthTokenCache: cache, blocked: make(chan struct{})}
	issuer := &rotatingSIWCIssuer{started: make(chan struct{}), finish: make(chan struct{}), revoked: make(chan string, 1)}
	first := service.NewOAuthRefreshAPI(repo, cache, nil, issuer, cfg)
	second := service.NewOAuthRefreshAPI(repo, contended, nil, issuer, cfg)
	store, err := ProvideSIWCSessionStore(testRedis(t), cfg, tx.Client())
	require.NoError(t, err)
	sessions := service.ProvideOpenAIOAuthService(second, nil, cfg, store)
	refreshed, signedOut := make(chan error, 1), make(chan error, 1)
	go func() { _, err := first.RefreshAccount(ctx, a); refreshed <- err }()
	select {
	case <-issuer.started:
	case err := <-refreshed:
		t.Fatalf("grant call never started: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	go func() { signedOut <- sessions.RevokeAccountTokens(ctx, a, true) }()
	select {
	case <-contended.blocked:
	case err := <-signedOut:
		t.Fatalf("revocation bypassed the lease: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	close(issuer.finish)
	require.NoError(t, <-refreshed)
	require.NoError(t, <-signedOut)
	select {
	case current := <-issuer.revoked:
		require.Equal(t, "after", current)
	case <-ctx.Done():
		t.Fatal("remote refresh token was not revoked")
	}
	_, err = first.RefreshAccount(ctx, a)
	require.ErrorIs(t, err, service.ErrSIWCNotReady)
	require.Equal(t, int32(1), issuer.rotations.Load())
	current, err := repo.GetByID(ctx, a.ID)
	require.NoError(t, err)
	require.False(t, current.Schedulable)
	require.Equal(t, int64(4), current.GetCredentialAsInt64("_token_version"))
	for _, key := range []string{"subject", "client_id", "ext_agent_host_id", "access_token", "refresh_token", "id_token"} {
		require.NotContains(t, current.Credentials, key)
	}
}

// This uses Redis itself to verify the Lua transition and the original login TTL.
func TestSIWCSessionClaimAcrossRedisWorkers(t *testing.T) {
	ctx := t.Context()
	cfg := new(config.Config)
	cfg.JWT.Secret = strings.Repeat("s", 32)
	rdb := testRedis(t)
	first, err := ProvideSIWCSessionStore(rdb, cfg, testEntClient(t))
	require.NoError(t, err)
	second, err := ProvideSIWCSessionStore(rdb, cfg, testEntClient(t))
	require.NoError(t, err)
	session := &openai.OAuthSession{State: "one-time-state", AccountID: 42, ExpectedTokenVersion: 11, ExpectedSubject: "account", CodeVerifier: "secret", CreatedAt: time.Now()}
	id, err := first.Create(ctx, session)
	require.NoError(t, err)
	actual, details, err := second.ConsumeByState(ctx, session.State)
	require.NoError(t, err)
	require.Equal(t, id, actual)
	require.Equal(t, "secret", details.CodeVerifier)
	_, err = first.ConsumeByID(ctx, id, session.State, 42)
	require.ErrorIs(t, err, openai.ErrSessionInvalid)
	require.NoError(t, second.FinishCallback(ctx, id, map[string]any{"subject": "account", "access_token": "new-access"}))
	var wg sync.WaitGroup
	var winners atomic.Int32
	for _, worker := range []*openai.SessionStore{first, second} {
		wg.Go(func() {
			binding, credentials, err := worker.ClaimCallback(ctx, id, 42)
			if err != nil {
				if !errors.Is(err, openai.ErrSessionInvalid) {
					t.Errorf("claim failed: %v", err)
				}
				return
			}
			if binding.ExpectedSubject != "account" || binding.ExpectedTokenVersion != 11 || credentials["access_token"] != "new-access" {
				t.Error("session binding changed")
			}
			winners.Add(1)
		})
	}
	wg.Wait()
	require.Equal(t, int32(1), winners.Load())
	status, err := first.Status(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "expired", status)
}
