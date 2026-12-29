package openai

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSIWCResponsesNormalization(t *testing.T) {
	req, err := NormalizeSIWCResponses([]byte(`{"model":"gpt-6","input":"hello","store":true,"temperature":0,"top_p":0.7,"metadata":{},"max_tool_calls":1,"unknown":9007199254740993}`), false)
	require.NoError(t, err)
	require.False(t, req.Stream)
	require.Equal(t, []string{"store", "temperature", "top_p", "metadata", "max_tool_calls"}, req.Ignored)
	wire, err := json.Marshal(req.Body)
	require.NoError(t, err)
	require.JSONEq(t, `{"model":"gpt-6","input":[{"role":"user","content":"hello"}],"store":false,"stream":true,"unknown":9007199254740993}`, string(wire))
	require.Contains(t, string(wire), "9007199254740993")
	req, err = NormalizeSIWCResponses([]byte(`{"model":"gpt-6","input":[{"type":"message","role":"system","content":"hi"},{"role":"system","content":"2"}],"stream":true}`), true)
	require.NoError(t, err)
	require.True(t, req.Stream)
	input, ok := req.Body["input"].([]any)
	require.True(t, ok)
	first, ok := input[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "developer", first["role"])
	second, ok := input[1].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "system", second["role"])
	for _, key := range []string{"store", "temperature", "top_p", "metadata", "user", "safety_identifier", "truncation", "prompt_cache_retention", "max_tool_calls", "previous_response_id", "conversation", "background"} {
		raw := []byte(`{"model":"m","input":"hi","` + key + `":true}`)
		_, err = NormalizeSIWCResponses(raw, true)
		require.Error(t, err, key)
		var invalid *SIWCError
		require.ErrorAs(t, err, &invalid)
		require.Equal(t, key, invalid.Param)
		if key == "previous_response_id" || key == "conversation" || key == "background" {
			_, err = NormalizeSIWCResponses(raw, false)
			require.Error(t, err, key)
		}
	}
	for _, invalid := range []string{"null", "[]", `{"model":"x","stream":"true"}`, `{"model":"x"}{}`, `{"input":"x"}`} {
		_, err = NormalizeSIWCResponses([]byte(invalid), false)
		require.Error(t, err)
	}
}

func TestSIWCSessionAffinity(t *testing.T) {
	get := func(body, key, hint string) string {
		req, err := NormalizeSIWCResponses([]byte(body), false)
		require.NoError(t, err)
		id := SIWCSessionID(req.Body, []byte(key), hint)
		require.Equal(t, id, req.Body["prompt_cache_key"])
		return id
	}
	first := `{"model":"m","input":"private"}`
	later := `{"model":"m","input":[{"content":"private","role":"user"},{"role":"assistant","content":"hi"}]}`
	id := get(first, "key", "")
	require.Len(t, id, 32)
	require.NotContains(t, id, "private")
	require.Equal(t, id, get(later, "key", ""))
	require.NotEqual(t, id, get(first, "different", ""))
	require.Equal(t, "provided", get(first, "key", "provided"))
	require.NotEqual(t, "caller", get(`{"model":"m","prompt_cache_key":"caller"}`, "key", ""))
}

func TestSIWCSSEOutputPatcher(t *testing.T) {
	for _, terminal := range []string{"response.completed", "response.incomplete"} {
		var p SIWCSSEOutputPatcher
		for _, i := range []int{3, 0, 3} {
			p.Patch(map[string]any{"type": "response.output_item.done", "output_index": i, "item": map[string]any{"id": i}})
		}
		resp := map[string]any{"output": []any{}}
		event := map[string]any{"type": terminal, "response": resp}
		p.Patch(event)
		require.Equal(t, []any{map[string]any{"id": 0}, map[string]any{"id": 3}}, resp["output"])
		resp["output"] = []any{1}
		p.Patch(event)
		require.Equal(t, []any{1}, resp["output"])
	}
}

func TestSIWCFailureMapping(t *testing.T) {
	for code, status := range map[string]int{
		SIWCUsageLimitCode: 429, "subscription_sharing_usage_unavailable": 503,
		"subscription_sharing_user_unavailable": 503, "subscription_sharing_user_not_eligible": 403,
		"subscription_sharing_route_not_supported": 403, "subscription_sharing_invalid_user": 401,
		"subscription_sharing_unsupported_capability": 400, "chatpass_v2_any": 403, "unknown": 502,
	} {
		failure := SIWCFailure(map[string]any{"response": map[string]any{"error": map[string]any{"code": code}}})
		require.Equal(t, status, failure.Status, code)
		httpErr := NormalizeSIWCErrorBody(502, []byte(`{"detail":{"message":"message","code":"`+code+`"}}`))
		require.Equal(t, status, httpErr.Status)
		require.Equal(t, "message", httpErr.Message)
		headers := http.Header{}
		failure.Headers(headers)
		require.Equal(t, code == SIWCUsageLimitCode, headers.Get("X-Should-Retry") == "false")
		require.Equal(t, status == 401, headers.Get("WWW-Authenticate") == "Bearer")
	}
	require.NotContains(t, NormalizeSIWCErrorBody(502, []byte("<html>internal</html>")).Message, "internal")
	require.JSONEq(t, `{"error":{"type":"invalid_request_error","message":"missing","param":"model","code":"bad_request"}}`, string(NormalizeSIWCErrorBody(400, []byte(`{"error":{"type":"invalid_request_error","message":"missing","param":"model","code":"bad_request"}}`)).Body()))
}
