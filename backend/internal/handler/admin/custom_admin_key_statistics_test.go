//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/testutil/assertions"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type scopedStatisticsAccounts struct {
	service.AdminService
	accounts map[int64]*service.Account
}

func (s *scopedStatisticsAccounts) GetAccount(_ context.Context, id int64) (*service.Account, error) {
	return s.accounts[id], nil
}
func statisticsPolicy(permission string) adminaccess.Policy {
	return adminaccess.Policy{Rules: []adminaccess.Rule{{Permissions: []string{permission}, GroupIDs: []int64{1}, AccountTypes: []string{"oauth"}, Platforms: []string{"openai"}}}}
}
func statisticsContext(c *gin.Context, permission string) {
	c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{Policy: statisticsPolicy(permission)}))
}

func TestScopedAdminStatisticsRejectBeforeCacheOrService(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &scopedStatisticsAccounts{accounts: map[int64]*service.Account{1: {ID: 1, Platform: "openai", Type: "oauth", GroupIDs: []int64{1}}, 2: {ID: 2, Platform: "openai", Type: "oauth", GroupIDs: []int64{2}}}}
	h := &AccountHandler{adminService: svc}
	for _, path := range []string{"/api/v1/admin/accounts/1/today-stats", "/api/v1/admin/accounts/1/stats", "/api/v1/admin/accounts/today-stats/batch", "/api/v1/admin/accounts/usage/batch"} {
		t.Run(path, func(t *testing.T) {
			r := gin.New()
			r.Use(func(c *gin.Context) { statisticsContext(c, "accounts.read") })
			r.Use(h.ScopedAdminKeyAccounts)
			method := "GET"
			if strings.Contains(path, "batch") {
				method = "POST"
			}
			r.Handle(method, strings.Replace(path, "/1/", "/:id/", 1), func(c *gin.Context) { t.Fatal("不得调用原处理器") })
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(`{"account_ids":[1,2]}`)))
			require.Equal(t, 404, w.Code, w.Body.String())
		})
	}
}

func TestScopedAdminUsageProjectionKeepsPlatformQuotaAndHidesCosts(t *testing.T) {
	a := &service.Account{ID: 1, Platform: "openai", Type: "oauth", GroupIDs: []int64{1}}
	u := &service.UsageInfo{Source: "passive", FiveHour: &service.UsageProgress{Utilization: 25, WindowStats: &service.WindowStats{Cost: 123}}, SevenDay: &service.UsageProgress{Utilization: 18}}
	out := scopedUsageDTO(u, statisticsPolicy("accounts.usage.read"), a)
	require.Nil(t, assertions.As[*service.UsageProgress](t, out["five_hour"]).WindowStats)
	require.Equal(t, 18.0, assertions.As[*service.UsageProgress](t, out["seven_day"]).Utilization)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "SECRET")
	require.NotContains(t, string(raw), "123")
	require.NotNil(t, u.FiveHour.WindowStats, "裁剪不能更改共享缓存")
}

func TestScopedAdminAccountScope(t *testing.T) {
	for _, tc := range []struct {
		name      string
		a, source *service.Account
		rules     []adminaccess.Rule
		allowed   bool
	}{
		{"同规则", &service.Account{ID: 1, Platform: "openai", Type: "oauth", GroupIDs: []int64{1}}, nil, nil, true},
		{"其他组", &service.Account{ID: 1, Platform: "openai", Type: "oauth", GroupIDs: []int64{2}}, nil, nil, false},
		{"其他平台", &service.Account{ID: 1, Platform: "anthropic", Type: "oauth", GroupIDs: []int64{1}}, nil, nil, false},
		{"其他类型", &service.Account{ID: 1, Platform: "openai", Type: "apikey", GroupIDs: []int64{1}}, nil, nil, false},
		{"不能拼接规则", &service.Account{ID: 1, Platform: "openai", Type: "oauth", GroupIDs: []int64{1}}, nil, []adminaccess.Rule{{Permissions: []string{"accounts.usage.read"}, GroupIDs: []int64{1}, AccountTypes: []string{"apikey"}}, {Permissions: []string{"accounts.usage.read"}, GroupIDs: []int64{2}, AccountTypes: []string{"oauth"}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &scopedStatisticsAccounts{accounts: map[int64]*service.Account{1: tc.a, 2: tc.source}}
			r := gin.New()
			r.Use(func(c *gin.Context) {
				statisticsContext(c, "accounts.usage.read")
				if tc.rules != nil {
					p := adminaccess.FromContext(c.Request.Context())
					p.Policy.Rules = tc.rules
				}
			})
			r.GET("/:id/usage", func(c *gin.Context) {
				_, ok := scopedAuthorizedAccount(c, svc, 1, "accounts.usage.read")
				if ok {
					c.Status(204)
				}
			})
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", "/1/usage", nil))
			want := 404
			if tc.allowed {
				want = 204
			}
			require.Equal(t, want, w.Code, w.Body.String())
		})
	}
}

func TestScopedAdminBatchAuthorizationPrecedesETag(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &scopedStatisticsAccounts{accounts: map[int64]*service.Account{1: {ID: 1, Platform: "openai", Type: "oauth", GroupIDs: []int64{1}}, 2: {ID: 2, Platform: "openai", Type: "oauth", GroupIDs: []int64{2}}}}
	h := &AccountHandler{adminService: svc}
	cached := accountTodayStatsBatchCache.Set(buildAccountTodayStatsBatchCacheKey([]int64{1, 2}), gin.H{"stats": "CACHE_SECRET"})
	r := gin.New()
	r.Use(func(c *gin.Context) { statisticsContext(c, "accounts.stats.read") })
	r.Use(h.ScopedAdminKeyAccounts)
	r.POST("/api/v1/admin/accounts/today-stats/batch", h.GetBatchTodayStats)
	request := httptest.NewRequest("POST", "/api/v1/admin/accounts/today-stats/batch", strings.NewReader(`{"account_ids":[1,2]}`))
	request.Header.Set("If-None-Match", cached.ETag)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, request)
	require.Equal(t, 404, w.Code, w.Body.String())
	require.Empty(t, w.Header().Get("ETag"))
	require.NotContains(t, w.Body.String(), "CACHE_SECRET")
}
