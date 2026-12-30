package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type siwcGatewayAccounts struct {
	service.AccountRepository
	accounts []service.Account
	limited  []int64
}

func (r *siwcGatewayAccounts) ListSchedulableByGroupIDAndPlatform(_ context.Context, id int64, platform string) ([]service.Account, error) {
	if id != 1 || platform != service.PlatformOpenAI {
		return nil, errors.New("wrong group or platform")
	}
	return r.accounts, nil
}

func (r *siwcGatewayAccounts) GetByID(_ context.Context, id int64) (*service.Account, error) {
	for _, a := range r.accounts {
		if a.ID == id {
			// The scheduler carries no secrets. Authentication must obtain
			// verified SIWC credentials from the repository.
			codex := a.GetCredential("codex_state")
			if a.IsCodexOnly() {
				a.Credentials = map[string]any{"siwc_state": "codex_only"}
			} else {
				a.Credentials = map[string]any{"siwc_state": "ready", "client_id": "client", "subject": "user", "ext_agent_host_id": "host", "scope": openai.SIWCDirectScope,
					"expires_at": time.Now().Add(2 * time.Hour).Unix(), "access_token": "secret", "refresh_token": "refresh", "_token_version": 1}
			}
			if codex == "ready" {
				a.Credentials["codex_state"] = "ready"
				a.Credentials["codex_oauth"] = map[string]any{"subject": "user", "workspace": "w1", "access_token": "image-key", "refresh_token": "image-rt", "expires_at": time.Now().Add(time.Hour).Unix()}
			}
			return &a, nil
		}
	}
	return nil, service.ErrAccountNotFound
}

func (r *siwcGatewayAccounts) SetRateLimited(_ context.Context, id int64, until time.Time) error {
	if until.After(time.Now()) {
		r.limited = append(r.limited, id)
	}
	return nil
}

type siwcGatewayUpstream struct {
	t        *testing.T
	requests []*http.Request
	accounts []int64
	bodies   []map[string]any
	replies  []string
}

func (u *siwcGatewayUpstream) Do(req *http.Request, proxy string, id int64, _ int) (*http.Response, error) {
	require.Empty(u.t, proxy)
	require.True(u.t, service.HTTPUpstreamRedirectsDisabled(req.Context()))
	require.Equal(u.t, service.HTTPUpstreamProfileOpenAI, service.HTTPUpstreamProfileFromContext(req.Context()))
	require.Equal(u.t, "identity", req.Header.Get("Accept-Encoding"))
	if req.URL.Host == "chatgpt.com" {
		require.Contains(u.t, []string{"/backend-api/codex/responses", "/backend-api/codex/images/generations", "/backend-api/codex/images/edits"}, req.URL.Path)
		require.Equal(u.t, "Bearer image-key", req.Header.Get("Authorization"))
		require.Equal(u.t, "w1", req.Header.Get("ChatGPT-Account-ID"))
		require.Empty(u.t, req.Header.Get("Cookie"))
		require.Empty(u.t, req.Header.Get("OpenAI-Organization"))
		var body map[string]any
		require.NoError(u.t, json.NewDecoder(req.Body).Decode(&body))
		if req.URL.Path == "/backend-api/codex/responses" {
			require.Equal(u.t, true, body["stream"])
			require.Equal(u.t, false, body["store"])
		} else {
			require.Equal(u.t, "gpt-image-2", body["model"])
			require.Equal(u.t, "a lake", body["prompt"])
			require.NotContains(u.t, body, "tools")
		}
		u.bodies = append(u.bodies, body)
		u.accounts = append(u.accounts, id)
		u.requests = append(u.requests, req)
		require.GreaterOrEqual(u.t, len(u.replies), len(u.requests))
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(u.replies[len(u.requests)-1]))}, nil
	}
	require.Equal(u.t, "Bearer secret", req.Header.Get("Authorization"))
	require.Empty(u.t, req.Header.Get("Cookie"))
	require.Empty(u.t, req.Header.Get("OpenAI-Organization"))
	require.Equal(u.t, "beta-value", req.Header.Get("OpenAI-Beta"))
	require.Equal(u.t, "client-key", req.Header.Get("Idempotency-Key"))
	if req.Method == http.MethodPost {
		require.Equal(u.t, openai.SIWCAPIBaseURL+"/responses", req.URL.String())
		var body map[string]any
		require.NoError(u.t, json.NewDecoder(req.Body).Decode(&body))
		require.Equal(u.t, body["prompt_cache_key"], req.Header.Get("Session-Id"))
		require.NotEmpty(u.t, req.Header.Get("Session-Id"))
		require.Equal(u.t, false, body["store"])
		require.Equal(u.t, true, body["stream"])
		u.bodies = append(u.bodies, body)
	} else {
		require.Equal(u.t, "https://api.openai.com/v1/models", req.URL.Scheme+"://"+req.URL.Host+req.URL.Path)
	}
	require.Less(u.t, len(u.requests), len(u.replies), "unexpected resend")
	reply := u.replies[len(u.requests)]
	u.requests = append(u.requests, req)
	u.accounts = append(u.accounts, id)
	h := http.Header{}
	h.Set("X-OAI-Request-ID", "req-1")
	h.Set("X-RateLimit-Remaining-Tokens", "100")
	h.Set("Set-Cookie", "private")
	if strings.Contains(reply, openai.SIWCUsageLimitCode) {
		h.Set("Retry-After", "120")
	}
	return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(reply))}, nil
}

