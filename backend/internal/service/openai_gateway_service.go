package service

import (
	"context"
	"crypto/rand"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/gin-gonic/gin"
)

// SIWCUsageSnapshot represents SIWC plan usage limits from response headers
type SIWCUsageSnapshot struct {
	PrimaryUsedPercent          *float64 `json:"primary_used_percent,omitempty"`
	PrimaryResetAfterSeconds    *int     `json:"primary_reset_after_seconds,omitempty"`
	PrimaryWindowMinutes        *int     `json:"primary_window_minutes,omitempty"`
	SecondaryUsedPercent        *float64 `json:"secondary_used_percent,omitempty"`
	SecondaryResetAfterSeconds  *int     `json:"secondary_reset_after_seconds,omitempty"`
	SecondaryWindowMinutes      *int     `json:"secondary_window_minutes,omitempty"`
	PrimaryOverSecondaryPercent *float64 `json:"primary_over_secondary_percent,omitempty"`
	UpdatedAt                   string   `json:"updated_at,omitempty"`
}

// NormalizedSIWCLimits contains normalized 5h/7d rate limit data
type NormalizedSIWCLimits struct {
	Used5hPercent   *float64
	Reset5hSeconds  *int
	Window5hMinutes *int
	Used7dPercent   *float64
	Reset7dSeconds  *int
	Window7dMinutes *int
}

// Normalize labels only durations reported by the upstream. Primary and
// secondary can be interchanged, and some responses omit window lengths.
func (s *SIWCUsageSnapshot) Normalize() *NormalizedSIWCLimits {
	if s == nil {
		return nil
	}
	var result NormalizedSIWCLimits
	assign := func(minutes *int, percent *float64, reset *int) {
		if minutes == nil {
			return
		}
		switch *minutes {
		case 5 * 60:
			result.Used5hPercent, result.Reset5hSeconds, result.Window5hMinutes = percent, reset, minutes
		case 7 * 24 * 60:
			result.Used7dPercent, result.Reset7dSeconds, result.Window7dMinutes = percent, reset, minutes
		}
	}
	assign(s.PrimaryWindowMinutes, s.PrimaryUsedPercent, s.PrimaryResetAfterSeconds)
	assign(s.SecondaryWindowMinutes, s.SecondaryUsedPercent, s.SecondaryResetAfterSeconds)
	if result.Window5hMinutes == nil && result.Window7dMinutes == nil {
		return nil
	}
	return &result
}

// OpenAIUsage represents OpenAI API response usage
type OpenAIUsage struct {
	InputTokens                 int `json:"input_tokens"`
	ImageInputTokens            int `json:"image_input_tokens,omitempty"`
	ImageCacheReadTokens        int `json:"image_cache_read_tokens,omitempty"`
	OutputTokens                int `json:"output_tokens"`
	CacheCreationInputTokens    int `json:"cache_creation_input_tokens,omitempty"`
	CacheCreation5mTokens       int `json:"cache_creation_5m_tokens,omitempty"`
	CacheCreation1hTokens       int `json:"cache_creation_1h_tokens,omitempty"`
	CacheCreation30mInputTokens int `json:"cache_creation_30m_input_tokens,omitempty"`
	CacheCreation12hInputTokens int `json:"cache_creation_12h_input_tokens,omitempty"`
	CacheReadInputTokens        int `json:"cache_read_input_tokens,omitempty"`
	ImageOutputTokens           int `json:"image_output_tokens,omitempty"`
}

// OpenAIForwardResult represents the result of forwarding
type OpenAIForwardResult struct {
	ImageCount int
	quota      siwcQuotaObservation
	RequestID  string
	ResponseID string
	// UpstreamHeaders 是直接上游的响应头，用于按账户配置解析上游请求标识。
	UpstreamHeaders http.Header
	Usage           OpenAIUsage
	Model           string // 原始模型（用于响应和日志显示）
	// BillingModel is the model used for cost calculation.
	// When non-empty, CalculateCost uses this instead of Model.
	BillingModel string
	// UpstreamModel is the actual model sent to the upstream provider after mapping.
	// Empty when no mapping was applied (requested model was used as-is).
	UpstreamModel string
	// UpstreamResponseModel is captured from the raw successful upstream
	// response before any client-facing rewrite or protocol conversion.
	UpstreamResponseModel         string
	UpstreamResponseModelConflict bool
	// UpstreamResponseServiceTier is the tier the upstream reports having used
	// (response service_tier: "priority" / "default" / "flex" / ...); "" when not declared.
	UpstreamResponseServiceTier string
	// UpstreamEndpoint is the actual upstream API path used for this request.
	// It avoids guessing when one downstream protocol can use multiple upstream endpoints.
	UpstreamEndpoint string
	// ServiceTier is the final tier sent upstream after policy rewriting.
	// The upstream response declaration remains separate above and is reconciled
	// at usage-recording time, where the credential protocol is available.
	ServiceTier *string
	// ReasoningEffort is extracted from request body (reasoning.effort) or derived from model suffix
	// after group policy rewriting and model-family remapping.
	// Stored for usage records display; nil means not provided / not applicable.
	ReasoningEffort *string
	// RequestedReasoningEffort is the client-requested effort before mapping.
	// Empty/nil means it should fall back to ReasoningEffort at persistence.
	RequestedReasoningEffort *string
	Stream                   bool
	ResponseHeaders          http.Header
	Duration                 time.Duration
	FirstTokenMs             *int
	ClientDisconnect         bool
}

