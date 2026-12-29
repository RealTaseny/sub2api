//go:build e2e

package integration

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Use a downstream key belonging to the explicitly selected deployment.
func TestSIWCModels(t *testing.T) {
	key := e2eSetting(t, "SUB2API_E2E_API_KEY")
	model := e2eSetting(t, "SUB2API_E2E_MODEL")
	list := e2eJSON(t, http.MethodGet, "/v1/models", key, nil)
	require.Equal(t, "list", gjson.GetBytes(list, "object").String())
	var found bool
	for _, m := range gjson.GetBytes(list, "data").Array() {
		if m.Get("id").String() == model {
			found = true
		}
	}
	require.True(t, found, "configured model is absent from this key's catalog")
	got := e2eJSON(t, http.MethodGet, "/v1/models/"+url.PathEscape(model), key, nil)
	require.Equal(t, model, gjson.GetBytes(got, "id").String())
}

func TestSIWCInference(t *testing.T) {
	key := e2eSetting(t, "SUB2API_E2E_API_KEY")
	model := e2eSetting(t, "SUB2API_E2E_MODEL")
	for _, endpoint := range []string{"/v1/responses", "/v1/chat/completions"} {
		t.Run(endpoint, func(t *testing.T) {
			const prompt = "Reply with OK."
			chat := endpoint == "/v1/chat/completions"
			body := map[string]any{"model": model}
			if chat {
				body["messages"] = []any{map[string]any{"role": "user", "content": prompt}}
			} else {
				body["input"] = prompt
			}
			got := e2eJSON(t, http.MethodPost, endpoint, key, body)
			require.Positive(t, gjson.GetBytes(got, "usage.total_tokens").Int())
			if chat {
				require.NotEmpty(t, gjson.GetBytes(got, "choices.0.message.content").String())
			} else {
				require.Equal(t, "completed", gjson.GetBytes(got, "status").String())
				require.NotEmpty(t, gjson.GetBytes(got, "output").Array())
			}
			body["stream"] = true
			if chat {
				body["stream_options"] = map[string]any{"include_usage": true}
			}
			resp := e2eRequest(t, http.MethodPost, endpoint, key, body)
			defer func() { _ = resp.Body.Close() }()
			require.Contains(t, resp.Header.Get("Content-Type"), "text/event-stream")
			completed, billed := false, false
			scanner := bufio.NewScanner(resp.Body)
			scanner.Buffer(nil, 8<<20)
			for scanner.Scan() {
				data, ok := strings.CutPrefix(scanner.Text(), "data:")
				if !ok {
					continue
				}
				data = strings.TrimSpace(data)
				if chat && data == "[DONE]" {
					completed = true
					break
				}
				require.True(t, json.Valid([]byte(data)))
				require.False(t, gjson.Get(data, "error").Exists())
				if chat {
					billed = billed || gjson.Get(data, "usage.total_tokens").Int() > 0
				} else if gjson.Get(data, "type").String() == "response.completed" {
					completed = true
					billed = gjson.Get(data, "response.usage.total_tokens").Int() > 0
					require.NotEmpty(t, gjson.Get(data, "response.output").Array())
				}
			}
			require.NoError(t, scanner.Err())
			require.True(t, completed)
			require.True(t, billed)
		})
	}
}
