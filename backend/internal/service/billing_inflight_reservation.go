package service

import (
	"context"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/google/uuid"
)

// InflightBalanceReservationCache 余额在途预留的缓存能力（可选）。
// BillingCache 的 Redis 实现同时实现此接口；未实现时在途预留自动关闭（fail-open）。
type InflightBalanceReservationCache interface {
	// ReserveInflightBalance 原子地：清理过期预留；若用户已有在途预留且
	// balance - sum(在途) < amount 则拒绝；否则登记 requestID 的预留（ttl 后自动失效）。
	// 返回是否放行以及登记前的在途合计。
	ReserveInflightBalance(ctx context.Context, userID int64, requestID string, amount, balance float64, ttl time.Duration) (bool, float64, error)
	// ReleaseInflightBalance 释放 requestID 的预留（幂等）。
	ReleaseInflightBalance(ctx context.Context, userID int64, requestID string) error
}

// InflightScopeReservationCache 订阅 / API Key 维度在途预留的缓存能力（可选），用于扣费前即可确定金额的费用；
// 未实现时这两个维度不登记预留（fail-open），准入仍按库中用量校验。
type InflightScopeReservationCache interface {
	// ReserveInflightScope 原子地清理 scope 下的过期预留并登记 requestID 的预留（ttl 后自动失效），
	// 返回登记前该 scope 下其他在途预留的合计。
	ReserveInflightScope(ctx context.Context, scope, requestID string, amount float64, ttl time.Duration) (float64, error)
	// ReleaseInflightScope 释放 scope 下 requestID 的预留（幂等）。
	ReleaseInflightScope(ctx context.Context, scope, requestID string) error
}

// InflightBalanceReservationRenewer 可选：续期仍存活的预留（流式长请求期间防止 TTL 过期）。
type InflightBalanceReservationRenewer interface {
	// RenewInflightBalance 若 requestID 仍存在则把其过期时间推迟到 now+ttl；返回是否仍存在。
	RenewInflightBalance(ctx context.Context, userID int64, requestID string, ttl time.Duration) (bool, error)
}

const (
	defaultInflightReservationTTL      = 15 * time.Minute
	defaultInflightDefaultMaxTokens    = 8192
	inflightReservationReleaseTimeout  = 2 * time.Second
	inflightReservationReserveTimeout  = 2 * time.Second
	inflightReservationRenewTimeout    = 2 * time.Second
	inflightInputBytesPerTokenEstimate = 4
	inflightUnpricedLogInterval        = time.Minute
)

// InflightReservation 一次请求的在途预留句柄。
//
// 生命周期（引用计数，归零时释放一次）：
//   - 创建时持有 1 个「handler」引用，并启动续期协程（每 ttl/3 续期一次）。
//   - handler 提交计费任务时通过 Acquire 再取一个引用，由计费任务在余额缓存
//     实际扣减之后归还（任务被丢弃时由提交方立即归还）。
//   - handler 返回时调用 HandlerDone：停止续期并归还 handler 引用。
//
// 因此预留会一直保持到「handler 结束 且 所有计费任务已完成扣减」，
// 从而消除「handler 已返回、异步计费尚未落地」窗口内的透支。handler 结束后
// 不再续期，所以最长持有时间受 TTL 约束（计费任务卡死时预留自动过期）。
// 所有方法对 nil 接收者安全。
type InflightReservation struct {
	// cache 为 nil 表示未登记余额维度的预留。
	cache     InflightBalanceReservationCache
	userID    int64
	requestID string
	amount    float64
	ttl       time.Duration
	// scopes 是同一金额在订阅 / API Key 维度登记的预留（与余额维度共用 requestID），不续期。
	scopeCache InflightScopeReservationCache
	scopes     []string

	refs        atomic.Int64
	releaseOnce sync.Once
	stopOnce    sync.Once
	closeOnce   sync.Once
	stopRenew   chan struct{}
	renewDone   chan struct{}
}

// Amount 预留金额。
func (r *InflightReservation) Amount() float64 {
	if r == nil {
		return 0
	}
	return r.amount
}

// Acquire 为一个异步计费任务增加引用；返回的 done 幂等，必须在任务结束（或被丢弃）时调用。
// 预留已释放时返回 no-op。
func (r *InflightReservation) Acquire() func() {
	if r == nil {
		return noopRelease
	}
	for {
		cur := r.refs.Load()
		if cur <= 0 {
			return noopRelease
		}
		if r.refs.CompareAndSwap(cur, cur+1) {
			break
		}
	}
	var once sync.Once
	return func() { once.Do(r.decRef) }
}

