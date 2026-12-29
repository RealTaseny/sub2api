package middleware

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// GroupModelAllowlist validates the public model before any alias mapping. It
// examines every spelling of a duplicate key so parsers cannot disagree about
// which model was admitted. The following middleware rejects duplicate fields.
func GroupModelAllowlist() gin.HandlerFunc {
	return func(c *gin.Context) {
		key, ok := GetAPIKeyFromContext(c)
		if !ok || key == nil || key.Group == nil || !key.Group.ModelAllowlistEnabled() {
			c.Next()
			return
		}
		var models []string
		if m := strings.TrimSpace(c.Param("model")); m != "" {
			models = []string{m}
		} else if c.Request != nil && c.Request.Method == http.MethodPost {
			body, err := httputil.ReadRequestBodyWithPrealloc(c.Request)
			if err != nil {
				if !RejectRequestBodyReadError(c, "middleware.group_model_allowlist", err) {
					AbortWithRequestBodyReadFailure(c, "middleware.group_model_allowlist", err)
				}
				return
			}
			requestmodel.ResetRequestBody(c.Request, body)
			models = requestmodel.FromBodyCandidates(body)
		}
		for _, model := range models {
			if !key.Group.ModelAllowlist.Allows(model) {
				service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalModelConfiguration)
				MarkIngressRejected(c, IngressRejectModelNotAllowed)
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": gin.H{"type": "invalid_request_error", "code": "model_not_found", "param": "model", "message": fmt.Sprintf("Model %q is not available for this group", model)}})
				return
			}
		}
		c.Next()
	}
}
