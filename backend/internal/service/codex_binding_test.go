package service

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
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

type codexOnlyCreateRepo struct {
	created *Account
	groups  []AccountGroup
}

func (r *codexOnlyCreateRepo) CreateWithAccountGroups(_ context.Context, account *Account, groups []AccountGroup) error {
	cp := *account
	cp.ID = 7
	account.ID = 7
	r.created = &cp
	r.groups = groups
	return nil
}

type codexOnlyAccountRepo struct {
	dualRepo
	bulkUpdated bool
}

func (r *codexOnlyAccountRepo) GetByIDs(_ context.Context, ids []int64) ([]*Account, error) {
	if len(ids) == 1 && r.account.ID == ids[0] {
		cp := r.account
		return []*Account{&cp}, nil
	}
	return nil, nil
}

func (r *codexOnlyAccountRepo) BulkUpdate(_ context.Context, ids []int64, _ AccountBulkUpdate) (int64, error) {
	r.bulkUpdated = true
	return int64(len(ids)), nil
}

func TestCodexOnlyStandaloneCreateAndReconnect(t *testing.T) {
	f := newSIWCTest(t)
	ctx := t.Context()
	client := &dualClient{siwcTestClient: f.client, email: "team@example.invalid", workspace: "ws-team"}
	f.refresh.client = client

	authResult, err := f.oauth.GenerateCodexAuthURL(ctx, nil)
	require.NoError(t, err)
	u, err := url.Parse(authResult.AuthURL)
	require.NoError(t, err)
	q := u.Query()
	require.Equal(t, openai.CodexClientID, q.Get("client_id"))

	cb := OpenAIExchangeCodeInput{SessionID: authResult.SessionID, State: q.Get("state"), Code: "codex-code"}
	require.NoError(t, f.oauth.CompleteLoopback(ctx, cb))
	creds, _, err := f.oauth.CompleteNewAccount(ctx, OpenAIExchangeCodeInput{SessionID: authResult.SessionID}, nil)
	require.NoError(t, err)
	require.Equal(t, "codex_only", creds["siwc_state"])
	require.Equal(t, "ready", creds["codex_state"])

	createRepo := &codexOnlyCreateRepo{}
	accRepo := &codexOnlyAccountRepo{dualRepo: dualRepo{f.repo}}
	admin := &adminServiceImpl{
		accountRepo:         accRepo,
		accountCreationRepo: createRepo,
	}

	// Reject codex_only without ready codex_state.
	_, err = admin.CreateAccount(ctx, &CreateAccountInput{
		Name:                 "bad-codex-only",
		Platform:             PlatformOpenAI,
		Type:                 AccountTypeOAuth,
		Credentials:          map[string]any{"siwc_state": "codex_only"},
		SkipDefaultGroupBind: true,
	})
	require.ErrorIs(t, err, ErrSIWCNotReady)

	// Standalone Codex OAuth creation succeeds as active + schedulable.
	account, err := admin.CreateAccount(ctx, &CreateAccountInput{
		Name:                 "team@example.invalid",
		Platform:             PlatformOpenAI,
		Type:                 AccountTypeOAuth,
		Credentials:          creds,
		SkipDefaultGroupBind: true,
	})
	require.NoError(t, err)
	require.Equal(t, StatusActive, account.Status)
	require.True(t, account.Schedulable)
	require.Empty(t, account.ErrorMessage)
	require.Equal(t, "codex_only", account.Extra["siwc_migration_state"])
	require.True(t, account.IsSchedulable())
	require.True(t, usableCodex(account, account.ID))

	// Wire the created codex_only account into the repo and verify plan refresh & reconnect.
	f.repo.account = *account
	f.refresh.accountRepo = accRepo
	f.oauth.planHTTP = func(string) (*http.Client, error) {
		return &http.Client{Transport: planTransport(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"account_id":"ws-team","rate_limit":{"primary_window":{"limit_window_seconds":18000,"used_percent":12}}}`))}, nil
		})}, nil
	}
	refreshed, err := f.oauth.RefreshCodexPlan(ctx, account.ID)
	require.NoError(t, err)
	require.Equal(t, 12.0, refreshed.QuotaSnapshot()["codex_5h_used_percent"])

	// Reconnecting Codex on an existing codex_only account works.
	reconn, err := f.oauth.StartCodex(ctx, account.ID)
	require.NoError(t, err)
	ru, err := url.Parse(reconn.AuthURL)
	require.NoError(t, err)
	reconnected, err := f.oauth.CompleteCodex(ctx, account.ID, OpenAIExchangeCodeInput{
		SessionID: reconn.SessionID,
		State:     ru.Query().Get("state"),
		Code:      "codex-code-2",
	})
	require.NoError(t, err)
	require.Equal(t, "ready", reconnected.GetCredential("codex_state"))
	require.Equal(t, "codex_only", reconnected.GetCredential("siwc_state"))

	// BulkUpdateAccounts allows Schedulable=true and Status=active when codex_state=ready.
	enable := true
	res, err := admin.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{
		AccountIDs:  []int64{account.ID},
		Schedulable: &enable,
		Status:      StatusActive,
	})
	require.NoError(t, err)
	require.Equal(t, 1, res.Success)
	require.True(t, accRepo.bulkUpdated)

	// Without ready codex_state, Schedulable=true is rejected.
	f.repo.account.Credentials["codex_state"] = "reauth_required"
	_, err = admin.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{
		AccountIDs:  []int64{account.ID},
		Schedulable: &enable,
	})
	require.ErrorIs(t, err, ErrSIWCNotReady)
}

type codexRoutingTestRepo struct {
	dualRepo
	list []Account
}

func (r *codexRoutingTestRepo) ListSchedulableByGroupIDAndPlatform(_ context.Context, _ int64, _ string) ([]Account, error) {
	out := make([]Account, len(r.list))
	copy(out, r.list)
	return out, nil
}

func TestCodexOnlySchedulingPriorityInferenceModelsAndFingerprint(t *testing.T) {
	f := newSIWCTest(t)
	ctx := t.Context()

	siwcAcc := Account{
		ID:          1,
		Name:        "siwc-primary",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Priority:    50,
		Concurrency: 5,
		GroupIDs:    []int64{10},
		Credentials: map[string]any{
			"siwc_state":        "ready",
			"_token_version":    int64(1),
			"client_id":         "siwc_client",
			"subject":           "siwc-sub",
			"ext_agent_host_id": "host-1",
			"scope":             openai.SIWCScopes,
			"access_token":      "siwc-token",
			"refresh_token":     "siwc-rt",
			"expires_at":        time.Now().Add(time.Hour).Unix(),
		},
		Extra: map[string]any{},
	}
	codexAcc := Account{
		ID:          2,
		Name:        "team-codex-only",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Priority:    1, // higher priority number-wise than SIWC, yet SIWC must still be chosen first
		Concurrency: 5,
		GroupIDs:    []int64{10},
		Credentials: map[string]any{
			"siwc_state":    "codex_only",
			"codex_state":   "ready",
			"codex_version": int64(1),
			"codex_oauth": map[string]any{
				"subject":       "team-sub",
				"workspace":     "ws-team",
				"access_token":  "codex-access-token",
				"refresh_token": "codex-rt",
				"expires_at":    time.Now().Add(time.Hour).Unix(),
			},
		},
		Extra: map[string]any{},
	}
	f.repo.account = codexAcc
	routingRepo := &codexRoutingTestRepo{dualRepo: dualRepo{f.repo}, list: []Account{codexAcc, siwcAcc}}
	f.refresh.accountRepo = routingRepo

	var seenRequests []*http.Request
	var seenBodies []map[string]any
	upstream := siwcGatewayTransport(func(r *http.Request, _ string) (*http.Response, error) {
		seenRequests = append(seenRequests, r)
		if r.URL.Path == codexModelsEndpoint {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(
					`{"models":[{"slug":"gpt-5.4","display_name":"GPT-5.4","visibility":"list","supported_in_api":true}]}`,
				)),
			}, nil
		}
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		seenBodies = append(seenBodies, body)
		sse := strings.Join([]string{
			`event: response.output_text.delta`,
			`data: {"type":"response.output_text.delta","delta":"hello codex"}`,
			``,
			`event: response.completed`,
			`data: {"type":"response.completed","response":{"id":"resp_codex_1","model":"gpt-5.4","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello codex"}]}],"usage":{"input_tokens":5,"output_tokens":3}}}`,
			``,
			``,
		}, "\n")
		return &http.Response{
			StatusCode: http.StatusOK,
			Header: http.Header{
				"Content-Type":                 []string{"text/event-stream"},
				"X-Codex-Primary-Used-Percent": []string{"25"},
				"X-Codex-Primary-Window-Minutes": []string{"300"},
			},
			Body: io.NopCloser(strings.NewReader(sse)),
		}, nil
	})

	svc := &OpenAIGatewayService{
		accountRepo:  routingRepo,
		codexRefresh: f.refresh,
		httpUpstream: upstream,
		cfg:          &config.Config{},
	}

	// 1. Scheduling prefers SIWC over codex_only even when codex_only has lower Priority value.
	req, err := openai.NormalizeSIWCResponses([]byte(`{"model":"gpt-5.4","input":[{"role":"system","content":"be brief"},{"role":"user","content":"hi"}]}`), false)
	require.NoError(t, err)
	in := &SIWCInference{SIWCRequest: req, Model: "gpt-5.4", MappedModel: "gpt-5.4", SessionID: "sess-1"}
	sel, err := svc.SelectSIWCAccount(ctx, 10, in, map[int64]bool{})
	require.NoError(t, err)
	require.Equal(t, siwcAcc.ID, sel.Account.ID)

	// 2. When SIWC is excluded (e.g. 429 failover), scheduler falls back to codex_only.
	selFallback, err := svc.SelectSIWCAccount(ctx, 10, in, map[int64]bool{siwcAcc.ID: true})
	require.NoError(t, err)
	require.Equal(t, codexAcc.ID, selFallback.Account.ID)

	// 3. ForwardSIWC routes codex_only to chatgpt.com/backend-api/codex/responses.
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)
	res, failure := svc.ForwardSIWC(c, selFallback.Account, in)
	require.Nil(t, failure)
	require.Equal(t, codexEndpoint, res.UpstreamEndpoint)
	require.Equal(t, 5, res.Usage.InputTokens)
	require.Equal(t, 3, res.Usage.OutputTokens)
	require.Len(t, seenRequests, 1)
	require.Equal(t, "chatgpt.com", seenRequests[0].URL.Host)
	require.Equal(t, codexEndpoint, seenRequests[0].URL.Path)
	require.Equal(t, "Bearer codex-access-token", seenRequests[0].Header.Get("Authorization"))
	require.Equal(t, "ws-team", seenRequests[0].Header.Get("ChatGPT-Account-ID"))
	require.Equal(t, codexCLIOriginator, seenRequests[0].Header.Get("Originator"))
	require.Equal(t, "responses=experimental", seenRequests[0].Header.Get("OpenAI-Beta"))
	require.Len(t, seenBodies, 1)
	require.Equal(t, "", seenBodies[0]["instructions"])
	require.Equal(t, false, seenBodies[0]["store"])
	require.Equal(t, true, seenBodies[0]["stream"])
	inputItems, _ := seenBodies[0]["input"].([]any)
	firstItem, _ := inputItems[0].(map[string]any)
	require.Equal(t, "developer", firstItem["role"])

	// 4. SIWCModels routes codex_only to chatgpt.com/backend-api/codex/models.
	modelsResp, modelFailure := svc.SIWCModels(ctx, selFallback.Account, nil, nil, "", "")
	require.Nil(t, modelFailure)
	require.Contains(t, string(modelsResp.Body), `"gpt-5.4"`)
	require.Equal(t, codexModelsEndpoint, seenRequests[1].URL.Path)
	require.NotEmpty(t, seenRequests[1].URL.Query().Get("client_version"))

	// 5. AccountTestService model discovery and fingerprint probe work for codex_only.
	tokens := NewOpenAITokenProvider(routingRepo, nil, f.refresh)
	testSvc := NewAccountTestService(routingRepo, nil, tokens, upstream)
	discovered, err := testSvc.FetchOpenAIAccountModels(ctx, &codexAcc)
	require.NoError(t, err)
	require.Len(t, discovered, 1)
	require.Equal(t, "gpt-5.4", discovered[0].ID)

	fpOut, err := testSvc.Fingerprint(ctx, codexAcc.ID, "gpt-5.4", "Say hello")
	require.NoError(t, err)
	require.Equal(t, "hello codex", fpOut.Text)
	require.Equal(t, "gpt-5.4", fpOut.MappedModel)
	require.Equal(t, 3, fpOut.OutputTokens)
}