// HandlerDone handler 结束：停止续期并归还 handler 引用（幂等）。
func (r *InflightReservation) HandlerDone() {
	if r == nil {
		return
	}
	r.stopOnce.Do(func() {
		r.stopRenewal()
		r.decRef()
	})
}

// Release 立即释放预留（幂等），不论引用计数。
func (r *InflightReservation) Release() {
	if r == nil {
		return
	}
	r.stopRenewal()
	r.releaseOnce.Do(func() {
		r.refs.Store(0)
		relCtx, relCancel := context.WithTimeout(context.Background(), inflightReservationReleaseTimeout)
		defer relCancel()
		if r.cache != nil {
			if err := r.cache.ReleaseInflightBalance(relCtx, r.userID, r.requestID); err != nil {
				logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation release failed for user %d (expires by ttl): %v", r.userID, err)
			}
		}
		for _, scope := range r.scopes {
			if err := r.scopeCache.ReleaseInflightScope(relCtx, scope, r.requestID); err != nil {
				logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation release failed for %s (expires by ttl): %v", scope, err)
			}
		}
	})
}

func (r *InflightReservation) decRef() {
	if r.refs.Add(-1) <= 0 {
		r.Release()
	}
}

func (r *InflightReservation) stopRenewal() {
	if r.stopRenew == nil {
		return
	}
	r.closeOnce.Do(func() { close(r.stopRenew) })
	<-r.renewDone
}

func (r *InflightReservation) startRenewal(renewer InflightBalanceReservationRenewer) {
	interval := r.ttl / 3
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	r.stopRenew = make(chan struct{})
	r.renewDone = make(chan struct{})
	go func() {
		defer close(r.renewDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-r.stopRenew:
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), inflightReservationRenewTimeout)
				alive, err := renewer.RenewInflightBalance(ctx, r.userID, r.requestID, r.ttl)
				cancel()
				if err != nil {
					logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation renew failed for user %d: %v", r.userID, err)
					continue
				}
				if !alive {
					return
				}
			}
		}
	}()
}

type inflightReservationCtxKey struct{}

// WithInflightReservation 把预留句柄挂到 context 上，供计费任务提交时交接。
func WithInflightReservation(ctx context.Context, r *InflightReservation) context.Context {
	if r == nil {
		return ctx
	}
	return context.WithValue(ctx, inflightReservationCtxKey{}, r)
}

// InflightReservationFromContext 读取 context 中的预留句柄（可能为 nil）。
func InflightReservationFromContext(ctx context.Context) *InflightReservation {
	if ctx == nil {
		return nil
	}
	r, _ := ctx.Value(inflightReservationCtxKey{}).(*InflightReservation)
	return r
}

func noopRelease() {}

func (s *BillingCacheService) inflightReservationConfig() (config.InflightReservationConfig, bool) {
	if s == nil || s.cfg == nil {
		return config.InflightReservationConfig{}, false
	}
	cfg := s.cfg.Billing.InflightReservation
	if !cfg.Enabled || s.cfg.RunMode == config.RunModeSimple {
		return cfg, false
	}
	return cfg, true
}

// InflightReservationEnabled 是否启用余额在途预留。
func (s *BillingCacheService) InflightReservationEnabled() bool {
	_, ok := s.inflightReservationConfig()
	return ok
}

// InflightReservationFailClosedOnUnpriced 无法估算费用时是否拒绝请求（默认 false = fail-open）。
func (s *BillingCacheService) InflightReservationFailClosedOnUnpriced() bool {
	cfg, ok := s.inflightReservationConfig()
	return ok && cfg.FailClosedOnUnpriced
}

// ReserveInflightBalance 简化封装：返回释放函数，不续期、不做计费交接（预留最长存活 TTL）。
func (s *BillingCacheService) ReserveInflightBalance(ctx context.Context, user *User, group *Group, subscription *UserSubscription, estimate float64) (func(), error) {
	r, err := s.reserveInflight(ctx, user, group, subscription, estimate, false, true)
	if err != nil {
		return noopRelease, err
	}
	if r == nil {
		return noopRelease, nil
	}
	return r.Release, nil
}

