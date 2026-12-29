package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	"github.com/gin-gonic/gin"
)

func (h *OpenAIGatewayHandler) openAISecurityAuditError(c *gin.Context, decision *securityaudit.Decision) {
	if decision == nil {
		return
	}
	status := securityAuditStatus(decision)
	code := securityAuditErrorCode(decision)
	msg := securityAuditMessage(decision)
	if decision.Legacy != nil && decision.Legacy.Blocked {
		h.errorResponse(c, status, code, msg)
		return
	}
	errType := "api_error"
	if decision.Kind == securityaudit.DecisionBlock {
		errType = "permission_error"
	}
	c.JSON(status, gin.H{"error": gin.H{
		"type": errType, "code": code, "message": msg,
	}})
}
