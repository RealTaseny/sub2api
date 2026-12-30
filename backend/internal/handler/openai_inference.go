package handler

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type OpenAIGatewayHandler struct {
	gatewayService           *service.OpenAIGatewayService
	errorPassthroughService  *service.ErrorPassthroughService
	billingCacheService      *service.BillingCacheService
	apiKeyService            *service.APIKeyService
	userService              *service.UserService
	usageService             *service.UsageService
	usageRecordWorkerPool    *service.UsageRecordWorkerPool
	contentModerationService *service.ContentModerationService
	securityAuditCoordinator *securityaudit.Coordinator
	opsService               *service.OpsService
	concurrencyHelper        *ConcurrencyHelper
	maxAccountSwitches       int
	cfg                      *config.Config
}

func NewOpenAIGatewayHandler(gateway *service.OpenAIGatewayService, concurrency *service.ConcurrencyService,
	billing *service.BillingCacheService, keys *service.APIKeyService, pool *service.UsageRecordWorkerPool,
	passthrough *service.ErrorPassthroughService, moderation *service.ContentModerationService, ops *service.OpsService, cfg *config.Config) *OpenAIGatewayHandler {
	h := &OpenAIGatewayHandler{gatewayService: gateway, errorPassthroughService: passthrough, apiKeyService: keys, billingCacheService: billing, usageRecordWorkerPool: pool,
		contentModerationService: moderation, opsService: ops, cfg: cfg, concurrencyHelper: NewConcurrencyHelper(concurrency)}
	if cfg != nil {
		h.maxAccountSwitches = max(0, cfg.Gateway.MaxAccountSwitches)
	}
	return h
}

func failoverClientGone(c *gin.Context) bool {
	if c == nil || c.Request == nil || c.Request.Context().Err() == nil {
		return false
	}
	if !c.Writer.Written() {
		c.Status(statusClientClosedRequest)
	}
	return true
}

func (h *OpenAIGatewayHandler) errorResponse(c *gin.Context, status int, code, message string) {
	failure := openai.NewSIWCError(status, code, message)
	if code == "invalid_request_error" {
		failure.Type = code
	}
	service.WriteSIWCFailure(c, nil, failure, false)
}

func (h *OpenAIGatewayHandler) billingError(c *gin.Context, err error) {
	status, code, message, after := billingErrorDetails(err)
	if after > 0 {
		c.Header("Retry-After", strconv.Itoa(after))
	}
	h.errorResponse(c, status, code, message)
}

func (h *OpenAIGatewayHandler) Images(c *gin.Context)          { h.inference(c, false) }
func (h *OpenAIGatewayHandler) Responses(c *gin.Context)       { h.inference(c, false) }
func (h *OpenAIGatewayHandler) ChatCompletions(c *gin.Context) { h.inference(c, true) }

