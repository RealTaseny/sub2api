package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type CodexPlanRefresher interface {
	RefreshCodexPlan(ctx context.Context, id int64) (*Account, error)
}

type AccountRuntimeBlocker interface {
	BlockAccountScheduling(account *Account, until time.Time, reason string)
	ClearAccountSchedulingBlock(accountID int64)
}

// SuccessfulTestRecoveryResult 表示测试成功后恢复了哪些运行时状态。
type SuccessfulTestRecoveryResult struct {
	ClearedError     bool
	ClearedRateLimit bool
}

// AccountRecoveryOptions 控制账号恢复时的附加行为。
type AccountRecoveryOptions struct {
	InvalidateToken bool
}

func (s *RateLimitService) SetAccountRuntimeBlocker(blocker AccountRuntimeBlocker) {
	s.runtimeBlocker = blocker
}

func (s *RateLimitService) notifyAccountSchedulingBlocked(account *Account, until time.Time, reason string) {
	if s == nil || s.runtimeBlocker == nil || account == nil {
		return
	}
	s.runtimeBlocker.BlockAccountScheduling(account, until, reason)
}

func (s *RateLimitService) notifyAccountSchedulingBlockCleared(accountID int64) {
	if s == nil || s.runtimeBlocker == nil || accountID <= 0 {
		return
	}
	s.runtimeBlocker.ClearAccountSchedulingBlock(accountID)
}

// calculateOpenAI429ResetTime needs only the observed exhaustion and reset
// delay. When both limits are exhausted, both must reset before reuse.
func calculateOpenAI429ResetTime(headers http.Header) *time.Time {
	snapshot := ParseSIWCRateLimitHeaders(headers)
	if snapshot == nil {
		return nil
	}
	delay := 0
	consider := func(used *float64, seconds *int) {
		if used != nil && *used >= 100 && seconds != nil {
			delay = max(delay, *seconds)
		}
	}
	consider(snapshot.PrimaryUsedPercent, snapshot.PrimaryResetAfterSeconds)
	consider(snapshot.SecondaryUsedPercent, snapshot.SecondaryResetAfterSeconds)
	if delay <= 0 {
		return nil
	}
	reset := time.Now().Add(time.Duration(delay) * time.Second)
	return &reset
}

// parseOpenAIRateLimitResetTime 解析 OpenAI 兼容格式的 429 响应，返回重置时间的 Unix 时间戳
// OpenAI 的 usage_limit_reached 错误格式：
//
//	{
//	  "error": {
//	    "message": "The usage limit has been reached",
//	    "type": "usage_limit_reached",
//	    "resets_at": 1769404154,
//	    "resets_in_seconds": 133107
//	  }
//	}
func parseOpenAIRateLimitResetTime(body []byte) *int64 {
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}

	errObj, ok := parsed["error"].(map[string]any)
	if !ok {
		return nil
	}

	// 检查是否为已知的账号用量限制类型。
	known := func(value any) bool {
		switch value {
		case "usage_limit_reached", "rate_limit_exceeded", "subscription_sharing_usage_limit_exceeded":
			return true
		}
		return false
	}
	if !known(errObj["type"]) && !known(errObj["code"]) {
		return nil
	}

	// 优先使用 resets_at（Unix 时间戳）
	if resetsAt, ok := errObj["resets_at"].(float64); ok {
		ts := int64(resetsAt)
		return &ts
	}
	if resetsAt, ok := errObj["resets_at"].(string); ok {
		if ts, err := strconv.ParseInt(resetsAt, 10, 64); err == nil {
			return &ts
		}
	}

	// 如果没有 resets_at，尝试使用 resets_in_seconds
	if resetsInSeconds, ok := errObj["resets_in_seconds"].(float64); ok {
		ts := time.Now().Unix() + int64(resetsInSeconds)
		return &ts
	}
	if resetsInSeconds, ok := errObj["resets_in_seconds"].(string); ok {
		if sec, err := strconv.ParseInt(resetsInSeconds, 10, 64); err == nil {
			ts := time.Now().Unix() + sec
			return &ts
		}
	}

	return nil
}

