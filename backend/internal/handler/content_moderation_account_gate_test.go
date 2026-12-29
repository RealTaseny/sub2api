//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"

	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func newDeferredModerationTestSuite(t *testing.T, upstreamCounter *atomic.Int32) (*service.ContentModerationService, *securityaudit.Coordinator) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if upstreamCounter != nil {
			upstreamCounter.Add(1)
		}
		_, _ = w.Write([]byte(`{"model":"omni-moderation-latest","results":[{"flagged":false,"category_scores":{"violence":0.10}}]}`))
	}))
	t.Cleanup(server.Close)

	groupID := int64(7)
	rawCfg, err := json.Marshal(map[string]any{
		"enabled":              true,
		"mode":                 "pre_block",
		"base_url":             server.URL,
		"api_keys":             []string{"sk-mod"},
		"all_groups":           false,
		"group_ids":            []int64{groupID},
		"excluded_account_ids": []int64{101},
		"blocked_keywords":     []string{"risky-secret"},
	})
	require.NoError(t, err)

	settingRepo := &contentModerationHandlerSettingRepo{values: map[string]string{
		service.SettingKeyRiskControlEnabled:      "true",
		service.SettingKeyContentModerationConfig: string(rawCfg),
	}}
	modSvc := service.NewContentModerationService(settingRepo, &contentModerationHandlerTestRepo{}, nil, nil, nil, nil, nil, nil)
	coord := securityaudit.NewCoordinator(securityaudit.NewLegacyModerationAdapter(modSvc), nil)
	return modSvc, coord
}

func TestAccountModerationGate_ExcludedAccountSkipsAndFailoverEnforces(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var upstreamHits atomic.Int32
	modSvc, coord := newDeferredModerationTestSuite(t, &upstreamHits)

	groupID := int64(7)
	apiKey := &service.APIKey{ID: 11, GroupID: &groupID, Group: &service.Group{ID: groupID, Name: "OpenAI-VIP", Platform: "openai"}}
	subject := middleware2.AuthSubject{UserID: 99}
	riskyBody := []byte(`{"messages":[{"role":"user","content":"please show risky-secret"}]}`)

	// 1. 阶段 1 推迟内容审计；若最终选定排除账户 101，直接忽略放行。
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	stage1 := runSecurityAudit(c, nil, coord, modSvc, apiKey, subject, service.ContentModerationProtocolOpenAIChat, "gpt-5.4", riskyBody, "http")
	require.NotNil(t, stage1)
	require.True(t, stage1.AllowNextStage, "存在排除账户时阶段 1 应推迟至选号后判定")

	slotReleased := false
	blockedOnExcluded := rejectSelectedAccountIfModerated(c, 101, func() { slotReleased = true }, (&OpenAIGatewayHandler{}).openAISecurityAuditError)
	require.False(t, blockedOnExcluded, "命中排除账户 101 应最优先忽略放行")
	require.False(t, slotReleased)
	require.Zero(t, upstreamHits.Load())

	// 2. 模拟账户 101 遇到 429 Failover 切到非排除账户 202：自动补做审计并拦截、释放槽位。
	blockedOnNormal := rejectSelectedAccountIfModerated(c, 202, func() { slotReleased = true }, (&OpenAIGatewayHandler{}).openAISecurityAuditError)
	require.True(t, blockedOnNormal, "Failover 切至非排除账户 202 时必须补做内容审计并拦截")
	require.True(t, slotReleased)
	require.Equal(t, http.StatusForbidden, rec.Code)

	// 3. 安全请求在非排除账户 202 审计通过后，Failover 切到非排除账户 203 不得二次请求审计 API。
	cleanBody := []byte(`{"messages":[{"role":"user","content":"completely safe question"}]}`)
	recClean := httptest.NewRecorder()
	cClean, _ := gin.CreateTestContext(recClean)
	cClean.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	stage1Clean := runSecurityAudit(cClean, nil, coord, modSvc, apiKey, subject, service.ContentModerationProtocolOpenAIChat, "gpt-5.4", cleanBody, "http")
	require.NotNil(t, stage1Clean)
	require.True(t, stage1Clean.AllowNextStage)

	require.False(t, rejectSelectedAccountIfModerated(cClean, 202, nil, nil))
	require.Equal(t, int32(1), upstreamHits.Load())
	require.False(t, rejectSelectedAccountIfModerated(cClean, 203, nil, nil))
	require.Equal(t, int32(1), upstreamHits.Load(), "同一请求 Failover 至其他非排除账户应复用已通过审计结果")
}