const openAIResponsesUpstreamEndpoint = "/v1/responses"

// SetActualOpenAIUpstreamEndpoint records the endpoint selected by the current
// forwarding attempt. It covers error paths where no OpenAIForwardResult is
// available for usage and operations logging.
func SetActualOpenAIUpstreamEndpoint(c *gin.Context, endpoint string) {
	if c == nil {
		return
	}
	if endpoint = strings.TrimSpace(endpoint); endpoint != "" {
		c.Set(openAIUpstreamEndpointContextKey, endpoint)
	}
}

// ClearActualOpenAIUpstreamEndpoint 清理当前转发尝试记录的端点。
// Handler 会在账号 failover 尝试间复用同一个 Gin context，因此每次尝试
// 都必须从无残留状态开始。
func ClearActualOpenAIUpstreamEndpoint(c *gin.Context) {
	if c == nil {
		return
	}
	c.Set(openAIUpstreamEndpointContextKey, "")
}

// GetActualOpenAIUpstreamEndpoint returns the endpoint recorded by the latest
// forwarding attempt in this request.
func GetActualOpenAIUpstreamEndpoint(c *gin.Context) string {
	if c == nil {
		return ""
	}
	value, exists := c.Get(openAIUpstreamEndpointContextKey)
	if !exists {
		return ""
	}
	endpoint, _ := value.(string)
	return strings.TrimSpace(endpoint)
}

// A partial observation must not suppress a subsequent, more complete one.
type quotaWriteKey struct {
	accountID          int64
	fiveHour, sevenDay bool
}

type accountWriteThrottle struct {
	minInterval time.Duration
	mu          sync.Mutex
	lastByID    map[quotaWriteKey]time.Time
}

func newAccountWriteThrottle(minInterval time.Duration) *accountWriteThrottle {
	return &accountWriteThrottle{
		minInterval: minInterval,
		lastByID:    make(map[quotaWriteKey]time.Time),
	}
}

