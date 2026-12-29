package repository

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type siwcTransport func(*http.Request) (*http.Response, error)

func (fn siwcTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func siwcHTTPResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func TestSIWCOAuthHTTPContract(t *testing.T) {
	ctx := context.Background()
	var requests []url.Values
	discovery := 0
	client := &http.Client{Transport: siwcTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "https", req.URL.Scheme)
		require.Equal(t, "auth.openai.com", req.URL.Host)
		if req.Method == http.MethodGet {
			discovery++
			require.Equal(t, "/.well-known/openid-configuration", req.URL.Path)
			return siwcHTTPResponse(200, `{"issuer":"https://auth.openai.com","token_endpoint":"https://auth.openai.com/api/accounts/oauth/token","jwks_uri":"https://auth.openai.com/.well-known/jwks.json","revocation_endpoint":"https://auth.openai.com/api/accounts/oauth/revoke"}`), nil
		}
		require.Equal(t, http.MethodPost, req.Method)
		require.Equal(t, "application/x-www-form-urlencoded", req.Header.Get("Content-Type"))
		require.Empty(t, req.Header.Get("Authorization"))
		require.Empty(t, req.URL.RawQuery)
		require.NoError(t, req.ParseForm())
		requests = append(requests, req.PostForm)
		if req.URL.Path == "/api/accounts/oauth/revoke" {
			return siwcHTTPResponse(200, ""), nil
		}
		require.Equal(t, "/api/accounts/oauth/token", req.URL.Path)
		return siwcHTTPResponse(200, `{"access_token":"access","refresh_token":"rotation","id_token":"id","scope":"openid chatgpt.tokens.use.direct","expires_in":3600,"earliest_refresh_at":123.45}`), nil
	})}
	backend := &openaiOAuthService{client: func(proxyURL string) (*http.Client, error) {
		require.Equal(t, "http://proxy.invalid:3128", proxyURL)
		return client, nil
	}}
	session := &openai.OAuthSession{ClientID: openai.SIWCDynamicClient, CodeVerifier: "verifier", RedirectURI: "http://127.0.0.1:1455/auth/callback", ProxyURL: "http://proxy.invalid:3128"}
	issued, err := backend.ExchangeCode(ctx, session, "code", "registered")
	require.NoError(t, err)
	require.Equal(t, "rotation", issued.RefreshToken)
	require.True(t, openai.HasDirectScope(*issued.Scope))
	require.InDelta(t, 123.45, issued.EarliestRefreshAt, 0.0001)
	_, err = backend.RefreshToken(ctx, "registered", "rotation", session.ProxyURL)
	require.NoError(t, err)
	require.NoError(t, backend.RevokeToken(ctx, "registered", "rotation", "refresh_token", session.ProxyURL))
	require.Equal(t, 1, discovery)
	require.Equal(t, []url.Values{
		{"client_id": {"registered"}, "code": {"code"}, "grant_type": {"authorization_code"}, "code_verifier": {"verifier"}, "redirect_uri": {session.RedirectURI}, "resource": {openai.SIWCAPIBaseURL}},
		{"client_id": {"registered"}, "grant_type": {"refresh_token"}, "refresh_token": {"rotation"}, "resource": {openai.SIWCAPIBaseURL}},
		{"client_id": {"registered"}, "token": {"rotation"}, "token_type_hint": {"refresh_token"}},
	}, requests)
	_, err = backend.ExchangeCode(ctx, session, "code", openai.SIWCDynamicClient)
	require.Error(t, err)
	require.Len(t, requests, 3)
}

func TestSIWCOAuthErrorsAreSanitized(t *testing.T) {
	for raw, want := range map[string]string{
		`{"error":"invalid_grant","error_description":"secret-value"}`: "invalid_grant",
		`{"error":{"code":"invalid_client","message":"secret-value"}}`: "invalid_client",
		`{"error":"secret-value"}`:                                     "oauth_request_failed",
		"secret-value":                                                 "oauth_request_failed",
	} {
		client := &http.Client{Transport: siwcTransport(func(*http.Request) (*http.Response, error) {
			return siwcHTTPResponse(400, raw), nil
		})}
		_, err := postOAuthForm(context.Background(), client, "https://auth.openai.com/api/accounts/oauth/token", url.Values{"client_id": {"client"}})
		var oauthErr *openai.OAuthError
		require.True(t, errors.As(err, &oauthErr))
		require.Equal(t, want, oauthErr.Code)
		require.NotContains(t, err.Error(), "secret-value")
	}
}

func TestSIWCOwnerTokenLock(t *testing.T) {
	ctx := context.Background()
	instance := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: instance.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	cache := NewOAuthTokenCache(rdb)
	const key = "openai:account:1"
	first, ok, err := cache.AcquireRefreshLock(ctx, key, 1500*time.Millisecond)
	require.NoError(t, err)
	require.True(t, ok)
	require.NotEmpty(t, first)
	require.Equal(t, 1500*time.Millisecond, instance.TTL(oauthRefreshLockKeyPrefix+key))
	_, ok, err = cache.AcquireRefreshLock(ctx, key, time.Minute)
	require.NoError(t, err)
	require.False(t, ok)
	instance.FastForward(2 * time.Second)
	second, ok, err := cache.AcquireRefreshLock(ctx, key, time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	require.NotEqual(t, first, second)
	require.NoError(t, cache.ReleaseRefreshLock(ctx, key, first))
	require.Equal(t, second, rdb.Get(ctx, oauthRefreshLockKeyPrefix+key).Val())
	require.NoError(t, cache.ReleaseRefreshLock(ctx, key, second))
	require.False(t, instance.Exists(oauthRefreshLockKeyPrefix+key))
}

func TestCodexTokenContract(t *testing.T) {
	calls := 0
	client := &openaiOAuthService{client: func(proxy string) (*http.Client, error) {
		return &http.Client{Transport: siwcTransport(func(req *http.Request) (*http.Response, error) {
			require.Equal(t, "https://auth.openai.com/oauth/token", req.URL.String())
			require.NoError(t, req.ParseForm())
			require.Equal(t, openai.CodexClientID, req.PostForm.Get("client_id"))
			require.NotContains(t, req.PostForm, "resource")
			if calls == 0 {
				require.Equal(t, "verifier", req.PostForm.Get("code_verifier"))
				require.Equal(t, "http://localhost:1455/auth/callback", req.PostForm.Get("redirect_uri"))
			} else {
				require.Equal(t, "refresh", req.PostForm.Get("refresh_token"))
			}
			calls++
			return siwcHTTPResponse(200, `{"access_token":"new","expires_in":1000}`), nil
		})}, nil
	}}
	session := &openai.OAuthSession{Codex: true, CodeVerifier: "verifier", RedirectURI: "http://localhost:1455/auth/callback"}
	_, err := client.ExchangeCode(t.Context(), session, "code", openai.CodexClientID)
	require.NoError(t, err)
	_, err = client.RefreshCodex(t.Context(), "refresh", "")
	require.NoError(t, err)
	require.Equal(t, 2, calls)
}
