//go:build integration

package repository

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/server/routes"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

// GatewayRoutingSuite 测试网关路由相关的数据库查询
// 验证账户选择和分流逻辑在真实数据库环境下的行为
type GatewayRoutingSuite struct {
	suite.Suite
	ctx         context.Context
	client      *dbent.Client
	accountRepo *accountRepository
}

func (s *GatewayRoutingSuite) SetupTest() {
	s.ctx = context.Background()
	tx := testEntTx(s.T())
	s.client = tx.Client()
	s.accountRepo = newAccountRepositoryWithSQL(s.client, tx, nil)
}

func TestGatewayRoutingSuite(t *testing.T) {
	suite.Run(t, new(GatewayRoutingSuite))
}

func (s *GatewayRoutingSuite) TestOnlyReadySIWCAccountsAreScheduled() {
	g := mustCreateGroup(s.T(), s.client, &service.Group{Name: "siwc-pool", Platform: service.PlatformOpenAI, Status: service.StatusActive})
	var ready, unbound int64
	for _, tc := range []struct {
		name, state, status string
		paused              bool
	}{
		{"verified", "ready", service.StatusActive, false},
		{"no-registration", "", service.StatusActive, false},
		{"rotating", "verifying", service.StatusActive, false},
		{"consent", "consent_required", service.StatusActive, false},
		{"revoked", "reauth_required", service.StatusActive, false},
		{"inactive", "ready", service.StatusDisabled, false},
		{"paused", "ready", service.StatusActive, true},
		{"unbound", "ready", service.StatusActive, false},
	} {
		account := mustCreateAccount(s.T(), s.client, &service.Account{Name: tc.name, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
			Status: tc.status, Schedulable: true, Credentials: map[string]any{"siwc_state": tc.state}, Extra: map[string]any{"admin_paused": tc.paused}})
		if tc.name == "unbound" {
			unbound = account.ID
			continue
		}
		if tc.name == "verified" {
			ready = account.ID
		}
		mustBindAccountToGroup(s.T(), s.client, account.ID, g.ID, 1)
	}
	for _, load := range []func() ([]service.Account, error){
		func() ([]service.Account, error) { return s.accountRepo.ListSchedulableByGroupID(s.ctx, g.ID) },
		func() ([]service.Account, error) {
			return s.accountRepo.ListSchedulableByGroupIDAndPlatform(s.ctx, g.ID, service.PlatformOpenAI)
		},
		func() ([]service.Account, error) {
			return s.accountRepo.ListSchedulableByGroupIDAndPlatforms(s.ctx, g.ID, []string{service.PlatformOpenAI})
		},
	} {
		accounts, err := load()
		s.Require().NoError(err)
		s.Require().Len(accounts, 1)
		s.Require().Equal(ready, accounts[0].ID)
		s.Require().True(accounts[0].IsSchedulable())
	}
	pool, err := s.accountRepo.ListSchedulableByPlatform(s.ctx, service.PlatformOpenAI)
	s.Require().NoError(err)
	var ids []int64
	for _, a := range pool {
		s.Require().True(a.IsSchedulable(), a.Name)
		ids = append(ids, a.ID)
	}
	s.Require().Contains(ids, ready)
	s.Require().Contains(ids, unbound)
}