type siwcGatewayBilling struct {
	service.UsageBillingRepository
	cmds []*service.UsageBillingCommand
}

func (r *siwcGatewayBilling) Apply(_ context.Context, cmd *service.UsageBillingCommand) (*service.UsageBillingApplyResult, error) {
	r.cmds = append(r.cmds, cmd)
	return &service.UsageBillingApplyResult{Applied: true}, nil
}

type siwcGatewayLogs struct {
	service.UsageLogRepository
	entries []*service.UsageLog
}

func (r *siwcGatewayLogs) Create(_ context.Context, log *service.UsageLog) (bool, error) {
	r.entries = append(r.entries, log)
	return true, nil
}

type siwcBillingCache struct{ service.BillingCache }

func (*siwcBillingCache) GetUserBalance(context.Context, int64) (float64, error)  { return 50, nil }
func (*siwcBillingCache) DeductUserBalance(context.Context, int64, float64) error { return nil }
func (*siwcBillingCache) GetUserPlatformQuotaCache(context.Context, int64, string) (*service.UserPlatformQuotaCacheEntry, bool, error) {
	return nil, false, nil
}

type siwcGatewayHarness struct {
	router   *gin.Engine
	accounts *siwcGatewayAccounts
	upstream *siwcGatewayUpstream
	billing  *siwcGatewayBilling
	logs     *siwcGatewayLogs
}

type siwcGatewaySessions struct {
	service.GatewayCache
	accounts map[string]int64
}

func (s *siwcGatewaySessions) GetSessionAccountID(_ context.Context, _ int64, key string) (int64, error) {
	if id, ok := s.accounts[key]; ok {
		return id, nil
	}
	return 0, service.ErrStickySessionNotFound
}

func (s *siwcGatewaySessions) SetSessionAccountID(_ context.Context, _ int64, key string, id int64, _ time.Duration) error {
	s.accounts[key] = id
	return nil
}