// ClearRateLimit 清除账号的限流状态
func (s *RateLimitService) ClearRateLimit(ctx context.Context, accountID int64) error {
	if err := s.accountRepo.ClearRateLimit(ctx, accountID); err != nil {
		return err
	}
	if err := s.accountRepo.ClearModelRateLimits(ctx, accountID); err != nil {
		return err
	}
	// 清除限流时一并清理临时不可调度状态，避免周限/窗口重置后仍被本地临时状态阻断。
	if err := s.accountRepo.ClearTempUnschedulable(ctx, accountID); err != nil {
		return err
	}
	if s.tempUnschedCache != nil {
		if err := s.tempUnschedCache.DeleteTempUnsched(ctx, accountID); err != nil {
			slog.Warn("temp_unsched_cache_delete_failed", "account_id", accountID, "error", err)
		}
	}
	s.notifyAccountSchedulingBlockCleared(accountID)
	return nil
}

// RecoverAccountState 按需恢复账号的可恢复运行时状态。
func (s *RateLimitService) RecoverAccountState(ctx context.Context, accountID int64, options AccountRecoveryOptions) (*SuccessfulTestRecoveryResult, error) {
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}

	if !siwcAuthorized(account) {
		return nil, ErrSIWCNotReady
	}
	result := &SuccessfulTestRecoveryResult{}
	if account.Status == StatusError {
		if err := s.accountRepo.ClearError(ctx, accountID); err != nil {
			return nil, err
		}
		result.ClearedError = true
		if options.InvalidateToken && s.tokenCacheInvalidator != nil && account.IsOAuth() {
			if invalidateErr := s.tokenCacheInvalidator.InvalidateToken(ctx, account); invalidateErr != nil {
				slog.Warn("recover_account_state_invalidate_token_failed", "account_id", accountID, "error", invalidateErr)
			}
		}
	}

	if hasRecoverableRuntimeState(account) {
		if err := s.ClearRateLimit(ctx, accountID); err != nil {
			return nil, err
		}
		result.ClearedRateLimit = true
	}
	if result.ClearedError && !result.ClearedRateLimit {
		s.notifyAccountSchedulingBlockCleared(accountID)
	}

	return result, nil
}

// RecoverAccountAfterSuccessfulTest 将一次成功测试视为正常请求，
// 按需恢复 error / rate-limit / overload / temp-unsched / model-rate-limit 等运行时状态。
func (s *RateLimitService) RecoverAccountAfterSuccessfulTest(ctx context.Context, accountID int64) (*SuccessfulTestRecoveryResult, error) {
	return s.RecoverAccountState(ctx, accountID, AccountRecoveryOptions{})
}

func (s *RateLimitService) ClearTempUnschedulable(ctx context.Context, accountID int64) error {
	if err := s.accountRepo.ClearTempUnschedulable(ctx, accountID); err != nil {
		return err
	}
	if s.tempUnschedCache != nil {
		if err := s.tempUnschedCache.DeleteTempUnsched(ctx, accountID); err != nil {
			slog.Warn("temp_unsched_cache_delete_failed", "account_id", accountID, "error", err)
		}
	}
	// 同时清除模型级别限流
	if err := s.accountRepo.ClearModelRateLimits(ctx, accountID); err != nil {
		slog.Warn("clear_model_rate_limits_on_temp_unsched_reset_failed", "account_id", accountID, "error", err)
	}
	s.notifyAccountSchedulingBlockCleared(accountID)
	return nil
}

func hasRecoverableRuntimeState(account *Account) bool {
	if account == nil {
		return false
	}
	if account.RateLimitedAt != nil || account.RateLimitResetAt != nil || account.OverloadUntil != nil || account.TempUnschedulableUntil != nil {
		return true
	}
	if len(account.Extra) == 0 {
		return false
	}
	return hasNonEmptyMapValue(account.Extra, "model_rate_limits")
}

