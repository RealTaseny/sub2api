package openai

import (
	"encoding/base64"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestSIWCAuthorizationURL(t *testing.T) {
	// RFC 7636 Appendix B.
	require.Equal(t, "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM", GenerateCodeChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"))
	session := OAuthSession{
		State: GenerateState(), Nonce: GenerateState(), CodeVerifier: GenerateCodeVerifier(),
		ExtAgentHostID: "urn:uuid:server", ClientID: SIWCDynamicClient, RedirectURI: "http://127.0.0.1:1455/auth/callback",
	}
	require.NotEqual(t, session.State, session.Nonce)
	require.GreaterOrEqual(t, len(session.CodeVerifier), 43)
	require.LessOrEqual(t, len(session.CodeVerifier), 128)
	_, err := base64.RawURLEncoding.DecodeString(session.CodeVerifier)
	require.NoError(t, err)
	u, err := url.Parse(session.AuthorizationURL("Sub2API", "untrusted"))
	require.NoError(t, err)
	require.Equal(t, SIWCIssuer+"/api/accounts/authorize", u.Scheme+"://"+u.Host+u.Path)
	q := u.Query()
	for key, want := range map[string]string{
		"client_id": SIWCDynamicClient, "agent_name_hint": "Sub2API", "ext_agent_host_id": session.ExtAgentHostID,
		"state": session.State, "nonce": session.Nonce, "redirect_uri": session.RedirectURI,
		"scope": SIWCScopes, "resource": SIWCAPIBaseURL, "response_type": "code",
		"code_challenge_method": "S256", "code_challenge": GenerateCodeChallenge(session.CodeVerifier),
	} {
		require.Equal(t, want, q.Get(key), key)
	}
	for _, key := range []string{"code_verifier", "login_hint", "prompt", "client_secret"} {
		require.False(t, q.Has(key))
	}
	session.ClientID, session.Consent = "registered", true
	u, err = url.Parse(session.AuthorizationURL("Sub2API", "person@example.invalid"))
	require.NoError(t, err)
	require.Equal(t, "consent", u.Query().Get("prompt"))
	require.Equal(t, "registered", u.Query().Get("client_id"))
	require.Equal(t, "person@example.invalid", u.Query().Get("login_hint"))
	require.False(t, u.Query().Has("agent_name_hint"))
}

func TestSIWCSessionStoreAtomicConsume(t *testing.T) {
	ctx := t.Context()
	server := miniredis.RunT(t)
	newWorker := func(secret string) *SessionStore {
		rdb := redis.NewClient(&redis.Options{Addr: server.Addr()})
		t.Cleanup(func() { _ = rdb.Close() })
		store, err := NewSessionStore(rdb, secret)
		require.NoError(t, err)
		return store
	}
	secret := strings.Repeat("s", 32)
	a, b := newWorker(secret), newWorker(secret)
	otherTenant := newWorker(strings.Repeat("x", 32))
	register := func(state string) string {
		id, err := a.Create(ctx, &OAuthSession{State: state, AccountID: 42, ExpectedSubject: "saved-person",
			CodeVerifier: "private-verifier", Nonce: "private-nonce", ProxyURL: "http://private-proxy", CreatedAt: time.Now()})
		require.NoError(t, err)
		return id
	}
	id, other := register("state"), register("other-state")
	_, err := a.Create(ctx, &OAuthSession{State: "too-late", CreatedAt: time.Now().Add(-SessionTTL)})
	require.ErrorIs(t, err, ErrSessionInvalid)
	_, _, err = b.ConsumeByState(ctx, "unknown")
	require.ErrorIs(t, err, ErrSessionInvalid)
	_, err = b.ConsumeByID(ctx, id, "other-state", 42)
	require.ErrorIs(t, err, ErrSessionInvalid)
	_, err = b.ConsumeByID(ctx, id, "state", 41)
	require.ErrorIs(t, err, ErrSessionInvalid)
	_, err = otherTenant.ConsumeByID(ctx, id, "state", 42)
	require.ErrorIs(t, err, ErrSessionInvalid)
	checkData := func() {
		for _, key := range server.Keys() {
			ciphertext, err := server.Get(key)
			require.NoError(t, err)
			for _, s := range []string{"other-state", other, id, "private-verifier", "private-proxy", "private-nonce", "saved-person", "private-at"} {
				require.NotContains(t, key, s)
				require.NotContains(t, ciphertext, s)
			}
		}
	}
	checkData()
	var winners atomic.Int32
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			var consumeErr error
			if i%2 == 0 {
				_, _, consumeErr = b.ConsumeByState(ctx, "state")
			} else {
				_, consumeErr = a.ConsumeByID(ctx, id, "state", 42)
			}
			if consumeErr == nil {
				winners.Add(1)
			}
		})
	}
	wg.Wait()
	require.Equal(t, int32(1), winners.Load())
	server.FastForward(14 * time.Minute)
	actualID, session, err := b.ConsumeByState(ctx, "other-state")
	require.NoError(t, err)
	require.Equal(t, other, actualID)
	require.Equal(t, "private-verifier", session.CodeVerifier)
	require.NoError(t, b.FinishCallback(ctx, other, map[string]any{"subject": "saved-person", "access_token": "private-at"}))
	require.ErrorIs(t, a.FinishCallback(ctx, other, nil), ErrSessionInvalid)
	status, err := a.Status(ctx, other)
	require.NoError(t, err)
	require.Equal(t, "authorized", status)
	require.LessOrEqual(t, server.TTL(authorizationKey(other)), time.Minute)
	checkData()
	_, _, err = a.ClaimCallback(ctx, other, 0)
	require.ErrorIs(t, err, ErrSessionInvalid)
	session, creds, err := a.ClaimCallback(ctx, other, 42)
	require.NoError(t, err)
	require.Equal(t, "saved-person", creds["subject"])
	require.Empty(t, session.ProxyURL)
	require.Empty(t, session.CodeVerifier)
	_, _, err = b.ClaimCallback(ctx, other, 42)
	require.ErrorIs(t, err, ErrSessionInvalid)
	expires := register("expires")
	server.FastForward(SessionTTL)
	status, err = b.Status(ctx, expires)
	require.NoError(t, err)
	require.Equal(t, "expired", status)
	require.Empty(t, server.Keys())
}