func testSIWCGateway(t *testing.T, n int, replies ...string) *siwcGatewayHarness {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{}
	cfg.Default.RateMultiplier = 1
	cfg.Gateway.MaxBodySize = 1 << 20
	cfg.Gateway.MaxAccountSwitches = 3
	r := &siwcGatewayAccounts{}
	for i := range n {
		r.accounts = append(r.accounts, service.Account{ID: int64(i + 1), Priority: i + 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
			Status: service.StatusActive, Schedulable: true, GroupIDs: []int64{1}, Credentials: map[string]any{"siwc_state": "ready", "_token_version": 1}})
	}
	upstream := &siwcGatewayUpstream{t: t, replies: replies}
	billing := &siwcGatewayBilling{}
	logs := &siwcGatewayLogs{}
	cache := service.NewBillingCacheService(&siwcBillingCache{}, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(cache.Stop)
	concurrency := service.NewConcurrencyService(&helperConcurrencyCacheStub{})
	rates := service.NewRateLimitService(r, nil, nil)
	sessions := &siwcGatewaySessions{accounts: make(map[string]int64)}
	gateway := service.NewOpenAIGatewayService(r, logs, billing, nil, nil, nil, sessions, cfg, nil, concurrency,
		service.NewBillingService(cfg, nil), rates, cache, upstream, &service.DeferredService{}, service.NewOpenAITokenProvider(r, nil, service.NewOAuthRefreshAPI(r, nil, nil, nil, cfg)), nil, nil, nil, nil, nil, nil)
	handler := NewOpenAIGatewayHandler(gateway, concurrency, cache, nil, nil, nil, nil, nil, cfg)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		gid := int64(1)
		key := &service.APIKey{ID: 42, UserID: 7, GroupID: &gid, User: &service.User{ID: 7, Balance: 50}, Group: &service.Group{ID: gid, Status: service.StatusActive, Platform: service.PlatformOpenAI, RateMultiplier: 1}}
		c.Set(string(middleware.ContextKeyAPIKey), key)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
	})
	router.POST("/v1/images/generations", handler.Images)
	router.POST("/v1/images/edits", handler.Images)
	router.POST(EndpointResponses, handler.Responses)
	router.POST(EndpointChatCompletions, handler.ChatCompletions)
	router.GET(EndpointModels, handler.Models)
	router.GET(EndpointModels+"/:model", handler.Models)
	return &siwcGatewayHarness{router: router, accounts: r, upstream: upstream, billing: billing, logs: logs}
}