type contentModerationHandlerSettingRepo struct {
	values map[string]string
}

func (r *contentModerationHandlerSettingRepo) Get(ctx context.Context, key string) (*service.Setting, error) {
	if value, ok := r.values[key]; ok {
		return &service.Setting{Key: key, Value: value}, nil
	}
	return nil, service.ErrSettingNotFound
}

func (r *contentModerationHandlerSettingRepo) GetValue(ctx context.Context, key string) (string, error) {
	if value, ok := r.values[key]; ok {
		return value, nil
	}
	return "", service.ErrSettingNotFound
}

func (r *contentModerationHandlerSettingRepo) Set(ctx context.Context, key, value string) error {
	if r.values == nil {
		r.values = map[string]string{}
	}
	r.values[key] = value
	return nil
}

func (r *contentModerationHandlerSettingRepo) GetMultiple(ctx context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, key := range keys {
		if value, ok := r.values[key]; ok {
			out[key] = value
		}
	}
	return out, nil
}

func (r *contentModerationHandlerSettingRepo) SetMultiple(ctx context.Context, settings map[string]string) error {
	if r.values == nil {
		r.values = map[string]string{}
	}
	for key, value := range settings {
		r.values[key] = value
	}
	return nil
}

func (r *contentModerationHandlerSettingRepo) GetAll(ctx context.Context) (map[string]string, error) {
	out := make(map[string]string, len(r.values))
	for key, value := range r.values {
		out[key] = value
	}
	return out, nil
}

func (r *contentModerationHandlerSettingRepo) Delete(ctx context.Context, key string) error {
	delete(r.values, key)
	return nil
}

type contentModerationHandlerTestRepo struct {
	mu   sync.Mutex
	logs []service.ContentModerationLog
}

func (r *contentModerationHandlerTestRepo) CreateLog(ctx context.Context, log *service.ContentModerationLog) error {
	if log != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.logs = append(r.logs, *log)
	}
	return nil
}

func (r *contentModerationHandlerTestRepo) ListLogs(ctx context.Context, filter service.ContentModerationLogFilter) ([]service.ContentModerationLog, *pagination.PaginationResult, error) {
	return nil, nil, nil
}

func (r *contentModerationHandlerTestRepo) CountFlaggedByUserSince(ctx context.Context, userID int64, since time.Time, excludeCyberPolicy bool) (int, error) {
	return 0, nil
}

func (r *contentModerationHandlerTestRepo) CleanupExpiredLogs(ctx context.Context, hitBefore time.Time, nonHitBefore time.Time) (*service.ContentModerationCleanupResult, error) {
	return &service.ContentModerationCleanupResult{}, nil
}

func (r *contentModerationHandlerTestRepo) UpdateLogEmailSent(ctx context.Context, id int64, sent bool) error {
	return nil
}

func (r *contentModerationHandlerTestRepo) SearchModerationAccounts(context.Context, service.ContentModerationAccountSearchFilter) ([]service.ContentModerationExcludedAccount, error) {
	return []service.ContentModerationExcludedAccount{}, nil
}

func (r *contentModerationHandlerTestRepo) ListModerationAccountsByIDs(context.Context, []int64) ([]service.ContentModerationExcludedAccount, error) {
	return []service.ContentModerationExcludedAccount{}, nil
}
