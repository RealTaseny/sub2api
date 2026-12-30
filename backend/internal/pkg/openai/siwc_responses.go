/*
SIWC Responses and Chat protocol adapters based on
https://github.com/d-nyamkhuu/siwc-proxy.

MIT License

Copyright (c) 2026 Nyamkhuu Demberelsuren

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/

package openai

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"slices"
)

// SIWCRequest retains the downstream transport choice separately from the
// stateless, streaming-only upstream request.
type SIWCRequest struct {
	Body         map[string]any
	Stream       bool
	IncludeUsage bool
	Ignored      []string
}

func DecodeSIWCObject(raw []byte) (map[string]any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var obj map[string]any
	if err := d.Decode(&obj); err != nil || obj == nil || d.Decode(new(any)) != io.EOF {
		return nil, InvalidSIWCParam("", "Request body must be a JSON object.")
	}
	return obj, nil
}

// NormalizeSIWCResponses preserves unknown fields and typed content parts.
// Storage-dependent options cannot be translated even in lenient mode.
func NormalizeSIWCResponses(raw []byte, strict bool) (*SIWCRequest, error) {
	body, err := DecodeSIWCObject(raw)
	if err != nil {
		return nil, err
	}
	model, _ := body["model"].(string)
	if model == "" {
		return nil, InvalidSIWCParam("model", "A model is required.")
	}
	req := &SIWCRequest{Body: body}
	if stream := body["stream"]; stream != nil {
		var ok bool
		req.Stream, ok = stream.(bool)
		if !ok {
			return nil, InvalidSIWCParam("stream", "Invalid parameter type.")
		}
	}
	for _, key := range []string{"store", "temperature", "top_p", "metadata", "user", "safety_identifier", "truncation", "prompt_cache_retention", "max_tool_calls"} {
		if v := body[key]; v != nil && (key != "store" || v != false) {
			if strict {
				return nil, InvalidSIWCParam(key, fmt.Sprintf("Unsupported parameter for ChatGPT sign-in: '%s'.", key))
			}
			req.Ignored = append(req.Ignored, key)
		}
		delete(body, key)
	}
	for _, key := range []string{"previous_response_id", "conversation", "background"} {
		if v := body[key]; v != nil && v != false {
			return nil, InvalidSIWCParam(key, fmt.Sprintf("'%s' requires stored responses. Send the full conversation in input.", key))
		}
		delete(body, key)
	}
	switch input := body["input"].(type) {
	case string:
		body["input"] = []any{map[string]any{"role": "user", "content": input}}
	case []any:
		// Codex records effort changes in history when switching models.
		// SIWC accepts effort on the request, not as a configuration item.
		var lastEffort string
		kept := input[:0]
		for _, v := range input {
			item, ok := v.(map[string]any)
			if item["type"] == "configuration_update" && len(item) == 2 {
				reasoning, _ := item["reasoning"].(map[string]any)
				if effort, _ := reasoning["effort"].(string); effort != "" && len(reasoning) == 1 {
					lastEffort = effort
					continue
				}
			}
			if ok && item["type"] == "message" && item["role"] == "system" {
				item["role"] = "developer"
			}
			kept = append(kept, v)
		}
		body["input"] = kept
		if lastEffort != "" {
			if body["reasoning"] == nil {
				body["reasoning"] = map[string]any{}
			}
			if reasoning, ok := body["reasoning"].(map[string]any); ok && reasoning["effort"] == nil {
				reasoning["effort"] = lastEffort
			}
		}
	}
	body["store"], body["stream"] = false, true
	return req, nil
}

// SIWCSessionID binds cache affinity to one API key, never exposing the
// conversation, the caller's cache hint or an internal routing identifier.
func SIWCSessionID(body map[string]any, secret []byte, supplied string) string {
	if supplied == "" {
		var first any
		if input, _ := body["input"].([]any); len(input) > 0 {
			first = input[0]
		}
		key, _ := body["prompt_cache_key"].(string)
		if key == "" {
			data, _ := json.Marshal([]any{body["model"], body["instructions"], first})
			key = string(data)
		}
		mac := hmac.New(sha256.New, secret)
		_, _ = mac.Write([]byte(key))
		supplied = hex.EncodeToString(mac.Sum(nil)[:16])
	}
	body["prompt_cache_key"] = supplied
	return supplied
}

// SIWCSSEOutputPatcher reconstructs terminal output from completed items. It
// stores by index because tools may finish out of order and indices may be sparse.
type SIWCSSEOutputPatcher struct{ items map[int]map[string]any }

// Patch returns the original output indices when it rebuilds a terminal
// output array, so Chat tool and text deltas stay aligned across sparse events.
func (p *SIWCSSEOutputPatcher) Patch(event map[string]any) []int {
	switch event["type"] {
	case "response.output_item.done":
		item, ok := event["item"].(map[string]any)
		if !ok {
			return nil
		}
		var idx int
		switch n := event["output_index"].(type) {
		case json.Number:
			v, err := n.Int64()
			if err != nil || v < 0 {
				return nil
			}
			idx = int(v)
		case int:
			idx = n
		default:
			return nil
		}
		if idx < 0 {
			return nil
		}
		if p.items == nil {
			p.items = make(map[int]map[string]any)
		}
		p.items[idx] = item
	case "response.completed", "response.incomplete":
		resp, ok := event["response"].(map[string]any)
		if !ok || len(p.items) == 0 {
			return nil
		}
		if out, ok := resp["output"].([]any); len(out) > 0 || (!ok && resp["output"] != nil) {
			return nil
		}
		keys := make([]int, 0, len(p.items))
		for i := range p.items {
			keys = append(keys, i)
		}
		slices.Sort(keys)
		out := make([]any, 0, len(keys))
		for _, k := range keys {
			out = append(out, p.items[k])
		}
		resp["output"] = out
		return keys
	}
	return nil
}
