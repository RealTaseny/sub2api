package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type siwcGatewayTokens struct {
	rejected   []string
	refreshErr error
}

func (*siwcGatewayTokens) GetAccessToken(context.Context, *Account) (string, error) {
	return "initial", nil
}

func (t *siwcGatewayTokens) ForceRefreshAccessToken(_ context.Context, _ *Account, rejected string) (string, error) {
	t.rejected = append(t.rejected, rejected)
	return "rotated", t.refreshErr
}

type siwcGatewayTransport func(req *http.Request, proxy string) (*http.Response, error)

func (f siwcGatewayTransport) Do(req *http.Request, proxy string, _ int64, _ int) (*http.Response, error) {
	return f(req, proxy)
}

type siwcGatewayProxyRepo struct {
	ProxyRepository
	proxy *Proxy
}

func (r siwcGatewayProxyRepo) GetByID(_ context.Context, id int64) (*Proxy, error) {
	if id != r.proxy.ID {
		return nil, errors.New("unknown proxy")
	}
	return r.proxy, nil
}

func readyGatewayAccount(id int64) *Account {
	return &Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, GroupIDs: []int64{1}, Credentials: map[string]any{"siwc_state": openai.SIWCStateReady}}
}

func TestSIWCTransportAdmissionRetryBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name            string
		status          int
		detail          string
		refreshErr      error
		sends, terminal int
		code            string
	}{
		{"token exchange", 401, "", nil, 2, 200, ""},
		{"reject rotated token", 401, `{"error":{"code":"unauthorized","message":"not valid"}}`, nil, 2, 401, "unauthorized"},
		{"bad registration", 401, "", infraerrors.BadRequest("chatgpt_client_rejected", "sensitive"), 1, 502, "chatgpt_client_rejected"},
		{"retry refused admission", 503, `{"error":{"code":"subscription_sharing_user_unavailable"}}`, nil, 3, 200, ""},
		{"retry budget exhausted", 503, `{"detail":{"code":"subscription_sharing_usage_unavailable"}}`, nil, 3, 503, "subscription_sharing_usage_unavailable"},
		{"provider outage", 503, `{"error":{"code":"other"}}`, nil, 1, 503, "other"},
		{"usage limit", 429, `{"detail":{"code":"subscription_sharing_usage_limit_exceeded","resets_in_seconds":12}}`, nil, 1, 429, openai.SIWCUsageLimitCode},
		{"no redirects", 307, "sensitive", nil, 1, 502, "invalid_upstream_response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tokens := &siwcGatewayTokens{refreshErr: tc.refreshErr}
			count := 0
			svc := &OpenAIGatewayService{openAITokenProvider: tokens}
			svc.httpUpstream = siwcGatewayTransport(func(req *http.Request, proxy string) (*http.Response, error) {
				count++
				require.LessOrEqual(t, count, tc.sends)
				require.Equal(t, HTTPUpstreamProfileOpenAI, HTTPUpstreamProfileFromContext(req.Context()))
				require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
				require.Equal(t, openai.SIWCAPIBaseURL+"/models?a=%2F&a=1", req.URL.String())
				require.Empty(t, proxy)
				expected := "Bearer initial"
				if tc.status == 401 && count == 2 {
					expected = "Bearer rotated"
				}
				require.Equal(t, expected, req.Header.Get("Authorization"))
				status := tc.status
				if tc.terminal == 200 && count == tc.sends {
					status = 200
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Retry-After": {"0"}}, Body: io.NopCloser(strings.NewReader(tc.detail))}, nil
			})
			resp, failure := svc.sendSIWC(t.Context(), readyGatewayAccount(1), nil, "a=%2F&a=1", nil, "")
			require.Equal(t, tc.sends, count)
			if tc.status == 401 {
				require.Equal(t, []string{"initial"}, tokens.rejected)
			} else {
				require.Empty(t, tokens.rejected)
			}
			if tc.terminal == 200 {
				require.Nil(t, failure)
				require.NoError(t, resp.Body.Close())
				return
			}
			require.NotNil(t, failure)
			require.Equal(t, tc.terminal, failure.Status)
			require.Equal(t, tc.code, failure.Code)
			require.NotContains(t, string(failure.Body()), "sensitive")
			if tc.terminal == 429 {
				require.Contains(t, string(failure.Body()), `"resets_in_seconds":12`)
			}
		})
	}
}

