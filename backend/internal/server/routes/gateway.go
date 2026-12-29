package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// RegisterGatewayRoutes keeps image routes behind the same API key and group checks.
func RegisterGatewayRoutes(r *gin.Engine, h *handler.Handlers, apiKeyAuth middleware.APIKeyAuthMiddleware, ops *service.OpsService, cfg *config.Config) {
	v1 := r.Group("/v1")
	budget := httputil.NewBodyMemoryBudget(cfg.Gateway.RequestBodyMemoryBudgetBytes)
	v1.Use(middleware.RequestBodyLimit(cfg.Gateway.MaxBodySize, budget),
		middleware.ClientRequestID(), handler.OpsErrorLoggerMiddleware(ops),
		handler.InboundEndpointMiddleware(), gin.HandlerFunc(apiKeyAuth), middleware.RequireActiveOpenAIGroup)
	v1.GET("/usage", h.OpenAIGateway.Usage)
	v1.GET("/sub2api/billing", h.OpenAIGateway.KeyBillingInfo)
	v1.Use(middleware.GroupModelAllowlist(), middleware.RejectConflictingRequestFields())
	v1.GET("/models", h.OpenAIGateway.Models)
	v1.GET("/models/:model", h.OpenAIGateway.Models)
	v1.POST("/responses", h.OpenAIGateway.Responses)
	v1.POST("/images/generations", h.OpenAIGateway.Images)
	v1.POST("/images/edits", h.OpenAIGateway.Images)
	v1.POST("/chat/completions", h.OpenAIGateway.ChatCompletions)
}