func (h *siwcGatewayHarness) request(path, body string) *httptest.ResponseRecorder {
	method := http.MethodPost
	if body == "" {
		method = http.MethodGet
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer downstream")
	req.Header.Set("Cookie", "client-private")
	req.Header.Set("OpenAI-Organization", "private-org")
	req.Header.Set("OpenAI-Beta", "beta-value")
	req.Header.Set("Idempotency-Key", "client-key")
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

const siwcLimitFrame = `data: {"type":"response.failed","response":{"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"limit"}}}` + "\n\n"
const siwcLimitWithUsage = `data: {"type":"response.failed","response":{"usage":{"input_tokens":100,"output_tokens":10,"input_tokens_details":{"cached_tokens":50}},"error":{"code":"subscription_sharing_usage_limit_exceeded"}}}` + "\n\n"
const siwcOutput = `data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Hello"}]}}` + "\n\n" +
	`event: response.completed` + "\r\n" + `data: {"type":"response.completed","response":{"id":"res1","model":"gpt-5.4","status":"completed","output":[],"usage":{"input_tokens":100,"output_tokens":10,"total_tokens":110}}}` + "\r\n\r\n"

func TestSIWCGatewayCommitAndBilling(t *testing.T) {
	for _, tc := range []struct {
		name, frame     string
		status, charges int
		retry           bool
	}{
		{"uncommitted", siwcLimitWithUsage, 429, 0, false},
		{"switched", siwcLimitFrame, 200, 1, true},
		{"heartbeat", ": ping\n\n" + siwcLimitFrame, 200, 0, false},
		{"heartbeat billable", ": ping\n\n" + siwcLimitWithUsage, 200, 1, false},
		{"delta billable", `data: {"type":"response.output_text.delta","delta":"a","output_index":0,"content_index":0}` + "\n\n" + siwcLimitWithUsage, 200, 1, false},
		{"truncated", `data: {"type":"response.in_progress","response":{"usage":{"input_tokens":100,"output_tokens":10}}}` + "\n\n", 200, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 2
			if tc.status == 429 {
				n = 1
			}
			replies := []string{tc.frame}
			if tc.retry {
				replies = append(replies, siwcOutput)
			}
			h := testSIWCGateway(t, n, replies...)
			w := h.request(EndpointResponses, `{"model":"gpt-5.4","input":"Hi","stream":true}`)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			require.Len(t, h.upstream.requests, len(replies))
			require.Len(t, h.billing.cmds, tc.charges)
			require.Len(t, h.logs.entries, tc.charges)
			if tc.name != "truncated" {
				require.Equal(t, []int64{1}, h.accounts.limited)
			}
			if tc.retry {
				require.Equal(t, []int64{1, 2}, h.upstream.accounts)
				require.Contains(t, w.Body.String(), "Hello")
				require.NotContains(t, w.Body.String(), openai.SIWCUsageLimitCode)
			} else if tc.status == 429 {
				require.Equal(t, "false", w.Header().Get("X-Should-Retry"))
				require.Contains(t, w.Body.String(), openai.SIWCUsageLimitCode)
			} else {
				require.Contains(t, w.Body.String(), "event: error")
				require.NotContains(t, w.Body.String(), "[DONE]")
			}
			if tc.charges > 0 {
				cmd := h.billing.cmds[0]
				require.Equal(t, "req-1", cmd.RequestID)
				require.NotEmpty(t, cmd.RequestFingerprint)
				require.Equal(t, 100, cmd.InputTokens+cmd.CacheReadTokens)
				require.Equal(t, 10, cmd.OutputTokens)
				require.Positive(t, cmd.BalanceCost)
			}
		})
	}
}

func TestSIWCGatewayResponsesAndChat(t *testing.T) {
	for _, tc := range []struct{ path, body, want string }{
		{EndpointResponses, `{"model":"gpt-5.4","input":"hi","temperature":0.9}`, `"output":[{`},
		{EndpointChatCompletions, `{"model":"gpt-5.4","messages":[{"role":"user","content":"hi"}],"temperature":0.2}`, `"content":"Hello"`},
		{EndpointChatCompletions, `{"model":"gpt-5.4","messages":[{"role":"user","content":"hi"}],"temperature":0.2,"stream":true,"stream_options":{"include_usage":true}}`, "data: [DONE]"},
	} {
		h := testSIWCGateway(t, 1, siwcOutput)
		w := h.request(tc.path, tc.body)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), tc.want)
		require.Contains(t, w.Body.String(), "Hello")
		require.Equal(t, "temperature", w.Header().Get("X-SIWC-Ignored-Params"))
		require.Equal(t, "req-1", w.Header().Get("X-Request-Id"))
		require.Empty(t, w.Header().Get("Set-Cookie"))
		require.NotContains(t, h.upstream.bodies[0], "temperature")
		require.Len(t, h.billing.cmds, 1)
		require.Len(t, h.logs.entries, 1)
	}
	h := testSIWCGateway(t, 1)
	w := h.request(EndpointResponses, `{"model":"gpt-5.4","previous_response_id":"other"}`)
	require.Equal(t, 400, w.Code)
	require.Empty(t, h.upstream.requests)
}