func (t *accountWriteThrottle) Allow(id quotaWriteKey, now time.Time) bool {
	if t == nil || id.accountID <= 0 || t.minInterval <= 0 {
		return true
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if last, ok := t.lastByID[id]; ok && now.Sub(last) < t.minInterval {
		return false
	}
	t.lastByID[id] = now

	if len(t.lastByID) > 4096 {
		cutoff := now.Add(-4 * t.minInterval)
		for accountID, writtenAt := range t.lastByID {
			if writtenAt.Before(cutoff) {
				delete(t.lastByID, accountID)
			}
		}
	}

	return true
}

var defaultSIWCSnapshotPersistThrottle = newAccountWriteThrottle(siwcSnapshotPersistMinInterval)

// OpenAIGatewayService handles OpenAI API gateway operations
type OpenAIGatewayService struct {
	accountRepo           AccountRepository
	usageLogRepo          UsageLogRepository
	usageBillingRepo      UsageBillingRepository
	userRepo              UserRepository
	userSubRepo           UserSubscriptionRepository
	cache                 GatewayCache
	cfg                   *config.Config
	schedulerSnapshot     *SchedulerSnapshotService
	concurrencyService    *ConcurrencyService
	billingService        *BillingService
	rateLimitService      *RateLimitService
	billingCacheService   *BillingCacheService
	userGroupRateResolver *userGroupRateResolver
	httpUpstream          HTTPUpstream
	deferredService       *DeferredService
	openAITokenProvider   siwcTokenSource
	codexRefresh          *OAuthRefreshAPI
	proxyRepo             ProxyRepository
	resolver              *ModelPricingResolver
	channelService        *ChannelService
	balanceNotifyService  *BalanceNotifyService
	settingService        *SettingService
	userPlatformQuotaRepo UserPlatformQuotaRepository

	siwcSnapshotThrottle *accountWriteThrottle
	runtimeBlocks        sync.Map
	sessionSecret        [32]byte
	responseHeaderFilter *responseheaders.CompiledHeaderFilter
}

// NewOpenAIGatewayService creates a new OpenAIGatewayService
func NewOpenAIGatewayService(
	accountRepo AccountRepository,
	usageLogRepo UsageLogRepository,
	usageBillingRepo UsageBillingRepository,
	userRepo UserRepository,
	userSubRepo UserSubscriptionRepository,
	userGroupRateRepo UserGroupRateRepository,
	cache GatewayCache,
	cfg *config.Config,
	schedulerSnapshot *SchedulerSnapshotService,
	concurrencyService *ConcurrencyService,
	billingService *BillingService,
	rateLimitService *RateLimitService,
	billingCacheService *BillingCacheService,
	httpUpstream HTTPUpstream,
	deferredService *DeferredService,
	openAITokenProvider *OpenAITokenProvider,
	proxyRepo ProxyRepository,
	resolver *ModelPricingResolver,
	channelService *ChannelService,
	balanceNotifyService *BalanceNotifyService,
	settingService *SettingService,
	userPlatformQuotaRepo UserPlatformQuotaRepository,
) *OpenAIGatewayService {
	svc := &OpenAIGatewayService{
		accountRepo:         accountRepo,
		usageLogRepo:        usageLogRepo,
		usageBillingRepo:    usageBillingRepo,
		userRepo:            userRepo,
		userSubRepo:         userSubRepo,
		cache:               cache,
		cfg:                 cfg,
		schedulerSnapshot:   schedulerSnapshot,
		concurrencyService:  concurrencyService,
		billingService:      billingService,
		rateLimitService:    rateLimitService,
		billingCacheService: billingCacheService,
		userGroupRateResolver: newUserGroupRateResolver(
			userGroupRateRepo,
			nil,
			resolveUserGroupRateCacheTTL(cfg),
			nil,
			"service.openai_gateway",
		),
		httpUpstream:          httpUpstream,
		deferredService:       deferredService,
		openAITokenProvider:   openAITokenProvider,
		proxyRepo:             proxyRepo,
		resolver:              resolver,
		channelService:        channelService,
		balanceNotifyService:  balanceNotifyService,
		settingService:        settingService,
		userPlatformQuotaRepo: userPlatformQuotaRepo,
		siwcSnapshotThrottle:  newAccountWriteThrottle(siwcSnapshotPersistMinInterval),
	}
	if openAITokenProvider != nil {
		svc.codexRefresh = openAITokenProvider.refreshAPI
	}
	if cfg != nil {
		svc.responseHeaderFilter = responseheaders.CompileHeaderFilter(cfg.Security.ResponseHeaders)
	}
	if rateLimitService != nil {
		rateLimitService.SetAccountRuntimeBlocker(svc)
	}
	_, _ = rand.Read(svc.sessionSecret[:])
	return svc
}

// ResolveChannelMapping 解析渠道级模型映射（代理到 ChannelService）
func (s *OpenAIGatewayService) ResolveChannelMapping(ctx context.Context, groupID int64, model string) ChannelMappingResult {
	if s.channelService == nil {
		return ChannelMappingResult{MappedModel: model}
	}
	return s.channelService.ResolveChannelMapping(ctx, groupID, model)
}

// IsModelRestricted 检查模型是否被渠道限制（代理到 ChannelService）
func (s *OpenAIGatewayService) IsModelRestricted(ctx context.Context, groupID int64, model string) bool {
	if s.channelService == nil {
		return false
	}
	return s.channelService.IsModelRestricted(ctx, groupID, model)
}

func (s *OpenAIGatewayService) getSIWCSnapshotThrottle() *accountWriteThrottle {
	if s != nil && s.siwcSnapshotThrottle != nil {
		return s.siwcSnapshotThrottle
	}
	return defaultSIWCSnapshotPersistThrottle
}

func (s *OpenAIGatewayService) billingDeps() *billingDeps {
	return &billingDeps{
		accountRepo:           s.accountRepo,
		userRepo:              s.userRepo,
		userSubRepo:           s.userSubRepo,
		billingCacheService:   s.billingCacheService,
		deferredService:       s.deferredService,
		balanceNotifyService:  s.balanceNotifyService,
		userPlatformQuotaRepo: s.userPlatformQuotaRepo,
	}
}

const (
	siwcSnapshotPersistMinInterval   = 30 * time.Second
	openAIUpstreamEndpointContextKey = "openai_actual_upstream_endpoint"
)