func (h *OpenAIGatewayHandler) inference(c *gin.Context, chat bool) {
	key, ok := middleware.GetAPIKeyFromContext(c)
	subject, authed := middleware.GetAuthSubjectFromContext(c)
	if !ok || !authed || key == nil || key.User == nil {
		h.errorResponse(c, 401, "invalid_api_key", "Invalid API key.")
		return
	}
	reqLog := requestLogger(c, "handler.openai", zap.Int64("api_key_id", key.ID))
	raw, err := readLenientJSONRequestBodyWithPrealloc(c.Request, h.cfg)
	if err != nil {
		if !handleRequestBodyReadError(c, reqLog, err) {
			status, msg := requestBodyReadFailure(reqLog, c.Request, err)
			h.errorResponse(c, status, "invalid_request_error", msg)
		}
		return
	}
	imageEvent := ""
	if path := GetInboundEndpoint(c); path == "/v1/images/generations" || path == "/v1/images/edits" {
		edit := path == "/v1/images/edits"
		imageEvent = "image_generation"
		if edit {
			imageEvent = "image_edit"
		}
		raw, err = service.NormalizeCodexImages(raw, c.GetHeader("Content-Type"), edit)
		if err != nil {
			h.errorResponse(c, 400, "invalid_request_error", err.Error())
			return
		}
	}
	ctx, pricingAt := service.WithGatewayTokenRequestPricing(c.Request.Context())
	c.Request = c.Request.WithContext(ctx)
	in, err := h.gatewayService.PrepareSIWCRequest(ctx, key, raw, chat, c.GetHeader("Session-Id"))
	if err != nil {
		var failure *openai.SIWCError
		if !errors.As(err, &failure) {
			failure = openai.InvalidSIWCParam("", "Invalid request.")
		}
		service.WriteSIWCFailure(c, nil, failure, chat)
		return
	}
	in.ImageEvent = imageEvent
	if len(in.Ignored) > 0 {
		c.Header("X-SIWC-Ignored-Params", strings.Join(in.Ignored, ","))
	}
	setOpsRequestContext(c, in.Model, in.Stream)
	setOpsEndpointContext(c, "", int16(service.RequestTypeFromLegacy(in.Stream, false)))
	protocol := service.ContentModerationProtocolOpenAIResponses
	if chat {
		protocol = service.ContentModerationProtocolOpenAIChat
	}
	if decision := h.checkSecurityAudit(c, reqLog, key, subject, protocol, in.Model, raw); decision != nil && !decision.AllowNextStage {
		h.openAISecurityAuditError(c, decision)
		return
	}
	if h.rejectIfCyberSessionBlocked(c, key, raw, in.Model) {
		return
	}
	releaseUser, err := h.concurrencyHelper.AcquireUserSlotForAPIKeyWithWait(ctx, subject.UserID, subject.Concurrency, key.ID, maxConcurrencyWait)
	if err != nil {
		if !failoverClientGone(c) {
			service.WriteSIWCFailure(c, nil, siwcConcurrencyError(err, "user"), chat)
		}
		return
	}
	defer releaseUser()
	subscription, _ := middleware.GetSubscriptionFromContext(c)
	if err := h.billingCacheService.CheckBillingEligibility(ctx, key.User, key, key.Group, subscription, service.PlatformOpenAI); err != nil {
		h.billingError(c, err)
		return
	}
	estimate := tokenInflightEstimate(in.Model, raw)
	if reasoning, ok := in.Body["reasoning"].(map[string]any); ok {
		estimate.ReasoningEffort, _ = reasoning["effort"].(string)
	}
	if in.ForceUltrafast {
		estimate.ServiceTier = "ultrafast"
	} else if in.ForceFast {
		estimate.ServiceTier = "priority"
	}
	done, err := reserveInflightBalance(c, h.billingCacheService, h.gatewayService, key, subscription, estimate)
	if err != nil {
		h.billingError(c, err)
		return
	}
	defer done()
	ctx = c.Request.Context()
	h.attempt(c, key, in, func(account *service.Account) (http.Header, *openai.SIWCError) {
		result, failure := h.gatewayService.ForwardSIWC(c, account, in)
		if result == nil {
			return nil, failure
		}
		h.recordCyberPolicyIfMarked(c, key, account, in.Model, raw)
		h.recordOpenAISafetyIfMarked(c, key, account, in.Model, raw)
		if failure == nil && in.ImageEvent == "" {
			h.gatewayService.BindSIWCSession(ctx, *key.GroupID, in, account.ID)
		}
		// Every attempted stream exits through this single billing site. In
		// particular a committed error can carry real, nonzero usage.
		if failure == nil || c.Writer.Written() && result.HasSIWCUsage() {
			usage := &service.OpenAIRecordUsageInput{
				Result: result, APIKey: key, User: key.User, Account: account, Subscription: subscription,
				APIKeyService: h.apiKeyService, InboundEndpoint: GetInboundEndpoint(c), UpstreamEndpoint: result.UpstreamEndpoint,
				UserAgent: c.GetHeader("User-Agent"), IPAddress: ip.GetClientIP(c), SessionID: c.GetHeader("Session-Id"),
				RequestPayloadHash: service.HashUsageRequestPayload(raw), PricingAt: pricingAt, QuotaPlatform: service.PlatformOpenAI,
				ChannelUsageFields: in.Mapping.ToUsageFields(in.Model, result.UpstreamModel),
				CyberBlocked:       service.GetOpsCyberPolicy(c) != nil,
			}
			h.submitMandatoryUsageRecordTask(ctx, func(taskCtx context.Context) {
				if err := h.gatewayService.RecordUsage(taskCtx, usage); err != nil {
					reqLog.Error("SIWC usage settlement failed", zap.Int64("account_id", account.ID), zap.Error(err))
				}
			})
		}
		if result.ClientDisconnect {
			// The usage drain above must never trigger a new account attempt.
			return result.ResponseHeaders, nil
		}
		return result.ResponseHeaders, failure
	})
}