func TestSIWCGatewayModels(t *testing.T) {
	const catalog = `{"models":[{"slug":"gpt-5.4","visibility":"list","supported_reasoning_levels":[{"effort":"high","description":"Deep"}],"tool_mode":"code_mode_only","instructions":"private"},{"slug":"hidden","visibility":"hide"}]}`
	h := testSIWCGateway(t, 1, catalog, catalog, catalog, catalog, catalog, catalog)
	w := h.request(EndpointModels+"?limit=5", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, "limit=5", h.upstream.requests[0].URL.RawQuery)
	require.Contains(t, w.Body.String(), `"supported_reasoning_levels":["high"]`)
	require.NotContains(t, w.Body.String(), "private")
	require.NotContains(t, w.Body.String(), "hidden")
	w = h.request(EndpointModels+"/gpt-5.4?limit=8", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Empty(t, h.upstream.requests[1].URL.RawQuery)
	require.Contains(t, w.Body.String(), `"id":"gpt-5.4"`)
	w = h.request(EndpointModels+"/hidden", "")
	require.Equal(t, http.StatusNotFound, w.Code)
	w = h.request(EndpointModels+"?client_version=0.180.0", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, "client_version=0.180.0", h.upstream.requests[3].URL.RawQuery)
	require.Contains(t, w.Body.String(), `"models":[`)
	require.Contains(t, w.Body.String(), `"slug":"gpt-5.4"`)
	require.Contains(t, w.Body.String(), `"tool_mode":"code_mode_only"`)
	require.Contains(t, w.Body.String(), `"effort":"high"`)
	require.Contains(t, w.Body.String(), `"slug":"hidden"`)
	w = h.request(EndpointModels+"?format=codex", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Empty(t, h.upstream.requests[4].URL.RawQuery)
	require.Contains(t, w.Body.String(), `"models":[`)
	w = h.request(EndpointModels+"/gpt-5.4?client_version=0.180.0", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Empty(t, h.upstream.requests[5].URL.RawQuery)
	require.Contains(t, w.Body.String(), `"id":"gpt-5.4"`)
	require.Empty(t, h.billing.cmds)
}

func TestSIWCModelRetrievalSelectsMatchingAccount(t *testing.T) {
	const catalog = `{"models":[{"slug":"gpt-5.4","visibility":"list"}]}`
	h := testSIWCGateway(t, 2, catalog)
	for i, name := range []string{"first", "second"} {
		h.accounts.accounts[i].Credentials["model_mapping"] = map[string]any{name: "gpt-5.4"}
	}
	w := h.request(EndpointModels+"/second", "")
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, []int64{2}, h.upstream.accounts)
	require.Contains(t, w.Body.String(), `"id":"second"`)
	w = h.request(EndpointModels+"/unconfigured", "")
	require.Equal(t, 404, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "model_not_found")
	require.Len(t, h.upstream.accounts, 1)
}

const codexImageReply = `data: {"type":"codex.rate_limits","rate_limits":{"primary":{"used_percent":27,"window_minutes":300}}}

data: {"type":"response.image_generation_call.partial_image","partial_image_index":0,"partial_image_b64":"AA=="}

data: {"type":"response.output_item.done","output_index":0,"item":{"type":"image_generation_call","id":"ig_123","result":"YWJj","size":"1024x1024"}}

data: {"type":"response.completed","response":{"id":"img_response","output":[],"tool_usage":{"image_gen":{"input_tokens":12,"output_tokens":33}}}}

`

func TestDualAuthorizationRoutes(t *testing.T) {
	t.Setenv("SUB2API_IMAGES_MAIN_MODEL", "driver")
	for _, tc := range []struct{ path, body, want string }{
		{"/v1/images/generations", `{"model":"gpt-image-2","prompt":"a lake"}`, `"b64_json":"YWJj"`},
		{"/v1/images/edits", `{"image":"data:image/png;base64,YWJj","prompt":"a lake","stream":true}`, "event: image_edit.completed"},
		{"/v1/responses", `{"model":"gpt-5.4","input":"a lake","tools":[{"type":"image_generation"}]}`, `"result":"YWJj"`},
	} {
		reply := codexImageReply
		endpoint := "/backend-api/codex/responses"
		if tc.path == "/v1/images/generations" {
			reply = `{"data":[{"b64_json":"YWJj"}],"usage":{"input_tokens":12,"output_tokens":33}}`
			endpoint = "/backend-api/codex/images/generations"
		}
		if tc.path == "/v1/images/edits" {
			reply = `data: {"type":"image_generation.partial_image","b64_json":"AA=="}

data: {"type":"image_generation.completed","b64_json":"YWJj","usage":{"input_tokens":12,"output_tokens":33}}

`
			endpoint = "/backend-api/codex/images/edits"
		}
		h := testSIWCGateway(t, 2, reply, siwcOutput)
		missing := h.request(tc.path, tc.body)
		require.Equal(t, 503, missing.Code, missing.Body.String())
		require.Contains(t, missing.Body.String(), "codex_login_required")
		require.Empty(t, h.upstream.requests)
		h.accounts.accounts[1].Credentials["codex_state"] = "ready"
		w := h.request(tc.path, tc.body)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), tc.want)
		require.NotContains(t, w.Body.String(), "codex.rate_limits")
		require.Equal(t, []int64{2}, h.upstream.accounts)
		require.Len(t, h.logs.entries, 1)
		require.Equal(t, 1, h.logs.entries[0].ImageCount)
		require.Equal(t, 33, h.logs.entries[0].ImageOutputTokens)
		require.Equal(t, tc.path, *h.logs.entries[0].InboundEndpoint)
		require.Equal(t, endpoint, *h.logs.entries[0].UpstreamEndpoint)
		if tc.path == "/v1/images/edits" {
			require.NotEmpty(t, h.upstream.bodies[0]["images"])
		}
		if tc.path == "/v1/images/edits" {
			require.Contains(t, w.Body.String(), "image_edit.partial_image")
		}
		w = h.request("/v1/responses", `{"model":"gpt-5.4","input":[{"role":"user","content":[{"type":"input_image","image_url":"https://example.com/image.png"}]}]}`)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Len(t, h.upstream.requests, 2)
		require.Equal(t, "api.openai.com", h.upstream.requests[1].URL.Host)
	}
}