func hasNonEmptyMapValue(extra map[string]any, key string) bool {
	raw, ok := extra[key]
	if !ok || raw == nil {
		return false
	}
	switch typed := raw.(type) {
	case map[string]any:
		return len(typed) > 0
	case map[string]string:
		return len(typed) > 0
	case []any:
		return len(typed) > 0
	default:
		return true
	}
}

func (s *RateLimitService) GetTempUnschedStatus(ctx context.Context, accountID int64) (*TempUnschedState, error) {
	now := time.Now().Unix()
	if s.tempUnschedCache != nil {
		state, err := s.tempUnschedCache.GetTempUnsched(ctx, accountID)
		if err != nil {
			return nil, err
		}
		if state != nil && state.UntilUnix > now {
			return state, nil
		}
	}

	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if account == nil || account.TempUnschedulableUntil == nil {
		return nil, nil
	}
	if account.TempUnschedulableUntil.Unix() <= now {
		return nil, nil
	}

	state := &TempUnschedState{
		UntilUnix: account.TempUnschedulableUntil.Unix(),
	}

	if account.TempUnschedulableReason != "" {
		var parsed TempUnschedState
		if err := json.Unmarshal([]byte(account.TempUnschedulableReason), &parsed); err == nil {
			if parsed.UntilUnix == 0 {
				parsed.UntilUnix = state.UntilUnix
			}
			state = &parsed
		} else {
			state.ErrorMessage = account.TempUnschedulableReason
		}
	}

	if s.tempUnschedCache != nil {
		if err := s.tempUnschedCache.SetTempUnsched(ctx, accountID, state); err != nil {
			slog.Warn("temp_unsched_cache_set_failed", "account_id", accountID, "error", err)
		}
	}

	return state, nil
}

func parseRetryAfterResetTime(headers http.Header, now time.Time) *time.Time {
	if headers == nil {
		return nil
	}
	raw := strings.TrimSpace(headers.Get("Retry-After"))
	if raw == "" {
		return nil
	}
	if seconds, err := strconv.ParseFloat(raw, 64); err == nil {
		resetAt := now.Add(time.Duration(seconds * float64(time.Second)))
		return &resetAt
	}
	if parsed, err := http.ParseTime(raw); err == nil {
		return &parsed
	}
	return nil
}

type RateLimitService struct {
	accountRepo           AccountRepository
	tempUnschedCache      TempUnschedCache
	tokenCacheInvalidator TokenCacheInvalidator
	runtimeBlocker        AccountRuntimeBlocker
	codexPlanRefresher    CodexPlanRefresher
	codexProbeMu          sync.Mutex
	codexProbeLast        map[int64]time.Time
}

func NewRateLimitService(accounts AccountRepository, temp TempUnschedCache, invalidator TokenCacheInvalidator) *RateLimitService {
	return &RateLimitService{accountRepo: accounts, tempUnschedCache: temp, tokenCacheInvalidator: invalidator}
}

func (s *RateLimitService) SetCodexPlanRefresher(refresher CodexPlanRefresher) {
	s.codexPlanRefresher = refresher
}

// Record observed 429 limits, falling back to a short cooldown when upstream omits a reset time.
const (
	defaultRateLimit429Cooldown    = 60 * time.Second
	codex429ProbeMinInterval       = 30 * time.Second
	codex429ProbeTimeout           = 15 * time.Second
)

