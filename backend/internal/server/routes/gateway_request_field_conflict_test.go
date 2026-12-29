package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// TestGatewayRoutesRejectConflictingFieldsCoversGatewayRoutes 用没有开启白名单
// 的分组请求各个入口：重复声明且取值不一致的 model 必须在进入 handler 之前
// 得到 400。分组不需要任何额外配置，这正是计费绕过的前提条件。
func TestGatewayRoutesRejectConflictingFieldsCoversGatewayRoutes(t *testing.T) {
	router := newGatewayRoutesTestRouterWithGroup(allowlistGroup(service.PlatformOpenAI, false))

	const duplicate = `"model":"gpt-5.4-nano","input":"hi","model":"gpt-5.4"`
	paths := []struct {
		path string
		body string
	}{
		{"/v1/responses", `{` + duplicate + `}`},
		{"/v1/chat/completions", `{` + duplicate + `}`},
	}

	for _, tc := range paths {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code, "POST %s should be rejected, got body: %s", tc.path, w.Body.String())
		require.Contains(t, w.Body.String(), "more than once", "POST %s", tc.path)
	}
}

// 白名单开启时，不在名单内的模型仍由白名单按原有格式拒绝（404），不会被这层
// 改写成 400；两个候选都在名单内但取值不同时，由这层拒绝。
func TestGatewayRoutesRejectConflictingFieldsKeepsAllowlistResponse(t *testing.T) {
	router := newGatewayRoutesTestRouterWithGroup(allowlistGroup(service.PlatformOpenAI, true, "gpt-5.4", "gpt-5.4-nano"))

	send := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	blocked := send(`{"model":"gpt-5.4","input":"hi","model":"gpt-4.1"}`)
	require.Equal(t, http.StatusNotFound, blocked.Code, blocked.Body.String())
	require.Contains(t, blocked.Body.String(), "not available for this group")

	bothAllowed := send(`{"model":"gpt-5.4-nano","input":"hi","model":"gpt-5.4"}`)
	require.Equal(t, http.StatusBadRequest, bothAllowed.Code, bothAllowed.Body.String())
	require.Contains(t, bothAllowed.Body.String(), "more than once")
}

// 取值相同的重复字段同样拒绝：网关的 sjson 改写只改首个，改写后两者就会分叉。
func TestGatewayRoutesRejectConflictingFieldsRejectsIdenticalDuplicates(t *testing.T) {
	router := newGatewayRoutesTestRouterWithGroup(allowlistGroup(service.PlatformOpenAI, false))

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-5.4","input":"hi","reasoning":{"effort":"xhigh","effort":"xhigh"}}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "reasoning.effort")
}

// 嵌套字段取值不一致（reasoning.effort 参与计费倍率与分组推理强度上限、
// thinking.type 决定是否清洗 thinking 块）同样在进入 handler 之前拒绝。
func TestGatewayRoutesRejectConflictingNestedFields(t *testing.T) {
	cases := []struct {
		platform string
		path     string
		body     string
		field    string
	}{
		{service.PlatformOpenAI, "/v1/responses", `{"model":"gpt-5.4","reasoning":{"effort":"low","effort":"xhigh"},"input":"hi"}`, `reasoning.effort`},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			router := newGatewayRoutesTestRouterWithGroup(allowlistGroup(tc.platform, false))
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), "invalid_request_error")
			require.Contains(t, w.Body.String(), tc.field)
		})
	}
}