func TestResponsesRoutesImageGenerationHistory(t *testing.T) {
	for _, tc := range []struct {
		name, input, options string
		codex                bool
	}{
		{"completed generation", `[{"type":"image_generation_call","id":"ig_123","status":"completed","result":"YWJj"},{"role":"user","content":"Describe the changes"}]`, "", true},
		{"completed edit with tools disabled", `[{"type":"image_generation_call","id":"ig_123","action":"edit"},{"role":"user","content":"Summarize the edit"}]`, `,"tools":[{"type":"image_generation"}],"tool_choice":"none"`, true},
		{"image call reference with another tool forced", `[{"type":"item_reference","id":"ig_123"}]`, `,"tools":[{"type":"function","name":"caption"}],"tool_choice":{"type":"function","name":"caption"}`, true},
		{"image call reference by ID", `[{"id":"ig_123"}]`, "", true},
		{"image tool allowed", `"Draw a lake"`, `,"tools":[{"type":"image_generation"},{"type":"web_search"}],"tool_choice":{"type":"allowed_tools","mode":"auto","tools":[{"type":"image_generation"}]}`, true},
		{"image tool excluded", `"Find a lake"`, `,"tools":[{"type":"image_generation"},{"type":"web_search"}],"tool_choice":{"type":"allowed_tools","mode":"auto","tools":[{"type":"web_search"}]}`, false},
		{"vision with image tool disabled", `[{"role":"user","content":[{"type":"input_image","image_url":"https://example.com/lake.png"}]}]`, `,"tools":[{"type":"image_generation"}],"tool_choice":"none"`, false},
		{"ordinary reference and text mentioning image calls", `[{"type":"item_reference","id":"msg_123"},{"role":"user","content":"What is image_generation_call ig_123?"}]`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := testSIWCGateway(t, 2, siwcOutput)
			body := `{"model":"gpt-5.4","input":` + tc.input + tc.options + `}`
			if tc.codex {
				w := h.request(EndpointResponses, body)
				require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
				require.Contains(t, w.Body.String(), "codex_login_required")
				require.Empty(t, h.upstream.requests)
			}
			h.accounts.accounts[1].Credentials["codex_state"] = "ready"
			w := h.request(EndpointResponses, body)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), "Hello")
			require.Len(t, h.upstream.requests, 1)
			if tc.codex {
				require.Equal(t, int64(2), h.upstream.accounts[0])
				require.Equal(t, "/backend-api/codex/responses", h.upstream.requests[0].URL.Path)
				require.Equal(t, h.upstream.bodies[0]["prompt_cache_key"], h.upstream.requests[0].Header.Get("Session-Id"))
			} else {
				require.Equal(t, int64(1), h.upstream.accounts[0])
				require.Equal(t, "api.openai.com", h.upstream.requests[0].URL.Host)
			}
			// Only images in the new response count as generated output.
			require.Len(t, h.logs.entries, 1)
			require.Zero(t, h.logs.entries[0].ImageCount)
			if strings.HasPrefix(tc.input, "[") {
				forwarded, err := json.Marshal(h.upstream.bodies[0]["input"])
				require.NoError(t, err)
				require.JSONEq(t, tc.input, string(forwarded))
			}
		})
	}
}