func TestSIWCSessionTamperAndRedisOutage(t *testing.T) {
	db := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: db.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	store, err := NewSessionStore(client, strings.Repeat("s", 32))
	require.NoError(t, err)
	ctx := t.Context()
	first, err := store.Create(ctx, &OAuthSession{State: "one", CreatedAt: time.Now()})
	require.NoError(t, err)
	second, err := store.Create(ctx, &OAuthSession{State: "two", CreatedAt: time.Now()})
	require.NoError(t, err)
	ciphertext, err := db.Get(authorizationKey(first))
	require.NoError(t, err)
	require.NoError(t, db.Set(authorizationKey(second), ciphertext))
	_, err = store.ConsumeByID(ctx, second, "one", 0)
	require.ErrorIs(t, err, ErrSessionInvalid)
	require.NoError(t, db.Set(authorizationKey(second), "broken"))
	_, err = store.ConsumeByID(ctx, second, "two", 0)
	require.ErrorIs(t, err, ErrSessionInvalid)
	_, err = store.ConsumeByID(ctx, first, "one", 0)
	require.NoError(t, err)
	require.NoError(t, client.Close())
	_, err = store.Create(ctx, &OAuthSession{State: "unavailable", CreatedAt: time.Now()})
	require.ErrorIs(t, err, ErrSessionUnavailable)
}

func TestPeekPendingDoesNotConsumeOrRefresh(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	store, err := NewSessionStore(client, strings.Repeat("k", 32))
	require.NoError(t, err)
	ctx := WithSessionAdmin(t.Context(), 1)
	other := WithSessionAdmin(t.Context(), 2)
	session := &OAuthSession{AdminUserID: 1, State: GenerateState(), CreatedAt: time.Now(), AuthURL: SIWCIssuer + "/?private=1", ProxyURL: "https://user:pass@proxy.invalid"}
	id, err := store.Create(ctx, session)
	require.NoError(t, err)
	server.FastForward(time.Minute)
	key := authorizationKey(id)
	ttl := server.TTL(key)
	raw, err := server.Get(key)
	require.NoError(t, err)
	require.NotContains(t, raw, session.AuthURL)
	require.NotContains(t, raw, session.ProxyURL)
	a, err := store.PeekPending(ctx, id)
	require.NoError(t, err)
	a.ProxyURL = ""
	b, err := store.PeekPending(ctx, id)
	require.NoError(t, err)
	require.Equal(t, session.ProxyURL, b.ProxyURL)
	require.Equal(t, session.AuthURL, b.AuthURL)
	require.Equal(t, ttl, server.TTL(key))
	_, err = store.ConsumeByID(other, id, session.State, 0)
	require.ErrorIs(t, err, ErrSessionInvalid)
	_, _, err = store.ConsumeByState(t.Context(), session.State)
	require.NoError(t, err)
	_, err = store.PeekPending(ctx, id)
	require.ErrorIs(t, err, ErrSessionInvalid)
	require.NoError(t, store.FinishCallback(t.Context(), id, map[string]any{"access_token": "test-token"}))
	_, _, err = store.ClaimCallback(other, id, 0)
	require.ErrorIs(t, err, ErrSessionInvalid)
	_, _, err = store.ClaimCallback(ctx, id, 0)
	require.NoError(t, err)
}