func (h *OpenAIGatewayHandler) Models(c *gin.Context) {
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil || key.Group == nil || key.GroupID == nil {
		h.errorResponse(c, 401, "invalid_api_key", "Invalid API key.")
		return
	}
	requested := c.Param("model")
	query := ""
	if requested == "" {
		query = c.Request.URL.RawQuery
	}
	setOpsRequestContext(c, requested, false)
	service.SetActualOpenAIUpstreamEndpoint(c, "/v1/models")
	in := h.gatewayService.SIWCModelSelection(c.Request.Context(), key.Group, requested)
	h.attempt(c, key, in, func(account *service.Account) (http.Header, *openai.SIWCError) {
		result, failure := h.gatewayService.SIWCModels(c.Request.Context(), account, key.Group, c.Request.Header, query, requested)
		if failure == nil {
			maps.Copy(c.Writer.Header(), result.Headers)
			c.Data(http.StatusOK, "application/json", result.Body)
		}
		return result.Headers, failure
	})
}

func (h *OpenAIGatewayHandler) attempt(c *gin.Context, key *service.APIKey, in *service.SIWCInference,
	forward func(*service.Account) (http.Header, *openai.SIWCError)) {
	ctx := c.Request.Context()
	service.BindErrorPassthroughService(c, h.errorPassthroughService)
	excluded := map[int64]bool{}
	var headers http.Header
	var failure *openai.SIWCError
	for {
		if failoverClientGone(c) {
			return
		}
		selection, err := h.gatewayService.SelectSIWCAccount(ctx, *key.GroupID, in, excluded)
		if err != nil {
			if failure == nil {
				if errors.As(err, &failure) {
					service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalModelConfiguration)
					break
				}
				markOpsRoutingCapacityLimitedIfNoAvailable(c, err)
				failure = openai.NewSIWCError(503, "no_available_accounts", "No available ChatGPT accounts for this request.")
			}
			break
		}
		account := selection.Account
		release := selection.ReleaseFunc
		if !selection.Acquired {
			release, err = h.concurrencyHelper.acquireAccount(ctx, account)
			if err != nil {
				if failure == nil {
					failure = siwcConcurrencyError(err, "account")
				}
				break
			}
		}
		setOpsSelectedAccount(c, account.ID, account.Platform)
		if rejectSelectedAccountIfModerated(c, account.ID, release, h.openAISecurityAuditError) {
			return
		}
		headers, failure = func() (http.Header, *openai.SIWCError) {
			defer release()
			return forward(account)
		}()
		if failure == nil || failoverClientGone(c) {
			return
		}
		service.RecordSIWCUpstreamFailure(c, account, headers, failure)
		// Written includes every committed header, comment and delta, even
		// if no model content has been received yet.
		if c.Writer.Written() || (in != nil && in.CodexImage) || len(excluded) >= h.maxAccountSwitches || !canSwitchSIWCAccount(failure) {
			break
		}
		excluded[account.ID] = true
	}
	if !failoverClientGone(c) {
		service.WriteSIWCFailure(c, headers, failure, in != nil && in.Chat)
	}
}

func siwcConcurrencyError(err error, slot string) *openai.SIWCError {
	status, typ, code, message := concurrencyErrorResponse(err, slot)
	failure := openai.NewSIWCError(status, code, message)
	failure.Type = typ
	return failure
}

func canSwitchSIWCAccount(e *openai.SIWCError) bool {
	if e.Code == "cyber_policy" || e.Code == "invalid_upstream_response" {
		return false
	}
	switch e.Status {
	case 401, 429, 503:
		return true
	case 403:
		return e.Code == "subscription_sharing_user_not_eligible" || e.Code == "chatgpt_consent_required"
	case 502:
		return e.Code == "credential_refresh_failed" || e.Code == "proxy_unavailable" || e.Code == "chatgpt_client_rejected" || e.Code == "codex_login_required"
	}
	return false
}
