package handler

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const (
	EndpointChatCompletions = "/v1/chat/completions"
	EndpointResponses       = "/v1/responses"
	EndpointModels          = "/v1/models"
	ctxKeyInboundEndpoint   = "_gateway_inbound_endpoint"
)

func NormalizeInboundEndpoint(path string) string {
	path = strings.TrimSuffix(strings.TrimSpace(path), "/")
	if strings.HasPrefix(path, EndpointModels+"/") {
		return EndpointModels
	}
	return path
}

func InboundEndpointMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set(ctxKeyInboundEndpoint, GetInboundEndpoint(c))
		c.Next()
	}
}

func GetInboundEndpoint(c *gin.Context) string {
	if c == nil {
		return ""
	}
	if endpoint := c.GetString(ctxKeyInboundEndpoint); endpoint != "" {
		return endpoint
	}
	if c.Request != nil && c.Request.URL != nil {
		return NormalizeInboundEndpoint(c.Request.URL.Path)
	}
	return NormalizeInboundEndpoint(c.FullPath())
}

func GetUpstreamEndpoint(c *gin.Context, platform string) string {
	if ep := service.GetOpsUpstreamEndpoint(c); ep != "" {
		return ep
	}
	if ep := service.GetActualOpenAIUpstreamEndpoint(c); ep != "" {
		return ep
	}
	switch GetInboundEndpoint(c) {
	case EndpointResponses, EndpointChatCompletions:
		return EndpointResponses
	case EndpointModels:
		return EndpointModels
	default:
		return ""
	}
}