func TestResponsesImageFollowUpKeepsCodexAccount(t *testing.T) {
	h := testSIWCGateway(t, 3, codexImageReply, siwcOutput, siwcOutput)
	h.accounts.accounts[1].Credentials = map[string]any{"siwc_state": "codex_only", "codex_state": "ready"}
	h.accounts.accounts[2].Credentials["codex_state"] = "ready"
	const prefix = `{"model":"gpt-5.4","prompt_cache_key":"same-session",`
	w := h.request(EndpointResponses, prefix+`"input":"Draw a lake","tools":[{"type":"image_generation"}]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, []int64{2}, h.upstream.accounts)

	// A text turn and a change in priority should not displace the original
	// Codex workspace when the next turn references its image.
	w = h.request(EndpointResponses, prefix+`"input":"Hello"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	h.accounts.accounts[2].Priority = 0
	w = h.request(EndpointResponses, prefix+`"stream":true,"input":[{"role":"system","content":"Be concise"},{"type":"item_reference","id":"ig_123"},{"role":"user","content":"Describe it"}]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "response.completed")
	require.Equal(t, []int64{2, 1, 2}, h.upstream.accounts)
	require.Equal(t, "api.openai.com", h.upstream.requests[1].URL.Host)
	require.Equal(t, "/backend-api/codex/responses", h.upstream.requests[2].URL.Path)
	require.NotEmpty(t, h.upstream.requests[0].Header.Get("Session-Id"))
	require.Equal(t, h.upstream.requests[0].Header.Get("Session-Id"), h.upstream.requests[2].Header.Get("Session-Id"))
	input := h.upstream.bodies[2]["input"].([]any)
	require.Equal(t, "developer", input[0].(map[string]any)["role"])
	require.Equal(t, "ig_123", input[1].(map[string]any)["id"])
	require.Len(t, h.logs.entries, 3)
	require.Equal(t, 1, h.logs.entries[0].ImageCount)
	require.Zero(t, h.logs.entries[2].ImageCount)
}

func TestSIWCResumeAfterModelSwitch(t *testing.T) {
	for _, tc := range []struct{ options, effort string }{
		{"", "medium"},
		{`,"reasoning":{"effort":"low"}`, "low"},
	} {
		h := testSIWCGateway(t, 1, siwcOutput)
		body := `{"model":"gpt-6.3-astra","input":[{"type":"configuration_update","reasoning":{"effort":"high"}},{"role":"user","content":"continue"},{"type":"configuration_update","reasoning":{"effort":"medium"}},{"role":"user","content":"resume"}]` + tc.options + `}`
		w := h.request(EndpointResponses, body)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Len(t, h.upstream.requests, 1)
		require.Equal(t, "api.openai.com", h.upstream.requests[0].URL.Host)
		sent := h.upstream.bodies[0]
		require.Equal(t, map[string]any{"effort": tc.effort}, sent["reasoning"])
		require.Equal(t, []any{map[string]any{"role": "user", "content": "continue"}, map[string]any{"role": "user", "content": "resume"}}, sent["input"])
	}
}
