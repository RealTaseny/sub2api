package handler

import (
	"net/http"
	"sync"

	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const pendingAccountModerationContextKey = "sub2api.content_moderation.pending_account"

type pendingAccountModeration struct {
	mu             sync.Mutex
	svc            *service.ContentModerationService
	reqLog         *zap.Logger
	input          service.ContentModerationCheckInput
	checkedNonExcl bool
	cachedDecision *securityaudit.Decision
}

func deferAccountModerationIfNeeded(
	c *gin.Context,
	reqLog *zap.Logger,
	svc *service.ContentModerationService,
	input service.ContentModerationCheckInput,
) bool {
	if c == nil || c.Request == nil || svc == nil || input.AccountID > 0 {
		return false
	}
	if !svc.ShouldDeferForAccountExclusion(c.Request.Context(), input) {
		return false
	}
	clonedInput := input
	if input.GroupID != nil {
		gid := *input.GroupID
		clonedInput.GroupID = &gid
	}
	// 复制切片以防止调用方（如异步生图提交阶段）清空外层缓冲引用。
	clonedInput.Body = append([]byte(nil), input.Body...)
	c.Set(pendingAccountModerationContextKey, &pendingAccountModeration{
		svc:    svc,
		reqLog: reqLog,
		input:  clonedInput,
	})
	return true
}

func checkSelectedAccountModeration(c *gin.Context, accountID int64) *securityaudit.Decision {
	if c == nil || c.Request == nil || accountID <= 0 {
		return nil
	}
	raw, exists := c.Get(pendingAccountModerationContextKey)
	if !exists || raw == nil {
		return nil
	}
	pending, ok := raw.(*pendingAccountModeration)
	if !ok || pending == nil || pending.svc == nil {
		return nil
	}

	ctx := c.Request.Context()
	// 选定账户命中内存排除集：全局最优先直接忽略（O(1) 内存查找，0 数据库/Redis 查询）。
	if pending.svc.IsAccountExcluded(ctx, accountID) {
		return nil
	}

	pending.mu.Lock()
	defer pending.mu.Unlock()
	if pending.checkedNonExcl {
		return pending.cachedDecision
	}

	checkInput := pending.input
	checkInput.AccountID = accountID
	legacyDecision := runContentModerationWithInput(ctx, pending.reqLog, pending.svc, checkInput)
	pending.checkedNonExcl = true
	if legacyDecision == nil {
		return nil
	}

	decision := securityaudit.Decision{
		Kind:           securityaudit.DecisionAllow,
		HTTPStatus:     http.StatusOK,
		AllowNextStage: true,
		Legacy: &securityaudit.LegacyDecision{
			Allowed:    legacyDecision.Allowed,
			Blocked:    legacyDecision.Blocked,
			Flagged:    legacyDecision.Flagged,
			Message:    legacyDecision.Message,
			StatusCode: legacyDecision.StatusCode,
			ErrorCode:  "content_policy_violation",
			Action:     legacyDecision.Action,
		},
	}
	if legacyDecision.Blocked {
		decision.Kind = securityaudit.DecisionBlock
		decision.HTTPStatus = contentModerationStatus(legacyDecision)
		decision.ErrorCode = "content_policy_violation"
		decision.ClientMessage = legacyDecision.Message
		decision.AllowNextStage = false
	}
	pending.cachedDecision = &decision
	if !decision.AllowNextStage {
		return &decision
	}
	return nil
}

func rejectSelectedAccountIfModerated(
	c *gin.Context,
	accountID int64,
	releaseFunc func(),
	writeErr func(*gin.Context, *securityaudit.Decision),
) bool {
	decision := checkSelectedAccountModeration(c, accountID)
	if decision == nil || decision.AllowNextStage {
		return false
	}
	if releaseFunc != nil {
		releaseFunc()
	}
	if writeErr != nil {
		writeErr(c, decision)
	}
	return true
}