// ReserveInflight 在余额模式下为本次请求登记在途预留。
//
// 必须在 CheckBillingEligibility 通过后调用。返回的句柄可能为 nil（未预留）；
// 调用方须在 handler 结束时调用 HandlerDone（nil 安全）。
//
// 以下情况直接放行且不登记预留（fail-open，保持旧行为）：
// 开关关闭 / 简易模式 / 订阅模式 / estimate <= 0 / 缓存不支持 / 余额读取失败 / Redis 执行失败。
// 仅当 Redis 明确判定 缓存余额 - 在途合计 < estimate（且已有在途请求）时返回 ErrInsufficientBalance。
func (s *BillingCacheService) ReserveInflight(ctx context.Context, user *User, group *Group, subscription *UserSubscription, estimate float64) (*InflightReservation, error) {
	return s.reserveInflight(ctx, user, group, subscription, estimate, true, true)
}

// inflightSubscriptionScope / inflightAPIKeyScope 是订阅 / API Key 维度在途预留的 scope 名。
func inflightSubscriptionScope(subscriptionID int64) string {
	return "sub:" + strconv.FormatInt(subscriptionID, 10)
}

func inflightAPIKeyScope(apiKeyID int64) string {
	return "apikey:" + strconv.FormatInt(apiKeyID, 10)
}

// reserveInflightScope 在 scope 维度为 amount 登记在途预留并挂到 res 上（res 为 nil 时新建句柄），
// 返回句柄与登记前该 scope 下其他在途预留的合计。开关关闭 / 缓存不支持 / Redis 执行失败时不登记（fail-open），合计按 0。
func (s *BillingCacheService) reserveInflightScope(ctx context.Context, res *InflightReservation, userID int64, scope string, amount float64) (*InflightReservation, float64) {
	cfg, ok := s.inflightReservationConfig()
	if !ok {
		return res, 0
	}
	sc, ok := s.cache.(InflightScopeReservationCache)
	if !ok || sc == nil {
		return res, 0
	}
	if res == nil {
		ttl := defaultInflightReservationTTL
		if cfg.TTLSeconds > 0 {
			ttl = time.Duration(cfg.TTLSeconds) * time.Second
		}
		res = &InflightReservation{userID: userID, requestID: uuid.NewString(), amount: amount, ttl: ttl}
		res.refs.Store(1)
	}
	reserveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), inflightReservationReserveTimeout)
	pending, err := sc.ReserveInflightScope(reserveCtx, scope, res.requestID, amount, res.ttl)
	cancel()
	if err != nil {
		logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation failed for %s (fail-open): %v", scope, err)
		return res, 0
	}
	res.scopeCache = sc
	res.scopes = append(res.scopes, scope)
	return res, pending
}

func (s *BillingCacheService) reserveInflight(ctx context.Context, user *User, group *Group, subscription *UserSubscription, estimate float64, renew, capped bool) (*InflightReservation, error) {
	cfg, ok := s.inflightReservationConfig()
	if !ok || user == nil {
		return nil, nil
	}
	if group != nil && group.IsSubscriptionType() && subscription != nil {
		return nil, nil
	}
	if capped && cfg.MaxReservationUSD > 0 && estimate > cfg.MaxReservationUSD {
		estimate = cfg.MaxReservationUSD
	}
	if estimate <= 0 || math.IsNaN(estimate) || math.IsInf(estimate, 0) {
		return nil, nil
	}
	rc, ok := s.cache.(InflightBalanceReservationCache)
	if !ok || rc == nil {
		return nil, nil
	}

	balance, err := s.GetUserBalance(ctx, user.ID)
	if err != nil {
		logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation balance read failed for user %d (fail-open): %v", user.ID, err)
		return nil, nil
	}

	ttl := defaultInflightReservationTTL
	if cfg.TTLSeconds > 0 {
		ttl = time.Duration(cfg.TTLSeconds) * time.Second
	}
	requestID := uuid.NewString()
	reserveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), inflightReservationReserveTimeout)
	allowed, inflight, err := rc.ReserveInflightBalance(reserveCtx, user.ID, requestID, estimate, balance, ttl)
	cancel()
	if err != nil {
		logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation failed for user %d (fail-open): %v", user.ID, err)
		return nil, nil
	}
	if !allowed {
		logger.LegacyPrintf("service.billing_cache", "inflight reservation rejected: user=%d balance=%.6f inflight=%.6f estimate=%.6f", user.ID, balance, inflight, estimate)
		return nil, ErrInsufficientBalance
	}

	r := &InflightReservation{cache: rc, userID: user.ID, requestID: requestID, amount: estimate, ttl: ttl}
	r.refs.Store(1)
	if renewer, ok := s.cache.(InflightBalanceReservationRenewer); renew && ok && renewer != nil {
		r.startRenewal(renewer)
	}
	return r, nil
}

