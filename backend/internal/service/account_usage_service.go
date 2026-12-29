package service

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"golang.org/x/sync/errgroup"
)

type UsageLogRepository interface {
	// Create creates a usage log and returns whether it was actually inserted.
	// inserted is false when the insert was skipped due to conflict (idempotent retries).
	Create(ctx context.Context, log *UsageLog) (inserted bool, err error)
	GetByID(ctx context.Context, id int64) (*UsageLog, error)
	Delete(ctx context.Context, id int64) error

	ListByUser(ctx context.Context, userID int64, params pagination.PaginationParams) ([]UsageLog, *pagination.PaginationResult, error)
	ListByAPIKey(ctx context.Context, apiKeyID int64, params pagination.PaginationParams) ([]UsageLog, *pagination.PaginationResult, error)
	ListByAccount(ctx context.Context, accountID int64, params pagination.PaginationParams) ([]UsageLog, *pagination.PaginationResult, error)

	ListByUserAndTimeRange(ctx context.Context, userID int64, startTime, endTime time.Time) ([]UsageLog, *pagination.PaginationResult, error)
	ListByAPIKeyAndTimeRange(ctx context.Context, apiKeyID int64, startTime, endTime time.Time) ([]UsageLog, *pagination.PaginationResult, error)
	ListByAccountAndTimeRange(ctx context.Context, accountID int64, startTime, endTime time.Time) ([]UsageLog, *pagination.PaginationResult, error)
	ListByModelAndTimeRange(ctx context.Context, modelName string, startTime, endTime time.Time) ([]UsageLog, *pagination.PaginationResult, error)

	GetAccountWindowStats(ctx context.Context, accountID int64, startTime time.Time) (*usagestats.AccountStats, error)
	GetAccountTodayStats(ctx context.Context, accountID int64) (*usagestats.AccountStats, error)

	// Admin dashboard stats
	GetDashboardStats(ctx context.Context) (*usagestats.DashboardStats, error)
	GetUsageTrendWithFilters(ctx context.Context, startTime, endTime time.Time, granularity string, userID, apiKeyID, accountID, groupID int64, model string, requestType *int16, stream *bool, billingType *int8) ([]usagestats.TrendDataPoint, error)
	GetModelStatsWithFilters(ctx context.Context, startTime, endTime time.Time, userID, apiKeyID, accountID, groupID int64, requestType *int16, stream *bool, billingType *int8) ([]usagestats.ModelStat, error)
	GetEndpointStatsWithFilters(ctx context.Context, startTime, endTime time.Time, userID, apiKeyID, accountID, groupID int64, model string, requestType *int16, stream *bool, billingType *int8) ([]usagestats.EndpointStat, error)
	GetUpstreamEndpointStatsWithFilters(ctx context.Context, startTime, endTime time.Time, userID, apiKeyID, accountID, groupID int64, model string, requestType *int16, stream *bool, billingType *int8) ([]usagestats.EndpointStat, error)
	GetGroupStatsWithFilters(ctx context.Context, startTime, endTime time.Time, userID, apiKeyID, accountID, groupID int64, requestType *int16, stream *bool, billingType *int8) ([]usagestats.GroupStat, error)
	GetUserBreakdownStats(ctx context.Context, startTime, endTime time.Time, dim usagestats.UserBreakdownDimension, limit int) ([]usagestats.UserBreakdownItem, error)
	GetAllGroupUsageSummary(ctx context.Context, todayStart time.Time) ([]usagestats.GroupUsageSummary, error)
	GetAPIKeyUsageTrend(ctx context.Context, startTime, endTime time.Time, granularity string, limit int) ([]usagestats.APIKeyUsageTrendPoint, error)
	GetUserUsageTrend(ctx context.Context, startTime, endTime time.Time, granularity string, limit int, metric string) ([]usagestats.UserUsageTrendPoint, error)
	GetUserSpendingRanking(ctx context.Context, startTime, endTime time.Time, limit int) (*usagestats.UserSpendingRankingResponse, error)
	GetBatchUserUsageStats(ctx context.Context, userIDs []int64, startTime, endTime time.Time) (map[int64]*usagestats.BatchUserUsageStats, error)
	GetBatchAPIKeyUsageStats(ctx context.Context, apiKeyIDs []int64, startTime, endTime time.Time) (map[int64]*usagestats.BatchAPIKeyUsageStats, error)

	// User dashboard stats
	GetUserDashboardStats(ctx context.Context, userID int64) (*usagestats.UserDashboardStats, error)
	GetAPIKeyDashboardStats(ctx context.Context, apiKeyID int64) (*usagestats.UserDashboardStats, error)
	GetUserUsageTrendByUserID(ctx context.Context, userID int64, startTime, endTime time.Time, granularity string) ([]usagestats.TrendDataPoint, error)
	GetUserModelStats(ctx context.Context, userID int64, startTime, endTime time.Time) ([]usagestats.ModelStat, error)

	// Admin usage listing/stats
	ListWithFilters(ctx context.Context, params pagination.PaginationParams, filters usagestats.UsageLogFilters) ([]UsageLog, *pagination.PaginationResult, error)
	GetGlobalStats(ctx context.Context, startTime, endTime time.Time) (*usagestats.UsageStats, error)
	GetStatsWithFilters(ctx context.Context, filters usagestats.UsageLogFilters) (*usagestats.UsageStats, error)

	// Account stats
	GetAccountUsageStats(ctx context.Context, accountID int64, startTime, endTime time.Time) (*usagestats.AccountUsageStatsResponse, error)

	// Aggregated stats (optimized)
	GetUserStatsAggregated(ctx context.Context, userID int64, startTime, endTime time.Time) (*usagestats.UsageStats, error)
	GetAPIKeyStatsAggregated(ctx context.Context, apiKeyID int64, startTime, endTime time.Time) (*usagestats.UsageStats, error)
	GetAccountStatsAggregated(ctx context.Context, accountID int64, startTime, endTime time.Time) (*usagestats.UsageStats, error)
	GetModelStatsAggregated(ctx context.Context, modelName string, startTime, endTime time.Time) (*usagestats.UsageStats, error)
	GetDailyStatsAggregated(ctx context.Context, userID int64, startTime, endTime time.Time) ([]map[string]any, error)
}

