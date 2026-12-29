// Package apicompat translates OpenAI Chat Completions to SIWC Responses.
package apicompat

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

type object = map[string]any

func unsupported(path string) error {
	return openai.InvalidSIWCParam(path, fmt.Sprintf("Unsupported parameter for ChatGPT sign-in: '%s'.", path))
}

func onlyKeys(m object, path string, allowed ...string) error {
	if m == nil {
		return openai.InvalidSIWCParam(path, "Expected an object.")
	}
	for k, v := range m {
		if v != nil && !slices.Contains(allowed, k) {
			if path != "" {
				k = path + "." + k
			}
			return unsupported(k)
		}
	}
	return nil
}

func requiredString(m object, key string) string {
	v, _ := m[key].(string)
	return v
}

// ChatCompletionsToResponses accepts only options that can be represented on
// the SIWC transport. Lenient mode reports neutral omissions to the SDK.
func ChatCompletionsToResponses(raw []byte, strict bool) (*openai.SIWCRequest, error) {
	body, err := openai.DecodeSIWCObject(raw)
	if err != nil {
		return nil, err
	}
	for _, key := range []string{"functions", "function_call"} {
		if body[key] != nil {
			return nil, openai.InvalidSIWCParam(key, "For function calls, use tools and tool_choice.")
		}
	}
	model := requiredString(body, "model")
	if model == "" {
		return nil, openai.InvalidSIWCParam("model", "A model is required.")
	}
	stream, ok := body["stream"].(bool)
	if body["stream"] != nil && !ok {
		return nil, unsupported("stream")
	}
	req := &openai.SIWCRequest{Body: object{"model": model, "store": false, "stream": true}, Stream: stream}
	for _, key := range []string{"user", "safety_identifier", "seed", "stop", "presence_penalty", "frequency_penalty", "logit_bias", "store", "temperature", "top_p", "metadata", "stream_options"} {
		val := body[key]
		if val == nil || key == "stream_options" && stream {
			continue
		}
		neutral := key == "store" && val == false
		if key == "presence_penalty" || key == "frequency_penalty" {
			if n, ok := val.(json.Number); ok {
				f, err := n.Float64()
				neutral = err == nil && f == 0
			}
		}
		if !neutral {
			if strict {
				return nil, unsupported(key)
			}
			req.Ignored = append(req.Ignored, key)
		}
		delete(body, key)
	}
	if err := onlyKeys(body, "", "model", "messages", "stream", "stream_options", "tools", "tool_choice", "response_format", "max_tokens", "max_completion_tokens", "reasoning_effort", "verbosity", "n", "logprobs", "top_logprobs", "web_search_options", "parallel_tool_calls", "service_tier", "prompt_cache_key"); err != nil {
		return nil, err
	}
	for key, accepted := range map[string]any{"n": json.Number("1"), "logprobs": false, "top_logprobs": json.Number("0")} {
		if v := body[key]; v != nil && v != accepted {
			return nil, unsupported(key)
		}
	}
	if body["stream_options"] != nil {
		opts, _ := body["stream_options"].(object)
		if err := onlyKeys(opts, "stream_options", "include_usage"); err != nil {
			return nil, err
		}
		if v := opts["include_usage"]; v != nil {
			req.IncludeUsage, ok = v.(bool)
			if !ok {
				return nil, unsupported("stream_options.include_usage")
			}
		}
	}
	messages, _ := body["messages"].([]any)
	if len(messages) == 0 {
		return nil, openai.InvalidSIWCParam("messages", "At least one message is required.")
	}
	input, err := convertMessages(messages, req, strict)
	if err != nil {
		return nil, err
	}
	req.Body["input"] = input
	if err := convertTools(body, req.Body); err != nil {
		return nil, err
	}
	if err := convertFormat(body, req.Body); err != nil {
		return nil, err
	}
	for _, key := range []string{"max_tokens", "max_completion_tokens"} {
		if v := body[key]; v != nil {
			if req.Body["max_output_tokens"] != nil {
				return nil, openai.InvalidSIWCParam(key, "Supply only one token-limit parameter.")
			}
			n, ok := v.(json.Number)
			i, err := n.Int64()
			if !ok || err != nil || i <= 0 {
				return nil, openai.InvalidSIWCParam(key, "Token limit must be a positive integer.")
			}
			req.Body["max_output_tokens"] = n
		}
	}
	if v := body["reasoning_effort"]; v != nil {
		req.Body["reasoning"] = object{"effort": v}
	}
	for _, key := range []string{"parallel_tool_calls", "service_tier", "prompt_cache_key"} {
		if val := body[key]; val != nil {
			req.Body[key] = val
		}
	}
	return req, nil
}