// InflightEstimateRequest covers one Responses inference, including Chat requests
// translated to Responses. Pricing determines whether the unit is a token or request.
type InflightEstimateRequest struct {
	Model           string
	BodyBytes       int
	MaxTokens       int
	ServiceTier     string
	ReasoningEffort string
}

type inflightEstimateDeps struct {
	cfg            *config.Config
	billing        *BillingService
	resolver       *ModelPricingResolver
	resolveMapping func(ctx context.Context, groupID int64, model string) ChannelMappingResult
	userGroupRate  func(ctx context.Context, userID, groupID int64, groupDefault float64) float64
	// accountMappedModels 返回调度器可选账号对 model 的账号级映射结果（去重，不含 model 本身）。
	// Read the existing snapshot only when a direct model price is unavailable.
	accountMappedModels func(ctx context.Context, apiKey *APIKey, model string) []string
}

// inflightAccountMappedModelsFromSnapshot only considers the authenticated
// group's accounts. Ungrouped keys cannot reach the SIWC gateway.
func inflightAccountMappedModelsFromSnapshot(snap *SchedulerSnapshotService) func(context.Context, *APIKey, string) []string {
	return func(ctx context.Context, apiKey *APIKey, model string) []string {
		model = strings.TrimSpace(model)
		if apiKey == nil || apiKey.GroupID == nil || *apiKey.GroupID <= 0 || model == "" {
			return nil
		}
		accounts, _, err := snap.ListSchedulableAccounts(ctx, apiKey.GroupID, PlatformOpenAI, false)
		if err != nil {
			return nil
		}
		return accountMappedModelsFrom(accounts, model)
	}
}

func accountMappedModelsFrom(accounts []Account, model string) []string {
	var seen map[string]struct{}
	var out []string
	for i := range accounts {
		mapped, matched := accounts[i].ResolveMappedModel(model)
		mapped = strings.TrimSpace(mapped)
		if !matched || mapped == "" || mapped == model {
			continue
		}
		if seen == nil {
			seen = map[string]struct{}{}
		}
		if _, dup := seen[mapped]; dup {
			continue
		}
		seen[mapped] = struct{}{}
		out = append(out, mapped)
	}
	return out
}

var inflightUnpricedLastLog atomic.Int64

func logInflightUnpriced(model string, groupID *int64) {
	now := time.Now().UnixNano()
	last := inflightUnpricedLastLog.Load()
	if now-last < int64(inflightUnpricedLogInterval) || !inflightUnpricedLastLog.CompareAndSwap(last, now) {
		return
	}
	var gid int64
	if groupID != nil {
		gid = *groupID
	}
	logger.LegacyPrintf("service.billing_cache", "Warning: inflight reservation cannot price model=%q group=%d; request admitted without reservation (fail-open, throttled log)", model, gid)
}

// At reservation time the final upstream is not known. Price the explicit
// channel and account mappings, using the higher estimate when necessary.
func inflightBillingModelCandidates(ctx context.Context, deps inflightEstimateDeps, apiKey *APIKey, model string) (primary, fallbacks []string, upstreamInput string) {
	upstreamInput = model
	primary = []string{model}
	if apiKey == nil || apiKey.GroupID == nil {
		return primary, nil, upstreamInput
	}
	if deps.resolveMapping != nil {
		m := deps.resolveMapping(ctx, *apiKey.GroupID, model)
		if mapped := m.MappedModel; mapped != "" && mapped != model {
			upstreamInput = mapped
			if m.BillingModelSource == BillingModelSourceRequested {
				fallbacks = append(fallbacks, mapped)
			} else {
				primary = []string{mapped, model}
			}
		}
	}
	return primary, fallbacks, upstreamInput
}

func inflightPricingAt(ctx context.Context) time.Time {
	if ts := RequestPricingAtFromContext(ctx); !ts.IsZero() {
		return ts
	}
	return timezone.Now()
}