func TestSIWCProxyCredentialsResolvedPerRequest(t *testing.T) {
	p := &Proxy{ID: 4, Protocol: "http", Host: "proxy.test", Port: 8080, Username: "u", Password: "p", Status: StatusActive}
	svc := &OpenAIGatewayService{openAITokenProvider: &siwcGatewayTokens{}, proxyRepo: siwcGatewayProxyRepo{proxy: p}}
	account := readyGatewayAccount(1)
	account.ProxyID = &p.ID
	calls := 0
	svc.httpUpstream = siwcGatewayTransport(func(_ *http.Request, proxy string) (*http.Response, error) {
		calls++
		require.Equal(t, p.URL(), proxy)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"models":[]}`))}, nil
	})
	for _, password := range []string{"first", "rotated"} {
		p.Password = password
		_, failure := svc.SIWCModels(t.Context(), account, nil, nil, "", "")
		require.Nil(t, failure)
		require.Nil(t, account.Proxy)
	}
	expired := time.Now().Add(-time.Second)
	p.ExpiresAt = &expired
	_, failure := svc.SIWCModels(t.Context(), account, nil, nil, "", "")
	require.NotNil(t, failure)
	require.Equal(t, "proxy_unavailable", failure.Code)
	require.NotContains(t, string(failure.Body()), "rotated")
	require.Equal(t, 2, calls)
}

type siwcHeartbeatWriter struct {
	gin.ResponseWriter
	writes []time.Time
}

func (w *siwcHeartbeatWriter) Write(data []byte) (int, error) {
	w.writes = append(w.writes, time.Now())
	return w.ResponseWriter.Write(data)
}

func TestSIWCHeartbeatRequiresUpstreamData(t *testing.T) {
	gin.SetMode(gin.TestMode)
	synctest.Test(t, func(t *testing.T) {
		cfg := &config.Config{Gateway: config.GatewayConfig{StreamKeepaliveInterval: 1, StreamDataIntervalTimeout: 10}}
		svc := &OpenAIGatewayService{cfg: cfg}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
		reader, writer := io.Pipe()
		defer func() { _ = writer.Close(); _ = reader.Close() }()
		result := &OpenAIForwardResult{}
		in := &SIWCInference{Chat: true, SIWCRequest: &openai.SIWCRequest{Stream: true}}
		timed := &siwcHeartbeatWriter{ResponseWriter: c.Writer}
		c.Writer = timed
		started := time.Now()
		go func() {
			defer func() { _ = writer.Close() }()
			time.Sleep(2 * time.Second)
			_, _ = io.WriteString(writer, "data: {\"type\":\"response.in_progress\"}\n\n")
			time.Sleep(1500 * time.Millisecond)
			_, _ = io.WriteString(writer, `data: {"type":"response.failed","response":{"usage":{"input_tokens":12,"output_tokens":5},"error":{"code":"subscription_sharing_usage_limit_exceeded"}}}`+"\n\n")
		}()
		failure := svc.consumeSIWCStream(c, reader, in, result, started)
		require.Equal(t, []time.Time{started.Add(3 * time.Second)}, timed.writes)
		require.Equal(t, ": keep-alive\n\n", rec.Body.String())
		require.NotNil(t, failure)
		require.Equal(t, 429, failure.Status)
		require.Equal(t, 12, result.Usage.InputTokens)
		require.Equal(t, 5, result.Usage.OutputTokens)
		WriteSIWCFailure(c, nil, failure, true)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Body.String(), openai.SIWCUsageLimitCode)
		require.NotContains(t, rec.Body.String(), "[DONE]")
	})
}

func TestSIWCDrainHasTotalBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	synctest.Test(t, func(t *testing.T) {
		svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{StreamDataIntervalTimeout: 2}}}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		c.Request = httptest.NewRequest("POST", "/v1/responses", nil).WithContext(ctx)
		reader, writer := io.Pipe()
		defer func() { _ = writer.Close(); _ = reader.Close() }()
		result := &OpenAIForwardResult{}
		in := &SIWCInference{SIWCRequest: &openai.SIWCRequest{Stream: true}}
		done := make(chan *openai.SIWCError, 1)
		go func() { done <- svc.consumeSIWCStream(c, reader, in, result, time.Now()) }()
		_, err := io.WriteString(writer, ": keep-alive\n\n")
		require.NoError(t, err)
		synctest.Wait()
		cancel()
		synctest.Wait()
		time.Sleep(time.Second)
		_, err = io.WriteString(writer, "data: {\"type\":\"response.in_progress\"}\n\n")
		require.NoError(t, err)
		synctest.Wait()
		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		select {
		case failure := <-done:
			require.NotNil(t, failure)
			require.Equal(t, 504, failure.Status)
		default:
			t.Fatal("progress frames extended the downstream disconnect budget")
		}
		require.True(t, result.ClientDisconnect)
		require.Equal(t, ": keep-alive\n\n", rec.Body.String())
	})
}

func TestSIWCAccountRoutingHonorsGroupAndExplicitAliases(t *testing.T) {
	a, b, c := readyGatewayAccount(1), readyGatewayAccount(2), readyGatewayAccount(3)
	a.GroupIDs = []int64{99}
	b.Priority = 100
	cache := &siwcIsolationCache{pool: []*Account{a, b, c}, account: map[int64]*Account{1: a, 2: b, 3: c}}
	cfg := &config.Config{RunMode: config.RunModeStandard}
	svc := &OpenAIGatewayService{cfg: cfg, schedulerSnapshot: NewSchedulerSnapshotService(cache, nil, nil, nil, cfg)}
	g := &Group{ID: 1, Platform: PlatformOpenAI, Status: StatusActive, ModelRoutingEnabled: true,
		ModelRouting: map[string][]int64{"*": {3}, "gpt-*": {3}, "gpt-5.4-*": {2}, "gpt-5.4-mini": {3}}}
	key := &APIKey{ID: 2, Group: g, GroupID: &g.ID}
	require.Equal(t, []int64{3}, g.GetRoutingAccountIDs("gpt-5.4-mini"))
	for range 20 {
		require.Equal(t, []int64{2}, g.GetRoutingAccountIDs("gpt-5.4-nano"))
	}
	in, err := svc.PrepareSIWCRequest(t.Context(), key, []byte(`{"model":"gpt-5.4-nano","input":"hi"}`), false, "")
	require.NoError(t, err)
	selection, err := svc.SelectSIWCAccount(t.Context(), g.ID, in, nil)
	require.NoError(t, err)
	require.Equal(t, b.ID, selection.Account.ID)
	// An old group snapshot can contain an account removed from that group.
	stale := readyGatewayAccount(b.ID)
	stale.GroupIDs = []int64{8}
	cache.account[b.ID] = stale
	_, err = svc.SelectSIWCAccount(t.Context(), g.ID, in, map[int64]bool{c.ID: true})
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	cache.account[b.ID] = b
	b.Extra = map[string]any{"admin_paused": true}
	_, err = svc.SelectSIWCAccount(t.Context(), g.ID, in, map[int64]bool{c.ID: true})
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
}

func TestSIWCAffinityIsIsolatedPerKey(t *testing.T) {
	svc := &OpenAIGatewayService{}
	g := &Group{ID: 1, Platform: PlatformOpenAI, Status: StatusActive}
	prepare := func(id int64, explicit string) *SIWCInference {
		key := &APIKey{ID: id, Group: g, GroupID: &g.ID}
		in, err := svc.PrepareSIWCRequest(t.Context(), key, []byte(`{"model":"gpt-5.4","input":"hi","prompt_cache_key":"caller-hint"}`), false, explicit)
		require.NoError(t, err)
		return in
	}
	first := prepare(1, "")
	require.NotEqual(t, "caller-hint", first.SessionID)
	require.Equal(t, first.SessionID, prepare(1, "").SessionID)
	require.NotEqual(t, first.SessionID, prepare(2, "").SessionID)
	explicit := prepare(1, "caller-session")
	require.Equal(t, "caller-session", explicit.SessionID)
	require.NotEqual(t, explicit.stickyKey, prepare(2, "caller-session").stickyKey)
}

func TestSIWCModelsExposeOnlyLiveAllowedAliases(t *testing.T) {
	entries, failure := siwcModelCatalog([]byte(`{"object":"list","data":[{"id":"gpt-5.4","instructions":"private"},{"id":"gpt-5.5"}]}`))
	require.Nil(t, failure)
	svc := &OpenAIGatewayService{}
	a := readyGatewayAccount(1)
	a.Credentials["model_mapping"] = map[string]any{"alias": "gpt-5.4", "missing": "not-in-catalog", "other": "gpt-5.5"}
	g := &Group{ID: 1, Platform: PlatformOpenAI, Status: StatusActive, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"alias", "missing"}}}
	visible := svc.projectSIWCModels(t.Context(), a, g, entries)
	require.Len(t, visible, 1)
	require.Equal(t, "alias", visible[0]["id"])
	require.NotContains(t, visible[0], "instructions")
	require.Equal(t, "gpt-5.4", entries[0]["id"])
	_, failure = siwcModelCatalog([]byte(`{"object":"list","data":[{"not_an_id":"x"}]}`))
	require.NotNil(t, failure)
	require.Equal(t, 502, failure.Status)
}

func TestSIWCCodexModelCatalogPreservesMetadataAndAppliesAllowlist(t *testing.T) {
	raw := []byte(`{"models":[{"slug":"gpt-6.3-astra","visibility":"list","context_window":272000,"max_context_window":872000,"tool_mode":"code_mode_only","supported_reasoning_levels":[{"effort":"medium","description":"Balanced"}],"base_instructions":"keep"},{"slug":"codex-auto-review","visibility":"hide"}]}`)
	entries, failure := siwcCodexModelCatalog(raw)
	require.Nil(t, failure)
	require.Len(t, entries, 2)
	require.Equal(t, "code_mode_only", entries[0]["tool_mode"])
	require.Equal(t, "keep", entries[0]["base_instructions"])
	require.Equal(t, "hide", entries[1]["visibility"])

	svc := &OpenAIGatewayService{}
	a := readyGatewayAccount(1)
	a.Credentials["model_mapping"] = map[string]any{"astra-alias": "gpt-6.3-astra"}
	g := &Group{ID: 1, Platform: PlatformOpenAI, Status: StatusActive, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"astra-alias"}}}
	projected := svc.projectSIWCModelsByKey(t.Context(), a, g, entries, "slug")
	require.Len(t, projected, 1)
	require.Equal(t, "astra-alias", projected[0]["slug"])
	require.Equal(t, "code_mode_only", projected[0]["tool_mode"])

	fallback, failure := siwcCodexModelCatalog([]byte(`{"object":"list","data":[{"id":"gpt-5.4","supported_reasoning_levels":["high"]}]}`))
	require.Nil(t, failure)
	require.Len(t, fallback, 1)
	require.Equal(t, "gpt-5.4", fallback[0]["slug"])
	require.Equal(t, "list", fallback[0]["visibility"])
	require.Equal(t, []map[string]any{{"effort": "high", "description": ""}}, fallback[0]["supported_reasoning_levels"])

	_, failure = siwcCodexModelCatalog([]byte(`{"models":[{"visibility":"list"}]}`))
	require.NotNil(t, failure)
	require.Equal(t, 502, failure.Status)
}

func TestSIWCFramesHandleSplitCRLFAndMultilineData(t *testing.T) {
	wire := "\xef\xbb\xbfevent: response.completed\r\ndata: {\"type\":\"response.completed\",\rdata: \"response\":{\"usage\":{\"input_tokens\":12}}}\r\n\r\n"
	ch := make(chan siwcFrame, 4)
	readSIWCFrames(t.Context(), iotest.OneByteReader(strings.NewReader(wire)), nil, ch)
	frame := <-ch
	require.NoError(t, frame.err)
	require.Equal(t, "response.completed", frame.event)
	require.JSONEq(t, `{"type":"response.completed","response":{"usage":{"input_tokens":12}}}`, string(frame.data))
	_, more := <-ch
	require.False(t, more)
}

func TestSIWCProviderErrorsDoNotLeakCredentialsToOps(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	a := readyGatewayAccount(4)
	a.ProxyID = &a.ID
	SetActualOpenAIUpstreamEndpoint(c, "/v1/responses")
	failure := siwcCredentialFailure(infraerrors.BadRequest("chatgpt_client_rejected", "refresh_token=private"))
	RecordSIWCUpstreamFailure(c, a, nil, failure)
	events, ok := c.MustGet(OpsUpstreamErrorsKey).([]*OpsUpstreamErrorEvent)
	require.True(t, ok)
	require.Len(t, events, 1)
	require.Equal(t, GatewayFailureStageAccountAuth, events[0].Stage)
	require.Equal(t, a.ProxyID, events[0].ProxyID)
	require.NotContains(t, events[0].Message, "private")
	require.Empty(t, events[0].UpstreamStatusCode)
}

func TestSIWCTTFTIsIndependentOfCommit(t *testing.T) {
	empty := map[string]any{"item": map[string]any{"type": "message", "content": []any{}}}
	for _, mode := range []bool{true, false} {
		require.False(t, siwcStartsTTFT(empty, "response.in_progress", mode))
		require.False(t, siwcStartsTTFT(empty, "response.failed", mode))
	}
	require.True(t, siwcStartsTTFT(empty, "response.output_item.added", false))
	require.False(t, siwcStartsTTFT(empty, "response.output_item.added", true))
	require.True(t, siwcStartsTTFT(map[string]any{"delta": "text"}, "response.output_text.delta", true))
	require.False(t, siwcStartsTTFT(map[string]any{"delta": ""}, "response.output_text.delta", true))
	full, err := openai.DecodeSIWCObject([]byte(`{"response":{"output":[{"type":"message","content":[{"text":"hi"}]}]}}`))
	require.NoError(t, err)
	require.True(t, siwcStartsTTFT(full, "response.completed", true))
}

func TestSIWCRuntimeCooldownDoesNotShorten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc := &OpenAIGatewayService{}
		account := readyGatewayAccount(17)
		svc.BlockAccountScheduling(account, time.Now().Add(time.Minute), "longer")
		svc.BlockAccountScheduling(account, time.Now().Add(time.Second), "shorter")
		time.Sleep(2 * time.Second)
		require.False(t, svc.siwcEligible(account))
		time.Sleep(time.Minute)
		require.True(t, svc.siwcEligible(account))
		svc.BlockAccountScheduling(account, time.Time{}, "manual")
		svc.BlockAccountScheduling(account, time.Now().Add(time.Second), "observed")
		time.Sleep(time.Minute)
		require.False(t, svc.siwcEligible(account))
		svc.ClearAccountSchedulingBlock(account.ID)
		require.True(t, svc.siwcEligible(account))
	})
}