func convertMessages(messages []any, req *openai.SIWCRequest, strict bool) ([]any, error) {
	pending, seen := map[string]bool{}, map[string]bool{}
	input := make([]any, 0, len(messages))
	for i, raw := range messages {
		path := fmt.Sprintf("messages[%d]", i)
		m, _ := raw.(object)
		if m["name"] != nil && !strict {
			delete(m, "name")
			if !slices.Contains(req.Ignored, "messages[].name") {
				req.Ignored = append(req.Ignored, "messages[].name")
			}
		}
		if err := onlyKeys(m, path, "role", "content", "tool_calls", "tool_call_id", "refusal"); err != nil {
			return nil, err
		}
		role := requiredString(m, "role")
		if !slices.Contains([]string{"system", "developer", "user", "assistant", "tool"}, role) {
			return nil, unsupported(path + ".role")
		}
		if role != "assistant" && (m["tool_calls"] != nil || m["refusal"] != nil) {
			return nil, unsupported(path)
		}
		if role != "tool" && m["tool_call_id"] != nil {
			return nil, unsupported(path + ".tool_call_id")
		}
		calls, ok := m["tool_calls"].([]any)
		if !ok && m["tool_calls"] != nil {
			return nil, unsupported(path + ".tool_calls")
		}
		content := m["content"]
		if content == nil && len(calls) == 0 && m["refusal"] == nil {
			return nil, openai.InvalidSIWCParam(path+".content", "Message content is required.")
		}
		if content != nil || m["refusal"] != nil {
			v, err := convertContent(content, role, path+".content", m["refusal"])
			if err != nil {
				return nil, err
			}
			if role == "tool" {
				id := requiredString(m, "tool_call_id")
				if !pending[id] {
					return nil, openai.InvalidSIWCParam(path+".tool_call_id", "Tool result must match an outstanding call.")
				}
				delete(pending, id)
				input = append(input, object{"type": "function_call_output", "call_id": id, "output": v})
				continue
			}
			item := object{"role": role, "content": v}
			if _, isList := v.([]any); role == "assistant" && isList {
				item["type"], item["status"] = "message", "completed"
			}
			input = append(input, item)
		}
		for j, rawCall := range calls {
			cp := fmt.Sprintf("%s.tool_calls[%d]", path, j)
			call, _ := rawCall.(object)
			if err := onlyKeys(call, cp, "type", "id", "function"); err != nil {
				return nil, err
			}
			if call["type"] != "function" {
				return nil, unsupported(cp + ".type")
			}
			id := requiredString(call, "id")
			if id == "" || seen[id] {
				return nil, openai.InvalidSIWCParam(cp+".id", "A unique tool-call ID is required.")
			}
			fn, _ := call["function"].(object)
			if err := onlyKeys(fn, cp+".function", "name", "arguments"); err != nil {
				return nil, err
			}
			if _, ok := fn["arguments"].(string); !ok || requiredString(fn, "name") == "" {
				return nil, unsupported(cp + ".function")
			}
			pending[id], seen[id] = true, true
			input = append(input, object{"type": "function_call", "call_id": id, "name": fn["name"], "arguments": fn["arguments"]})
		}
	}
	if len(pending) > 0 {
		return nil, openai.InvalidSIWCParam("messages", "Provide a tool result for every assistant tool call.")
	}
	return input, nil
}

var inlineImage = regexp.MustCompile("^data:image/(png|jpeg|webp|gif);base64,")

func convertContent(content any, role, path string, refusal any) (any, error) {
	if s, ok := content.(string); ok {
		if refusal == nil {
			return s, nil
		}
		content = []any{object{"type": "text", "text": s}}
	}
	parts, ok := content.([]any)
	if !ok && content != nil {
		return nil, unsupported(path)
	}
	out := make([]any, 0, len(parts))
	var toolOutput strings.Builder
	for i, raw := range parts {
		pp := fmt.Sprintf("%s[%d]", path, i)
		part, _ := raw.(object)
		switch part["type"] {
		case "text":
			if err := onlyKeys(part, pp, "type", "text"); err != nil {
				return nil, err
			}
			text, ok := part["text"].(string)
			if !ok {
				return nil, unsupported(pp + ".text")
			}
			switch role {
			case "tool":
				_, _ = toolOutput.WriteString(text)
			case "assistant":
				out = append(out, object{"type": "output_text", "text": text, "annotations": []any{}})
			default:
				out = append(out, object{"type": "input_text", "text": text})
			}
		case "refusal":
			if err := onlyKeys(part, pp, "type", "refusal"); err != nil {
				return nil, err
			}
			if _, ok := part["refusal"].(string); !ok || role != "assistant" {
				return nil, unsupported(pp)
			}
			out = append(out, part)
		case "image_url":
			if role != "user" {
				return nil, unsupported(pp)
			}
			if err := onlyKeys(part, pp, "type", "image_url"); err != nil {
				return nil, err
			}
			image, _ := part["image_url"].(object)
			if err := onlyKeys(image, pp+".image_url", "url", "detail"); err != nil {
				return nil, err
			}
			url := requiredString(image, "url")
			if !strings.HasPrefix(url, "https://") && !inlineImage.MatchString(url) {
				return nil, unsupported(pp + ".image_url.url")
			}
			detail := image["detail"]
			if detail == nil {
				detail = "auto"
			}
			if detail != "auto" && detail != "low" && detail != "high" {
				return nil, unsupported(pp + ".image_url.detail")
			}
			out = append(out, object{"type": "input_image", "image_url": url, "detail": detail})
		default:
			return nil, unsupported(pp + ".type")
		}
	}
	if role == "tool" {
		return toolOutput.String(), nil
	}
	if refusal != nil {
		if _, ok := refusal.(string); !ok {
			return nil, unsupported(path + ".refusal")
		}
		out = append(out, object{"type": "refusal", "refusal": refusal})
	}
	return out, nil
}