func (s *RateLimitService) persistRateLimitUntil(ctx context.Context, account *Account, until time.Time, reason string) bool {
	if s == nil || s.accountRepo == nil || account == nil || account.ID <= 0 || !until.After(time.Now()) {
		return false
	}
	var err error
	if repo, ok := s.accountRepo.(interface {
		SetRateLimitedIfLater(context.Context, int64, time.Time) error
	}); ok {
		err = repo.SetRateLimitedIfLater(ctx, account.ID, until)
	} else {
		err = s.accountRepo.SetRateLimited(ctx, account.ID, until)
	}
	if err != nil {
		slog.Warn("record OpenAI rate limit", "account_id", account.ID, "reason", reason, "error", err)
		return false
	}
	s.notifyAccountSchedulingBlocked(account, until, reason)
	return true
}

// MarkQuotaExhausted records an observed exhausted 5h/7d quota window as an
// account-level rate limit until the window resets and notifies the scheduler.
func (s *RateLimitService) MarkQuotaExhausted(ctx context.Context, account *Account, resetAt time.Time) bool {
	return s.persistRateLimitUntil(ctx, account, resetAt, "codex_quota_exhausted")
}

func (s *RateLimitService) triggerAsyncCodexPlanProbe(account *Account) {
	if s == nil || s.codexPlanRefresher == nil || account == nil || account.ID <= 0 || account.GetCredential("codex_state") != "ready" {
		return
	}
	now := time.Now()
	s.codexProbeMu.Lock()
	if s.codexProbeLast == nil {
		s.codexProbeLast = make(map[int64]time.Time)
	}
	if last, ok := s.codexProbeLast[account.ID]; ok && now.Sub(last) < codex429ProbeMinInterval {
		s.codexProbeMu.Unlock()
		return
	}
	s.codexProbeLast[account.ID] = now
	s.codexProbeMu.Unlock()

	accountID := account.ID
	refresher := s.codexPlanRefresher
	go func() {
		probeCtx, cancel := context.WithTimeout(context.Background(), codex429ProbeTimeout)
		defer cancel()
		if _, err := refresher.RefreshCodexPlan(probeCtx, accountID); err != nil {
			slog.Warn("codex_plan_probe_on_429_failed", "account_id", accountID, "error", err)
		}
	}()
}

func (s *RateLimitService) HandleUpstreamError(ctx context.Context, account *Account, statusCode int, headers http.Header, body []byte, requestedModel ...string) bool {
	if statusCode != http.StatusTooManyRequests || !account.IsOpenAIOAuth() {
		return false
	}
	now := time.Now()
	var until time.Time
	for _, v := range []*time.Time{parseRetryAfterResetTime(headers, now), calculateOpenAI429ResetTime(headers)} {
		if v != nil && v.After(until) {
			until = *v
		}
	}
	if timestamp := parseOpenAIRateLimitResetTime(body); timestamp != nil && time.Unix(*timestamp, 0).After(until) {
		until = time.Unix(*timestamp, 0)
	}
	for _, key := range []string{"requests", "tokens"} {
		if remaining := headers.Get("X-Ratelimit-Remaining-" + key); remaining != "" && remaining != "0" {
			continue
		}
		if d, err := time.ParseDuration(headers.Get("X-Ratelimit-Reset-" + key)); err == nil && now.Add(d).After(until) {
			until = now.Add(d)
		}
	}
	reason := "openai_rate_limited"
	needsAsyncProbe := false
	if !until.After(now) {
		if exhaustedUntil := account.ExhaustedQuotaResetAt(now); exhaustedUntil != nil && exhaustedUntil.After(now) {
			until = *exhaustedUntil
			reason = "codex_quota_exhausted"
		} else {
			until = now.Add(defaultRateLimit429Cooldown)
			reason = "openai_rate_limited_fallback"
			needsAsyncProbe = true
			slog.Warn("rate_limit_429_fallback_used", "account_id", account.ID, "cooldown", defaultRateLimit429Cooldown.String())
		}
	}
	if !s.persistRateLimitUntil(ctx, account, until, reason) {
		return false
	}
	if needsAsyncProbe {
		s.triggerAsyncCodexPlanProbe(account)
	}
	return true
}
