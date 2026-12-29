package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSIWCEndpoints(t *testing.T) {
	for path, upstream := range map[string]string{EndpointResponses: EndpointResponses, EndpointChatCompletions: EndpointResponses, EndpointModels: EndpointModels, EndpointModels + "/gpt-6": EndpointModels, "/v1/usage": ""} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, path, nil)
		InboundEndpointMiddleware()(c)
		require.Equal(t, upstream, GetUpstreamEndpoint(c, service.PlatformOpenAI))
		service.SetOpsUpstreamEndpoint(c, EndpointResponses)
		require.Equal(t, EndpointResponses, GetUpstreamEndpoint(c, service.PlatformOpenAI))
	}
}
