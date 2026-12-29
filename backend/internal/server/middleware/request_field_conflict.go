package middleware

import (
	"fmt"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"

	"github.com/gin-gonic/gin"
)

// RejectConflictingRequestFields ensures scheduling, billing and inference use the same unambiguous values.
func RejectConflictingRequestFields() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request == nil || c.Request.Body == nil || c.Request.Body == http.NoBody {
			c.Next()
			return
		}
		switch c.Request.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch:
		default:
			c.Next()
			return
		}
		body, err := httputil.ReadRequestBodyWithPrealloc(c.Request)
		if err != nil {
			if RejectRequestBodyReadError(c, "middleware.request_field_conflict", err) {
				return
			}
			AbortWithRequestBodyReadFailure(c, "middleware.request_field_conflict", err)
			return
		}
		if doc := requestmodel.TrimUTF8BOM(body); len(doc) != len(body) && requestmodel.LooksLikeJSON(doc) {
			body = doc
		}
		requestmodel.ResetRequestBody(c.Request, body)

		field, conflict := requestmodel.ConflictingField(body)
		if !conflict {
			c.Next()
			return
		}
		MarkIngressRejected(c, IngressRejectConflictingRequestFields)
		// 字段名来自客户端请求体，回显时加引号并限制在 64 个字符以内。
		writeGatewayInvalidRequest(c, http.StatusBadRequest, fmt.Sprintf("Request body declares field %.64q more than once", field))
		c.Abort()
	}
}

func writeGatewayInvalidRequest(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"error": gin.H{"type": "invalid_request_error", "message": message}})
}
