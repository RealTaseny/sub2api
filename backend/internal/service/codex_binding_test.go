package service

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/stretchr/testify/require"
)

type planTransport func(*http.Request) (*http.Response, error)

func (fn planTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

type dualRepo struct{ *siwcTestRepo }

func (r dualRepo) UpdateCodexBinding(_ context.Context, a *Account, p map[string]any, clear bool) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	version := a.GetCredentialAsInt64("codex_version")
	if r.account.GetCredentialAsInt64("codex_version") != version {
		return false, nil
	}
	delete(r.account.Credentials, "codex_oauth")
	delete(r.account.Credentials, "codex_state")
	if clear {
		delete(r.account.Extra, "codex_plan")
	}
	maps.Copy(r.account.Credentials, p)
	r.account.Credentials["codex_version"] = version + 1
	return true, nil
}
func (r dualRepo) SaveCodexPlan(_ context.Context, _ int64, _ int64, plan map[string]any) (bool, error) {
	r.account.Extra["codex_plan"] = plan
	return true, nil
}

type dualClient struct {
	*siwcTestClient
	email, workspace string
	rejected         bool
}

func (c *dualClient) ExchangeCode(ctx context.Context, s *openai.OAuthSession, code, id string) (*openai.TokenResponse, error) {
	if id != openai.CodexClientID {
		return c.siwcTestClient.ExchangeCode(ctx, s, code, id)
	}
	return &openai.TokenResponse{AccessToken: "secondary", RefreshToken: "secondary-rt", ExpiresIn: 3600, IDToken: "codex-id"}, nil
}
func (c *dualClient) VerifyIDToken(ctx context.Context, raw, id, nonce, proxy string) (*openai.SIWCClaims, error) {
	if id != openai.CodexClientID {
		return c.siwcTestClient.VerifyIDToken(ctx, raw, id, nonce, proxy)
	}
	v := &openai.SIWCClaims{Email: c.email, EmailVerified: true, Nonce: nonce}
	v.Subject = "pairwise-user"
	v.Auth.AccountID = c.workspace
	return v, nil
}
func (c *dualClient) RefreshCodex(_ context.Context, token, proxy string) (*openai.TokenResponse, error) {
	if c.rejected || token != "secondary-rt" {
		return nil, &openai.OAuthError{Status: 400, Code: "invalid_grant"}
	}
	return &openai.TokenResponse{AccessToken: "refreshed", RefreshToken: "new-rt", IDToken: "codex-id", ExpiresIn: 3600}, nil
}
func TestCodexEnrollmentIsolation(t *testing.T) {
	f := newSIWCTest(t)
	ctx := t.Context()
	f.repo.account.Credentials["email_verified"] = true
	client := &dualClient{siwcTestClient: f.client, email: "account@example.invalid", workspace: "one"}
	f.refresh.client = client
	f.refresh.accountRepo = dualRepo{f.repo}
	begin := func() OpenAIExchangeCodeInput {
		result, err := f.oauth.StartCodex(ctx, 1)
		require.NoError(t, err)
		u, err := url.Parse(result.AuthURL)
		require.NoError(t, err)
		require.Equal(t, "/oauth/authorize", u.Path)
		q := u.Query()
		require.Equal(t, openai.CodexClientID, q.Get("client_id"))
		require.Equal(t, "http://localhost:1455/auth/callback", q.Get("redirect_uri"))
		require.NotEmpty(t, q.Get("nonce"))
		require.NotEmpty(t, q.Get("code_challenge"))
		require.Empty(t, q.Get("resource"))
		return OpenAIExchangeCodeInput{SessionID: result.SessionID, State: q.Get("state"), Code: "code"}
	}
	input := begin()
	_, err := f.oauth.CompleteReauth(ctx, 1, input)
	require.Error(t, err)
	require.Empty(t, f.account().GetCredential("codex_state"))
	client.email = "different@example.invalid"
	_, err = f.oauth.CompleteCodex(ctx, 1, begin())
	require.ErrorIs(t, err, errCodexIdentity)
	client.email = "account@example.invalid"
	input = begin()
	require.NoError(t, f.oauth.CompleteLoopback(ctx, input))
	a, err := f.oauth.CompleteCodex(ctx, 1, OpenAIExchangeCodeInput{SessionID: input.SessionID})
	require.NoError(t, err)
	require.True(t, usableCodex(a, 1))
	require.Equal(t, "old-at", a.GetCredential("access_token"))
	require.Equal(t, "secondary", a.codexGrant().GetCredential("access_token"))
	f.oauth.planHTTP = func(proxy string) (*http.Client, error) {
		require.Empty(t, proxy)
		return &http.Client{Transport: planTransport(func(req *http.Request) (*http.Response, error) {
			require.Equal(t, "https://chatgpt.com/backend-api/wham/usage", req.URL.String())
			require.Equal(t, "GET", req.Method)
			require.Equal(t, "Bearer secondary", req.Header.Get("Authorization"))
			require.Equal(t, "one", req.Header.Get("ChatGPT-Account-ID"))
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"account_id":"one","rate_limit":{"primary_window":{"limit_window_seconds":18000,"used_percent":4}}}`))}, nil
		})}, nil
	}
	a, err = f.oauth.RefreshCodexPlan(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, 4.0, a.QuotaSnapshot()["codex_5h_used_percent"])
	_, err = f.oauth.CompleteCodex(ctx, 1, input)
	require.Error(t, err)
	client.workspace = "different"
	_, err = f.oauth.CompleteCodex(ctx, 1, begin())
	require.ErrorIs(t, err, errCodexIdentity)
	client.workspace = "one"
	a, err = f.refresh.codexAccess(ctx, 1, "secondary")
	require.NoError(t, err)
	require.Equal(t, "refreshed", a.codexGrant().GetCredential("access_token"))
	require.Equal(t, "old-rt", a.GetCredential("refresh_token"))
	require.EqualValues(t, 1, a.GetCredentialAsInt64("_token_version"))
	client.rejected = true
	_, err = f.refresh.codexAccess(ctx, 1, "refreshed")
	require.ErrorIs(t, err, errCodexLogin)
	require.Equal(t, "reauth_required", f.account().GetCredential("codex_state"))
	require.True(t, siwcReady(f.account()))
	_, err = f.oauth.CompleteCodex(ctx, 1, begin())
	require.NoError(t, err)
	pending := begin()
	a, err = f.oauth.DisconnectCodex(ctx, 1)
	require.NoError(t, err)
	require.NotContains(t, a.Credentials, "codex_oauth")
	_, err = f.oauth.CompleteCodex(ctx, 1, pending)
	require.ErrorIs(t, err, errSIWCChanged)
	require.True(t, siwcReady(f.account()))
}

func TestCodexUsagePlanWindows(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	raw := []byte(`{"account_id":"one","rate_limit":{"secondary_window":{"used_percent":0,"limit_window_seconds":18000,"reset_after_seconds":60},"primary_window":{"used_percent":87.5,"limit_window_seconds":604800}}}`)
	plan, err := decodeCodexPlan(raw, "one", now)
	require.NoError(t, err)
	require.Equal(t, 0.0, plan["codex_5h_used_percent"])
	require.Equal(t, 87.5, plan["codex_7d_used_percent"])
	require.Equal(t, now.Add(time.Minute).Format(time.RFC3339), plan["codex_5h_reset_at"])
	_, err = decodeCodexPlan(raw, "two", now)
	require.ErrorIs(t, err, errCodexIdentity)
	_, err = decodeCodexPlan([]byte(`{"rate_limit":{"primary_window":{"limit_window_seconds":18000}}}`), "one", now)
	require.Error(t, err)
}