func convertTools(body, dst object) error {
	tools, ok := body["tools"].([]any)
	if !ok && body["tools"] != nil {
		return unsupported("tools")
	}
	out := make([]any, 0, len(tools))
	for i, v := range tools {
		path := fmt.Sprintf("tools[%d]", i)
		tool, _ := v.(object)
		if err := onlyKeys(tool, path, "type", "function"); err != nil {
			return err
		}
		if tool["type"] != "function" {
			return unsupported(path + ".type")
		}
		fn, _ := tool["function"].(object)
		if err := onlyKeys(fn, path+".function", "name", "description", "parameters", "strict"); err != nil {
			return err
		}
		if requiredString(fn, "name") == "" {
			return unsupported(path + ".function.name")
		}
		if fn["strict"] == nil {
			fn["strict"] = false
		}
		if _, ok := fn["strict"].(bool); !ok {
			return unsupported(path + ".function.strict")
		}
		fn["type"] = "function"
		out = append(out, fn)
	}
	if body["web_search_options"] != nil {
		search, _ := body["web_search_options"].(object)
		if err := onlyKeys(search, "web_search_options", "search_context_size", "user_location"); err != nil {
			return err
		}
		search["type"] = "web_search"
		if search["user_location"] != nil {
			loc, _ := search["user_location"].(object)
			if err := onlyKeys(loc, "web_search_options.user_location", "type", "approximate"); err != nil {
				return err
			}
			approx, ok := loc["approximate"].(object)
			if !ok && loc["approximate"] != nil {
				return unsupported("web_search_options.user_location.approximate")
			}
			if approx == nil {
				approx = object{}
			}
			approx["type"] = "approximate"
			search["user_location"] = approx
		}
		out = append(out, search)
	}
	if tools != nil || len(out) > 0 {
		dst["tools"] = out
	}
	if choice := body["tool_choice"]; choice != nil {
		switch choice {
		case "auto", "none", "required":
			dst["tool_choice"] = choice
		default:
			tool, _ := choice.(object)
			if err := onlyKeys(tool, "tool_choice", "type", "function"); err != nil {
				return err
			}
			fn, _ := tool["function"].(object)
			if err := onlyKeys(fn, "tool_choice.function", "name"); err != nil {
				return err
			}
			if tool["type"] != "function" || requiredString(fn, "name") == "" {
				return unsupported("tool_choice")
			}
			dst["tool_choice"] = object{"type": "function", "name": fn["name"]}
		}
	}
	return nil
}

func convertFormat(body, dst object) error {
	text := object{}
	if body["verbosity"] != nil {
		text["verbosity"] = body["verbosity"]
	}
	if body["response_format"] != nil {
		format, _ := body["response_format"].(object)
		if err := onlyKeys(format, "response_format", "type", "json_schema"); err != nil {
			return err
		}
		switch format["type"] {
		case "json_object", "text":
			if format["json_schema"] != nil {
				return unsupported("response_format.json_schema")
			}
			text["format"] = object{"type": format["type"]}
		case "json_schema":
			schema, _ := format["json_schema"].(object)
			if err := onlyKeys(schema, "response_format.json_schema", "name", "description", "schema", "strict"); err != nil {
				return err
			}
			if _, ok := schema["schema"].(object); !ok || requiredString(schema, "name") == "" {
				return unsupported("response_format.json_schema")
			}
			schema["type"] = "json_schema"
			text["format"] = schema
		default:
			return unsupported("response_format")
		}
	}
	if len(text) > 0 {
		dst["text"] = text
	}
	return nil
}
