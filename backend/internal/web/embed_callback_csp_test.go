//go:build embed

package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestEmbeddedCallbackAndFingerprintCSP(t *testing.T) {
	router := gin.New()
	router.Use(middleware.SecurityHeaders(config.CSPConfig{Enabled: true, Policy: config.DefaultCSPPolicy}, nil), ServeEmbeddedFrontend())
	request := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	callback := request("/auth/callback?code=not-for-the-panel&state=sample")
	require.Equal(t, http.StatusOK, callback.Code)
	require.Contains(t, callback.Header().Get("Content-Type"), "text/html")
	require.Contains(t, callback.Body.String(), `id="app"`)
	require.NotContains(t, callback.Body.String(), "not-for-the-panel")
	policy := callback.Header().Get("Content-Security-Policy")
	require.Contains(t, policy, "'wasm-unsafe-eval'")
	require.Contains(t, policy, "worker-src 'self'")
	require.NotContains(t, policy, "'unsafe-eval'")
	require.NotContains(t, policy, middleware.NonceTemplate)
	for _, path := range []string{"/api/v1/admin/openai/session-status", "/v1/responses", "/v1/models", "/api/v1/admin/fingerprint/assets/manifest.json"} {
		require.Equal(t, http.StatusNotFound, request(path).Code, path)
	}
}
