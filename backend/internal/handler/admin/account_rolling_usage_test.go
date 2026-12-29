package admin

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type rollingUsageTestRepo struct{ service.UsageLogRepository }

func (rollingUsageTestRepo) GetAccountWindowStatsBatch(context.Context, []int64, time.Time) (map[int64]*usagestats.AccountStats, error) {
	return map[int64]*usagestats.AccountStats{91237: {Requests: 2}}, nil
}
func (rollingUsageTestRepo) GetAccountRollingUsageBatch(context.Context, []int64, time.Time) (map[int64]usagestats.RollingUsage, error) {
	return map[int64]usagestats.RollingUsage{91237: {FiveHourRequests: 3, SevenDayRequests: 10}}, nil
}

func TestAccountRollingUsageSeparateFromDailyStatsCache(t *testing.T) {
	h := AccountHandler{accountUsageService: service.NewAccountUsageService(nil, rollingUsageTestRepo{}, nil)}
	r := gin.New()
	r.POST("/stats", h.GetBatchTodayStats)
	for _, include := range []bool{false, true, false, true} {
		body := `{"account_ids":[91237]}`
		if include {
			body = `{"account_ids":[91237],"include_rolling":true}`
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/stats", strings.NewReader(body)))
		require.Equal(t, 200, w.Code)
		require.Contains(t, w.Body.String(), `"requests":2`)
		if include {
			require.Contains(t, w.Body.String(), `"five_hour_requests":3`)
			require.Contains(t, w.Body.String(), `"seven_day_requests":10`)
		} else {
			require.NotContains(t, w.Body.String(), "local_usage")
		}
	}
}