func (d inflightEstimateDeps) rate(ctx context.Context, apiKey *APIKey, pricingAt time.Time) float64 {
	rate := 1.0
	if d.cfg != nil && d.cfg.Default.RateMultiplier > 0 {
		rate = d.cfg.Default.RateMultiplier
	}
	if apiKey != nil && apiKey.GroupID != nil && apiKey.Group != nil {
		rate = apiKey.Group.RateMultiplier
		if d.userGroupRate != nil && apiKey.User != nil {
			rate = d.userGroupRate(ctx, apiKey.User.ID, *apiKey.GroupID, rate)
		}
	}
	return computePeakAwareMultiplier(apiKey, rate, pricingAt)
}

func tokenCounts(cfg config.InflightReservationConfig, bodyBytes, maxTokens int) (int, int) {
	inputTokens := 0
	if bodyBytes > 0 {
		inputTokens = bodyBytes / inflightInputBytesPerTokenEstimate
	}
	if cfg.MaxInputTokens > 0 && inputTokens > cfg.MaxInputTokens {
		inputTokens = cfg.MaxInputTokens
	}
	outputTokens := maxTokens
	if outputTokens <= 0 {
		outputTokens = cfg.DefaultMaxTokens
		if outputTokens <= 0 {
			outputTokens = defaultInflightDefaultMaxTokens
		}
	}
	if cfg.MaxOutputTokens > 0 && outputTokens > cfg.MaxOutputTokens {
		outputTokens = cfg.MaxOutputTokens
	}
	return inputTokens, outputTokens
}

func maxPerRequestPrice(resolved *ResolvedPricing) float64 {
	if resolved == nil {
		return 0
	}
	p := resolved.DefaultPerRequestPrice
	for _, tier := range resolved.RequestTiers {
		if tier.PerRequestPrice != nil && *tier.PerRequestPrice > p {
			p = *tier.PerRequestPrice
		}
	}
	return p
}

func validCost(v float64) bool { return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }

// estimateOne 估算单个候选计费模型（未乘倍率的 token 部分与按次部分分开返回，便于套用不同倍率）。
func (d inflightEstimateDeps) estimateOne(ctx context.Context, apiKey *APIKey, model string, req InflightEstimateRequest, textRate float64) float64 {
	cfg := inflightReservationCfg(d.cfg)
	var resolved *ResolvedPricing
	if d.resolver != nil {
		in := PricingInput{Model: model}
		if apiKey != nil {
			in.GroupID = apiKey.GroupID
			in.Group = apiKey.Group
		}
		resolved = d.resolver.Resolve(ctx, in)
	}

	inputTokens, outputTokens := tokenCounts(cfg, req.BodyBytes, req.MaxTokens)
	effectiveTier := ""
	switch normalizeBillingServiceTier(req.ServiceTier) {
	case "ultrafast":
		effectiveTier = "ultrafast"
	case "priority", "fast":
		if apiKey == nil || apiKey.Group == nil || !apiKey.Group.FreeOpenAIFast {
			effectiveTier = "priority"
		}
	}
	useUnifiedPricing := effectiveTier != "" || req.ReasoningEffort != ""
	pricingAt := inflightPricingAt(ctx)
	if resolved != nil && resolved.Mode == BillingModePerRequest {
		cost := maxPerRequestPrice(resolved) * textRate * resolvedChannelTimeMultiplier(resolved, pricingAt)
		if !validCost(cost) {
			return 0
		}
		return cost
	}

	var baseCost float64
	var pricing *ModelPricing
	if resolved != nil && (resolved.Mode == BillingModeToken || resolved.Mode == "") && d.resolver != nil {
		pricing = d.resolver.GetIntervalPricing(resolved, inputTokens)
	}
	if pricing == nil && d.billing != nil {
		pricing, _ = d.billing.GetModelPricing(model)
	}
	if pricing != nil {
		baseCost = (float64(inputTokens)*pricing.InputPricePerToken + float64(outputTokens)*pricing.OutputPricePerToken) * textRate * resolvedChannelTimeMultiplier(resolved, pricingAt)
	}
	if useUnifiedPricing && d.billing != nil {
		best := baseCost
		evalEffort := func(effort string) {
			costInput := CostInput{
				Ctx:             ctx,
				Model:           model,
				Tokens:          UsageTokens{InputTokens: inputTokens, OutputTokens: outputTokens},
				RequestCount:    1,
				RateMultiplier:  textRate,
				PricingAt:       pricingAt,
				ServiceTier:     effectiveTier,
				ReasoningEffort: effort,
				Resolver:        d.resolver,
				Resolved:        resolved,
			}
			if apiKey != nil && apiKey.Group != nil {
				costInput.GroupID = &apiKey.Group.ID
				costInput.Group = apiKey.Group
			}
			if b, err := d.billing.CalculateCostUnified(costInput); err == nil && b != nil && validCost(b.ActualCost) && b.ActualCost > best {
				best = b.ActualCost
			}
		}
		evalEffort(req.ReasoningEffort)
		if strings.EqualFold(req.ReasoningEffort, "max") {
			evalEffort("xhigh")
		}
		return best
	}
	if !validCost(baseCost) {
		return 0
	}
	return baseCost
}