type accountWindowStatsBatchReader interface {
	GetAccountWindowStatsBatch(ctx context.Context, accountIDs []int64, startTime time.Time) (map[int64]*usagestats.AccountStats, error)
}

// accountUpstreamErrorStatsReader 读取 ops_error_logs 中按账号归属的上游错误次数。
type accountUpstreamErrorStatsReader interface {
	GetAccountUpstreamErrorCountsBatch(ctx context.Context, accountIDs []int64, startTime time.Time) (map[int64]int64, error)
	GetAccountDailyUpstreamErrorCounts(ctx context.Context, accountID int64, startTime, endTime time.Time) (map[string]int64, error)
}

type opsMonitoringStatusReader interface {
	IsMonitoringEnabled(ctx context.Context) bool
}

// WindowStats 窗口期统计
//
// cost: 账号口径费用（total_cost * account_rate_multiplier）
// standard_cost: 标准费用（total_cost，不含倍率）
// user_cost: 用户/API Key 口径费用（actual_cost，受分组倍率影响）
type WindowStats struct {
	Requests     int64   `json:"requests"`
	Tokens       int64   `json:"tokens"`
	Cost         float64 `json:"cost"`
	StandardCost float64 `json:"standard_cost"`
	UserCost     float64 `json:"user_cost"`
	// UpstreamErrors 仅今日统计填充；运维监控关闭时为 nil。
	UpstreamErrors *int64 `json:"upstream_errors,omitempty"`
}

// UsageProgress 使用量进度
type UsageProgress struct {
	Utilization        float64      `json:"utilization"`                   // 使用率百分比 (0-100+，100表示100%)
	UtilizationUnknown bool         `json:"utilization_unknown,omitempty"` // 仅有本地统计，上游使用率未知
	ResetsAt           *time.Time   `json:"resets_at"`                     // 重置时间
	RemainingSeconds   int          `json:"remaining_seconds"`             // 距重置剩余秒数
	WindowStats        *WindowStats `json:"window_stats,omitempty"`        // 窗口期统计（从窗口开始到当前的使用量）
	UsedRequests       int64        `json:"used_requests,omitempty"`
	LimitRequests      int64        `json:"limit_requests,omitempty"`
}

// applyExtraToUsage reads only the passive 5h/7d windows observed in the upstream rate-limit headers.
func applyExtraToUsage(usage *UsageInfo, extra map[string]any, now time.Time) {
	if usage == nil {
		return
	}
	// updated_at is the upstream observation time, not the time the UI read
	// this cache. Legacy snapshots without a timestamp have unknown freshness.
	usage.UpdatedAt = nil
	if raw, ok := extra["codex_usage_updated_at"]; ok {
		if observedAt, err := parseTime(fmt.Sprint(raw)); err == nil && !observedAt.IsZero() {
			usage.UpdatedAt = &observedAt
		}
	}
	if progress := buildPassiveUsageProgress(extra, "5h", now); progress != nil {
		usage.FiveHour = progress
	}
	if progress := buildPassiveUsageProgress(extra, "7d", now); progress != nil {
		usage.SevenDay = progress
	}
}