// This exercises API-key authentication, the redacted Redis snapshot, SIWC token
// hydration, admission and PostgreSQL billing together. Only OpenAI is simulated.
func TestSIWCGatewayFailureSettlementIntegration(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	rdb := testRedis(t)
	cfg := &config.Config{RunMode: config.RunModeStandard}
	cfg.Default.RateMultiplier = 1
	cfg.Gateway.MaxAccountSwitches = 2
	cfg.Gateway.MaxBodySize = 1 << 20
	suffix := uuid.NewString()
	// Settlement must commit through a separate database connection. Each
	// fixture therefore has scoped deletion registered in reverse FK order.
	cleanup := func(query string, id int64) {
		t.Cleanup(func() {
			_, err := integrationDB.ExecContext(context.Background(), query, id)
			if err != nil {
				t.Errorf("clean up SIWC test record: %v", err)
			}
		})
	}
	const model = "gpt-5.4"
	group := mustCreateGroup(t, client, &service.Group{Name: "siwc-usage-" + suffix, RateMultiplier: 1,
		ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{model}}})
	cleanup("DELETE FROM groups WHERE id=$1", group.ID)
	user := mustCreateUser(t, client, &service.User{Balance: 20})
	cleanup("DELETE FROM users WHERE id=$1", user.ID)
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID, Key: "sk-siwc-it-" + suffix, GroupID: &group.ID, Quota: 10})
	cleanup("DELETE FROM api_keys WHERE id=$1", key.ID)
	account := mustCreateAccount(t, client, &service.Account{Name: "siwc-usage-" + suffix, Credentials: map[string]any{
		"siwc_state": openai.SIWCStateReady, "client_id": "client", "subject": "user", "ext_agent_host_id": "host", "scope": openai.SIWCDirectScope,
		"access_token": "verified", "refresh_token": "private", "_token_version": 1, "expires_at": time.Now().Add(time.Hour).Unix(),
	}})
	cleanup("DELETE FROM accounts WHERE id=$1", account.ID)
	mustBindAccountToGroup(t, client, account.ID, group.ID, 1)
	cleanup("DELETE FROM account_groups WHERE account_id=$1", account.ID)
	cleanup("DELETE FROM usage_billing_dedup WHERE api_key_id=$1", key.ID)
	cleanup("DELETE FROM usage_logs WHERE api_key_id=$1", key.ID)

	snapshots := NewSchedulerCache(rdb)
	accounts := NewAccountRepository(client, integrationDB, snapshots)
	rows, err := accounts.ListSchedulableByGroupIDAndPlatform(ctx, group.ID, service.PlatformOpenAI)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	bucket := service.SchedulerBucket{GroupID: group.ID, Platform: service.PlatformOpenAI, Mode: service.SchedulerModeSingle}
	token, err := snapshots.CaptureBucketWriteToken(ctx, bucket)
	require.NoError(t, err)
	require.NoError(t, snapshots.SetSnapshot(ctx, bucket, token, rows))
	cached, err := snapshots.GetAccount(ctx, account.ID)
	require.NoError(t, err)
	require.NotNil(t, cached)
	require.Empty(t, cached.GetCredential("access_token"))
	groups := NewGroupRepository(client, integrationDB)
	users := NewUserRepository(client, integrationDB)
	keys := NewAPIKeyRepository(client, integrationDB)
	rates := NewUserGroupRateRepository(integrationDB)
	api := service.NewAPIKeyService(keys, users, groups, nil, rates, NewAPIKeyCache(rdb), cfg)
	pool := service.NewSchedulerSnapshotService(snapshots, nil, accounts, groups, cfg)
	concurrency := service.NewConcurrencyService(NewConcurrencyCache(rdb, 15, 30))
	cache := service.NewBillingCacheService(NewBillingCache(rdb), users, nil, keys, nil, rates, cfg, nil)
	t.Cleanup(cache.Stop)
	tokenProvider := service.NewOpenAITokenProvider(accounts, NewOAuthTokenCache(rdb), nil)
	logs := &usageLogRepository{client: client, sql: integrationDB}
	upstream := &siwcSettlementUpstream{t: t, accountID: account.ID}
	gateway := service.NewOpenAIGatewayService(accounts, logs, NewUsageBillingRepository(client, integrationDB), users, nil, rates,
		NewGatewayCache(rdb), cfg, pool, concurrency, service.NewBillingService(cfg, nil), service.NewRateLimitService(accounts, nil, nil),
		cache, upstream, &service.DeferredService{}, tokenProvider, nil, nil, nil, nil, nil, nil)
	h := handler.NewOpenAIGatewayHandler(gateway, concurrency, cache, api, nil, nil, nil, nil, cfg)
	router := gin.New()
	routes.RegisterGatewayRoutes(router, &handler.Handlers{OpenAIGateway: h}, middleware.NewAPIKeyAuthMiddleware(api, nil, cfg), nil, cfg)
	send := func(id, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(context.WithValue(ctx, ctxkey.ClientRequestID, id), http.MethodPost, "/v1/responses", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key.Key)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.NotContains(t, rec.Body.String(), key.Key)
		return rec
	}
	const request = `{"model":"gpt-5.4","input":"hi","stream":true}`
	const noUsage = `data: {"type":"response.failed","response":{"error":{"code":"subscription_sharing_usage_limit_exceeded"}}}` + "\n\n"
	const partial = `data: {"type":"response.failed","response":{"usage":{"input_tokens":400,"output_tokens":30},"error":{"code":"subscription_sharing_usage_limit_exceeded"}}}` + "\n\n"
	const heartbeat = ": keep-alive\n\n"
	denied := send("denied-"+suffix, `{"model":"unlisted","input":"hi"}`)
	require.Equal(t, 404, denied.Code, denied.Body.String())
	require.Zero(t, upstream.calls)
	upstream.body = partial
	pre := send("precommit-"+suffix, request)
	require.Equal(t, 429, pre.Code, pre.Body.String())
	require.Equal(t, "false", pre.Header().Get("X-Should-Retry"))
	upstream.body = heartbeat + noUsage
	empty := send("empty-"+suffix, request)
	require.Equal(t, 200, empty.Code, empty.Body.String())
	require.Contains(t, empty.Body.String(), "event: error")
	balance, err := users.GetByID(ctx, user.ID)
	require.NoError(t, err)
	require.Equal(t, user.Balance, balance.Balance)
	upstream.body = heartbeat + partial
	for range 2 {
		rec := send("partial-"+suffix, request)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), "event: error")
	}
	require.Equal(t, 4, upstream.calls)
	var deductions, logged int
	var cost float64
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT count(*) FROM usage_billing_dedup WHERE api_key_id = $1", key.ID).Scan(&deductions))
	require.Equal(t, 1, deductions)
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT count(*),COALESCE(sum(actual_cost),0) FROM usage_logs WHERE api_key_id = $1", key.ID).Scan(&logged, &cost))
	require.Equal(t, 1, logged)
	require.Positive(t, cost)
	balance, err = users.GetByID(ctx, user.ID)
	require.NoError(t, err)
	require.InDelta(t, user.Balance-cost, balance.Balance, 1e-8)
	used, err := keys.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.InDelta(t, cost, used.QuotaUsed, 1e-8)
	// The snapshot and access-token cache are deliberately stale after this update.
	_, err = integrationDB.ExecContext(ctx, `UPDATE accounts SET credentials=credentials||'{"siwc_state":"verifying","_token_version":2}'::jsonb WHERE id=$1`, account.ID)
	require.NoError(t, err)
	blocked := send("verifying-"+suffix, request)
	require.GreaterOrEqual(t, blocked.Code, 400)
	require.Equal(t, 4, upstream.calls)
}

type siwcSettlementUpstream struct {
	t         *testing.T
	accountID int64
	body      string
	calls     int
}

func (u *siwcSettlementUpstream) Do(r *http.Request, proxy string, id int64, _ int) (*http.Response, error) {
	u.calls++
	require.Equal(u.t, u.accountID, id)
	require.Empty(u.t, proxy)
	require.Equal(u.t, openai.SIWCAPIBaseURL+"/responses", r.URL.String())
	require.Equal(u.t, "Bearer verified", r.Header.Get("Authorization"))
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(u.body))}, nil
}
