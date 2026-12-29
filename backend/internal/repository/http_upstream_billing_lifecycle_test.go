package repository

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type lifecycleUsageLogRepo struct {
	service.UsageLogRepository
	logs []*service.UsageLog
}

func (r *lifecycleUsageLogRepo) Create(ctx context.Context, log *service.UsageLog) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	r.logs = append(r.logs, log)
	return true, nil
}

type lifecycleBillingRepo struct {
	service.UsageBillingRepository
	commands []*service.UsageBillingCommand
}

func (r *lifecycleBillingRepo) Apply(ctx context.Context, cmd *service.UsageBillingCommand) (*service.UsageBillingApplyResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.commands = append(r.commands, cmd)
	return &service.UsageBillingApplyResult{Applied: true}, nil
}

type lifecycleDisconnectedWriter struct {
	gin.ResponseWriter
	disconnect context.CancelFunc
}

func (w *lifecycleDisconnectedWriter) Write([]byte) (int, error) {
	w.disconnect()
	return 0, errors.New("client disconnected")
}

type lifecycleSIWCAccount struct {
	service.AccountRepository
	account *service.Account
}

func (r lifecycleSIWCAccount) GetByID(ctx context.Context, id int64) (*service.Account, error) {
	return r.account, nil
}

type lifecycleTestEndpoint struct {
	upstream service.HTTPUpstream
	url      *url.URL
}

func (u lifecycleTestEndpoint) Do(req *http.Request, proxyURL string, accountID int64, concurrency int) (*http.Response, error) {
	if req.URL.String() != "https://api.openai.com/v1/responses" || req.Header.Get("Authorization") != "Bearer test-token" {
		return nil, errors.New("unexpected SIWC request")
	}
	req.URL.Host = u.url.Host
	req.URL.Scheme = u.url.Scheme
	req.Host = u.url.Host
	return u.upstream.Do(req, proxyURL, accountID, concurrency)
}

// Exercise the real forwarding and RecordUsage services with the real HTTP
// upstream. Only the persistence boundary is replaced: closing an attempt must
// not cancel the detached stream before its final usage reaches billing.
func TestHTTPUpstreamForwardDrainsUsageAfterClientDisconnect(t *testing.T) {
	gin.SetMode(gin.TestMode)
	clientCtx, disconnect := context.WithCancel(t.Context())
	defer disconnect()
	releaseUsage := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseUsage) }) }

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "lifecycle-billing")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n")
		_ = http.NewResponseController(w).Flush()
		select {
		case <-releaseUsage:
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_lifecycle\",\"status\":\"completed\",\"usage\":{\"input_tokens\":17,\"output_tokens\":8,\"total_tokens\":25}}}\n\n")
	}))
	defer srv.Close()
	defer srv.CloseClientConnections()
	defer release()

	cfg := &config.Config{}
	cfg.Default.RateMultiplier = 1
	cfg.Security.URLAllowlist.AllowPrivateHosts = true
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	cfg.Gateway.StreamKeepaliveInterval = 1
	upstream := NewHTTPUpstream(cfg)
	usageRepo := &lifecycleUsageLogRepo{}
	billingRepo := &lifecycleBillingRepo{}

	endpoint, err := url.Parse(srv.URL)
	require.NoError(t, err)
	account := &service.Account{
		ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Status: service.StatusActive, Schedulable: true, Concurrency: 1,
		Credentials: map[string]any{"siwc_state": "ready", "_token_version": 1, "scope": openai.SIWCDirectScope,
			"client_id": "issued", "subject": "user", "ext_agent_host_id": "host", "access_token": "test-token", "refresh_token": "refresh-token", "expires_at": time.Now().Add(time.Hour).Unix()},
	}
	accounts := lifecycleSIWCAccount{account: account}
	svc := service.NewOpenAIGatewayService(
		accounts, usageRepo, billingRepo, nil, nil, nil, nil, cfg, nil, nil,
		service.NewBillingService(cfg, nil), nil, nil, lifecycleTestEndpoint{upstream, endpoint},
		&service.DeferredService{}, service.NewOpenAITokenProvider(accounts, nil, nil), nil, nil, nil, nil, nil, nil,
	)
	body := []byte(`{"model":"gpt-5.4","stream":true,"input":"hello"}`)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(string(body))).WithContext(clientCtx)
	c.Writer = &lifecycleDisconnectedWriter{ResponseWriter: c.Writer, disconnect: disconnect}

	normalized, err := openai.NormalizeSIWCResponses(body, false)
	require.NoError(t, err)
	inference := &service.SIWCInference{SIWCRequest: normalized, Model: "gpt-5.4", MappedModel: "gpt-5.4", SessionID: "billing"}
	type forwardResult struct {
		result *service.OpenAIForwardResult
		err    *openai.SIWCError
	}
	done := make(chan forwardResult, 1)
	go func() {
		result, err := svc.ForwardSIWC(c, account, inference)
		done <- forwardResult{result, err}
	}()
	select {
	case <-clientCtx.Done():
	case got := <-done:
		t.Fatalf("forward returned before downstream disconnect: %v", got.err)
	case <-time.After(5 * time.Second):
		t.Fatal("downstream did not receive the first event")
	}
	release()
	select {
	case got := <-done:
		require.Nil(t, got.err)
		require.NotNil(t, got.result)
		require.Equal(t, 17, got.result.Usage.InputTokens)
		require.Equal(t, 8, got.result.Usage.OutputTokens)
		// RecordUsage must still work with the cancelled downstream context.
		require.NoError(t, svc.RecordUsage(clientCtx, &service.OpenAIRecordUsageInput{
			Result: got.result, APIKey: &service.APIKey{ID: 2},
			User: &service.User{ID: 3}, Account: account,
		}))
	case <-time.After(5 * time.Second):
		t.Fatal("forward did not finish draining usage")
	}
	require.Len(t, billingRepo.commands, 1)
	require.Len(t, usageRepo.logs, 1)
	require.Equal(t, 17, usageRepo.logs[0].InputTokens)
	require.Equal(t, 8, usageRepo.logs[0].OutputTokens)
	require.Greater(t, usageRepo.logs[0].ActualCost, 0.0)
	s, ok := upstream.(*httpUpstreamService)
	require.True(t, ok)
	requireNoUpstreamInFlight(t, s)
	for _, entry := range s.clients {
		entry.client.CloseIdleConnections()
	}
}