// GetTodayStats 获取账号今日统计
func (s *AccountUsageService) GetTodayStats(ctx context.Context, accountID int64) (*WindowStats, error) {
	if err := scopedAccountIDAccess(ctx, s.accountRepo, accountID, "accounts.stats.read"); err != nil {
		return nil, err
	}
	stats, err := s.usageLogRepo.GetAccountTodayStats(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("get today stats failed: %w", err)
	}

	result := windowStatsFromAccountStats(stats)
	s.attachTodayUpstreamErrors(ctx, map[int64]*WindowStats{accountID: result}, []int64{accountID})
	return result, nil
}

// upstreamErrorStatsReader 返回上游错误统计读取器；运维监控关闭（不再写入错误日志）时返回 nil，
// 调用方据此不下发错误次数，避免前端把“未记录”误显示为 0。
func (s *AccountUsageService) upstreamErrorStatsReader(ctx context.Context) accountUpstreamErrorStatsReader {
	if s.opsMonitoring == nil || !s.opsMonitoring.IsMonitoringEnabled(ctx) {
		return nil
	}
	reader, ok := s.usageLogRepo.(accountUpstreamErrorStatsReader)
	if !ok {
		return nil
	}
	return reader
}

// attachTodayUpstreamErrors 为今日统计补充上游错误次数；查询失败仅记录日志，不影响主统计。
func (s *AccountUsageService) attachTodayUpstreamErrors(ctx context.Context, result map[int64]*WindowStats, accountIDs []int64) {
	reader := s.upstreamErrorStatsReader(ctx)
	if reader == nil || len(accountIDs) == 0 {
		return
	}
	counts, err := reader.GetAccountUpstreamErrorCountsBatch(ctx, accountIDs, timezone.Today())
	if err != nil {
		slog.Warn("account_today_upstream_errors_query_failed", "accounts", len(accountIDs), "error", err)
		return
	}
	for _, accountID := range accountIDs {
		stats := result[accountID]
		if stats == nil {
			continue
		}
		count := counts[accountID]
		stats.UpstreamErrors = &count
	}
}

// GetTodayStatsBatch 批量获取账号今日统计，优先走批量 SQL，失败时回退单账号查询。
func (s *AccountUsageService) GetTodayStatsBatch(ctx context.Context, accountIDs []int64) (map[int64]*WindowStats, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		if len(accountIDs) > 100 {
			return nil, fmt.Errorf("账户数量超过限制")
		}
		for _, id := range accountIDs {
			if err := scopedAccountIDAccess(ctx, s.accountRepo, id, "accounts.stats.read"); err != nil {
				return nil, err
			}
		}
	}
	uniqueIDs := make([]int64, 0, len(accountIDs))
	seen := make(map[int64]struct{}, len(accountIDs))
	for _, accountID := range accountIDs {
		if accountID <= 0 {
			continue
		}
		if _, exists := seen[accountID]; exists {
			continue
		}
		seen[accountID] = struct{}{}
		uniqueIDs = append(uniqueIDs, accountID)
	}

	result := make(map[int64]*WindowStats, len(uniqueIDs))
	if len(uniqueIDs) == 0 {
		return result, nil
	}

	startTime := timezone.Today()
	if batchReader, ok := s.usageLogRepo.(accountWindowStatsBatchReader); ok {
		statsByAccount, err := batchReader.GetAccountWindowStatsBatch(ctx, uniqueIDs, startTime)
		if err == nil {
			for _, accountID := range uniqueIDs {
				result[accountID] = windowStatsFromAccountStats(statsByAccount[accountID])
			}
			s.attachTodayUpstreamErrors(ctx, result, uniqueIDs)
			return result, nil
		}
	}

	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(8)

	for _, accountID := range uniqueIDs {
		id := accountID
		g.Go(func() error {
			stats, err := s.usageLogRepo.GetAccountWindowStats(gctx, id, startTime)
			if err != nil {
				return nil
			}
			mu.Lock()
			result[id] = windowStatsFromAccountStats(stats)
			mu.Unlock()
			return nil
		})
	}

	_ = g.Wait()

	for _, accountID := range uniqueIDs {
		if _, ok := result[accountID]; !ok {
			result[accountID] = &WindowStats{}
		}
	}
	s.attachTodayUpstreamErrors(ctx, result, uniqueIDs)
	return result, nil
}