// estimate 返回保守的单请求费用（USD，已乘倍率）；无法定价返回 (0,false)。
func (d inflightEstimateDeps) estimate(ctx context.Context, apiKey *APIKey, req InflightEstimateRequest) (float64, bool) {
	if apiKey == nil || apiKey.User == nil {
		return 0, false
	}
	if req.Model == "" {
		return 0, true
	}
	pricingAt := inflightPricingAt(ctx)
	textRate := d.rate(ctx, apiKey, pricingAt)
	if textRate <= 0 {
		// 免费分组：不计费，也无需预留。
		return 0, true
	}
	best := d.estimateForContext(ctx, apiKey, req, textRate)
	if best <= 0 {
		logInflightUnpriced(req.Model, apiKey.GroupID)
		return 0, false
	}
	return best, true
}

func (d inflightEstimateDeps) estimateForContext(ctx context.Context, apiKey *APIKey, req InflightEstimateRequest, textRate float64) float64 {
	primary, fallbacks, upstreamInput := inflightBillingModelCandidates(ctx, d, apiKey, req.Model)
	bestOf := func(models []string) float64 {
		best := 0.0
		for _, m := range models {
			if c := d.estimateOne(ctx, apiKey, m, req, textRate); c > best {
				best = c
			}
		}
		return best
	}
	best := bestOf(primary)
	if best <= 0 {
		if c := bestOf(fallbacks); c > best {
			best = c
		}
		if best <= 0 && d.accountMappedModels != nil {
			if c := bestOf(d.accountMappedModels(ctx, apiKey, upstreamInput)); c > best {
				best = c
			}
		}
	}
	return best
}

// EstimateInflightReservationCost 仅用基础定价的简化估算（保留给无 resolver 的调用方/测试）。
//
//	input_tokens  = min(bodyBytes / 4, max_input_tokens)
//	output_tokens = min(max_tokens 或 default_max_tokens, max_output_tokens)
//	cost = (input_tokens × 输入单价 + output_tokens × 输出单价) × rateMultiplier
//
// 无法取得定价时返回 (0, false)，调用方应 fail-open。
func EstimateInflightReservationCost(billing *BillingService, cfg config.InflightReservationConfig, model string, bodyBytes, maxTokens int, rateMultiplier float64) (float64, bool) {
	if billing == nil || model == "" || rateMultiplier <= 0 {
		return 0, false
	}
	pricing, err := billing.GetModelPricing(model)
	if err != nil || pricing == nil {
		return 0, false
	}
	inputTokens, outputTokens := tokenCounts(cfg, bodyBytes, maxTokens)
	cost := (float64(inputTokens)*pricing.InputPricePerToken + float64(outputTokens)*pricing.OutputPricePerToken) * rateMultiplier
	if !validCost(cost) {
		return 0, false
	}
	return cost, true
}

func inflightReservationCfg(cfg *config.Config) config.InflightReservationConfig {
	if cfg == nil {
		return config.InflightReservationConfig{}
	}
	return cfg.Billing.InflightReservation
}

func (s *OpenAIGatewayService) inflightEstimateDeps() inflightEstimateDeps {
	d := inflightEstimateDeps{cfg: s.cfg, billing: s.billingService, resolver: s.resolver}
	if s.channelService != nil {
		d.resolveMapping = s.channelService.ResolveChannelMapping
	}
	d.userGroupRate = s.ResolveUserGroupRateMultiplier
	if s.schedulerSnapshot != nil {
		d.accountMappedModels = inflightAccountMappedModelsFromSnapshot(s.schedulerSnapshot)
	}
	return d
}

// EstimateInflightReservation uses the same channel, group, and time policies as SIWC settlement.
func (s *OpenAIGatewayService) EstimateInflightReservation(ctx context.Context, apiKey *APIKey, req InflightEstimateRequest) (float64, bool) {
	if s == nil {
		return 0, false
	}
	return s.inflightEstimateDeps().estimate(ctx, apiKey, req)
}