func windowStatsFromAccountStats(stats *usagestats.AccountStats) *WindowStats {
	if stats == nil {
		return &WindowStats{}
	}
	return &WindowStats{
		Requests:     stats.Requests,
		Tokens:       stats.Tokens,
		Cost:         stats.Cost,
		StandardCost: stats.StandardCost,
		UserCost:     stats.UserCost,
	}
}

func buildPassiveUsageProgress(extra map[string]any, window string, now time.Time) *UsageProgress {
	if len(extra) == 0 {
		return nil
	}

	var (
		usedPercentKey string
		resetAfterKey  string
		resetAtKey     string
	)

	switch window {
	case "5h":
		usedPercentKey = "codex_5h_used_percent"
		resetAfterKey = "codex_5h_reset_after_seconds"
		resetAtKey = "codex_5h_reset_at"
	case "7d":
		usedPercentKey = "codex_7d_used_percent"
		resetAfterKey = "codex_7d_reset_after_seconds"
		resetAtKey = "codex_7d_reset_at"
	default:
		return nil
	}

	usedRaw, ok := extra[usedPercentKey]
	if !ok {
		return nil
	}

	progress := &UsageProgress{Utilization: parseExtraFloat64(usedRaw)}
	if resetAtRaw, ok := extra[resetAtKey]; ok {
		if resetAt, err := parseTime(fmt.Sprint(resetAtRaw)); err == nil {
			progress.ResetsAt = &resetAt
			progress.RemainingSeconds = int(resetAt.Sub(now).Seconds())
			if progress.RemainingSeconds < 0 {
				progress.RemainingSeconds = 0
			}
		}
	}
	if progress.ResetsAt == nil {
		if resetAfterSeconds := parseExtraInt(extra[resetAfterKey]); resetAfterSeconds > 0 {
			base := now
			if updatedAtRaw, ok := extra["codex_usage_updated_at"]; ok {
				if updatedAt, err := parseTime(fmt.Sprint(updatedAtRaw)); err == nil {
					base = updatedAt
				}
			}
			resetAt := base.Add(time.Duration(resetAfterSeconds) * time.Second)
			progress.ResetsAt = &resetAt
			progress.RemainingSeconds = int(resetAt.Sub(now).Seconds())
			if progress.RemainingSeconds < 0 {
				progress.RemainingSeconds = 0
			}
		}
	}

	// An expired observation cannot tell us the utilization of the new window.
	if progress.ResetsAt != nil && !now.Before(*progress.ResetsAt) {
		progress.Utilization = 0
		progress.UtilizationUnknown = true
	}

	return progress
}

func (s *AccountUsageService) GetAccountUsageStats(ctx context.Context, accountID int64, startTime, endTime time.Time) (*usagestats.AccountUsageStatsResponse, error) {
	if err := scopedAccountIDAccess(ctx, s.accountRepo, accountID, "accounts.stats.read"); err != nil {
		return nil, err
	}
	stats, err := s.usageLogRepo.GetAccountUsageStats(ctx, accountID, startTime, endTime)
	if err != nil {
		return nil, fmt.Errorf("get account usage stats failed: %w", err)
	}
	if reader := s.upstreamErrorStatsReader(ctx); reader != nil && stats != nil {
		counts, err := reader.GetAccountDailyUpstreamErrorCounts(ctx, accountID, startTime, endTime)
		if err != nil {
			slog.Warn("account_daily_upstream_errors_query_failed", "account_id", accountID, "error", err)
		} else {
			mergeAccountDailyUpstreamErrors(stats, counts, timezone.Now().Format("2006-01-02"))
		}
	}
	return stats, nil
}

// mergeAccountDailyUpstreamErrors 将按日上游错误次数并入 history：已有日期直接填充，
// 只有错误没有成功请求的日期补入空用量行，保证趋势图不丢点。
func mergeAccountDailyUpstreamErrors(stats *usagestats.AccountUsageStatsResponse, counts map[string]int64, todayStr string) {
	seen := make(map[string]struct{}, len(stats.History))
	for i := range stats.History {
		h := &stats.History[i]
		count := counts[h.Date]
		h.UpstreamErrors = &count
		seen[h.Date] = struct{}{}
	}
	for date, count := range counts {
		if _, ok := seen[date]; ok {
			continue
		}
		t, err := time.Parse("2006-01-02", date)
		if err != nil {
			continue
		}
		stats.History = append(stats.History, usagestats.AccountUsageHistory{
			Date:           date,
			Label:          t.Format("01/02"),
			UpstreamErrors: &count,
		})
	}
	sort.Slice(stats.History, func(i, j int) bool { return stats.History[i].Date < stats.History[j].Date })

	var total int64
	for _, count := range counts {
		total += count
	}
	today := counts[todayStr]
	stats.Summary.TotalUpstreamErrors = &total
	stats.Summary.TodayUpstreamErrors = &today
}

// parseTime 尝试多种格式解析时间
func parseTime(s string) (time.Time, error) {
	formats := []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05.000Z",
	}
	for _, format := range formats {
		if t, err := time.Parse(format, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unable to parse time: %s", s)
}

// GetAccountWindowStats 获取账号在指定时间窗口内的使用统计
// 用于账号列表页面显示当前窗口费用
func (s *AccountUsageService) GetAccountWindowStats(ctx context.Context, accountID int64, startTime time.Time) (*usagestats.AccountStats, error) {
	return s.usageLogRepo.GetAccountWindowStats(ctx, accountID, startTime)
}

type AccountUsageService struct {
	accountRepo   AccountRepository
	usageLogRepo  UsageLogRepository
	opsMonitoring opsMonitoringStatusReader
}

func NewAccountUsageService(accounts AccountRepository, logs UsageLogRepository, ops *OpsService) *AccountUsageService {
	s := &AccountUsageService{accountRepo: accounts, usageLogRepo: logs}
	if ops != nil {
		s.opsMonitoring = ops
	}
	return s
}

type UsageInfo struct {
	Source    string         `json:"source"`
	UpdatedAt *time.Time     `json:"updated_at,omitempty"`
	FiveHour  *UsageProgress `json:"five_hour,omitempty"`
	SevenDay  *UsageProgress `json:"seven_day,omitempty"`
}

func (s *AccountUsageService) GetPassiveUsage(ctx context.Context, id int64) (*UsageInfo, error) {
	account, err := s.accountRepo.GetByID(ctx, id)
	if scopeErr := scopedAccountAccess(ctx, account, "accounts.usage.read"); scopeErr != nil {
		return nil, scopeErr
	}
	if err != nil {
		return nil, err
	}
	if account == nil {
		return nil, ErrAccountNotFound
	}
	info := &UsageInfo{Source: "passive"}
	applyExtraToUsage(info, account.QuotaSnapshot(), time.Now())
	return info, nil
}

func (s *AccountUsageService) GetUsageBatch(ctx context.Context, ids []int64) (map[int64]*UsageInfo, map[int64]string, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		if len(ids) > 100 {
			return nil, nil, fmt.Errorf("too many account IDs")
		}
		for _, id := range ids {
			if err := scopedAccountIDAccess(ctx, s.accountRepo, id, "accounts.usage.read"); err != nil {
				return nil, nil, err
			}
		}
	}
	accounts, err := s.accountRepo.GetByIDs(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	result := make(map[int64]*UsageInfo, len(accounts))
	failures := make(map[int64]string)
	now := time.Now()
	for _, a := range accounts {
		if a == nil {
			continue
		}
		if err := scopedAccountAccess(ctx, a, "accounts.usage.read"); err != nil {
			return nil, nil, err
		}
		info := &UsageInfo{Source: "passive"}
		applyExtraToUsage(info, a.QuotaSnapshot(), now)
		result[a.ID] = info
	}
	for _, id := range ids {
		if result[id] == nil {
			failures[id] = "Account not found"
		}
	}
	return result, failures, nil
}

// GetLocalRollingUsage is a separate fallback, never a source for quota percentages.
func (s *AccountUsageService) GetLocalRollingUsage(ctx context.Context, ids []int64) (map[int64]usagestats.RollingUsage, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		if len(ids) > 100 {
			return nil, fmt.Errorf("too many account IDs")
		}
		for _, id := range ids {
			if err := scopedAccountIDAccess(ctx, s.accountRepo, id, "accounts.stats.read"); err != nil {
				return nil, err
			}
		}
	}
	reader, ok := s.usageLogRepo.(interface {
		GetAccountRollingUsageBatch(context.Context, []int64, time.Time) (map[int64]usagestats.RollingUsage, error)
	})
	if !ok {
		return nil, fmt.Errorf("rolling usage unavailable")
	}
	return reader.GetAccountRollingUsageBatch(ctx, ids, time.Now())
}
