package apicompat

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/google/uuid"
)

// A tool's chat index counts only calls, not reasoning or message items.
type chatTool struct {
	index     int
	id, name  string
	arguments strings.Builder
}
type partKey struct {
	item, index int
	field       string
}

// ChatStream consumes patched Responses events. Both streaming SDK clients
// and ordinary completions use the same validation and reconstruction.
type ChatStream struct {
	patcher               openai.SIWCSSEOutputPatcher
	model, id             string
	created               any
	includeUsage, started bool
	parts                 map[partKey]*strings.Builder
	tools                 map[int]*chatTool
	completion            object
}

func NewChatStream(model string, includeUsage bool) *ChatStream {
	return &ChatStream{model: model, id: "chatcmpl-" + strings.ReplaceAll(uuid.NewString(), "-", ""),
		created: time.Now().Unix(), includeUsage: includeUsage, parts: map[partKey]*strings.Builder{}, tools: map[int]*chatTool{}}
}

func (s *ChatStream) Completion() object { return s.completion }

func (s *ChatStream) envelope(kind string, choices []any) object {
	return object{"id": s.id, "object": kind, "model": s.model, "created": s.created, "choices": choices}
}

func (s *ChatStream) chunk(delta object, reason any) object {
	c := s.envelope("chat.completion.chunk", []any{object{"delta": delta, "index": 0, "finish_reason": reason, "logprobs": nil}})
	if s.includeUsage {
		c["usage"] = nil
	}
	return c
}

func eventIndex(event object, key string) (int, error) {
	v, ok := event[key].(json.Number)
	n, err := v.Int64()
	if !ok || err != nil || n < 0 {
		return 0, openai.SIWCProtocolError()
	}
	return int(n), nil
}

// The same text can be repeated by *.done and by the terminal event. Append
// only missing suffixes. A changed prefix cannot be corrected after a flush.
func appendFragment(old *strings.Builder, raw any, full bool) (string, error) {
	value, ok := raw.(string)
	if !ok {
		return "", openai.SIWCProtocolError()
	}
	if full {
		value, ok = strings.CutPrefix(value, old.String())
		if !ok {
			return "", openai.SIWCProtocolError()
		}
	}
	_, _ = old.WriteString(value)
	return value, nil
}

func (s *ChatStream) addPart(out []object, key partKey, value any, full bool) ([]object, error) {
	state := s.parts[key]
	if state == nil {
		state = &strings.Builder{}
		s.parts[key] = state
	}
	delta, err := appendFragment(state, value, full)
	if err != nil {
		return nil, err
	}
	if delta != "" {
		out = append(out, s.chunk(object{key.field: delta}, nil))
	}
	return out, nil
}

func (s *ChatStream) addArguments(out []object, index int, value any, full bool) ([]object, error) {
	tool := s.tools[index]
	if tool == nil {
		return nil, openai.SIWCProtocolError()
	}
	delta, err := appendFragment(&tool.arguments, value, full)
	if err != nil {
		return nil, err
	}
	if delta != "" {
		entry := object{"index": tool.index, "function": object{"arguments": delta}}
		out = append(out, s.chunk(object{"tool_calls": []any{entry}}, nil))
	}
	return out, nil
}

func (s *ChatStream) addItem(chunks []object, i int, item object) ([]object, error) {
	if item == nil {
		return nil, openai.SIWCProtocolError()
	}
	switch item["type"] {
	case "function_call":
		name, id := requiredString(item, "name"), requiredString(item, "call_id")
		if id == "" || name == "" {
			return nil, openai.SIWCProtocolError()
		}
		if tool := s.tools[i]; tool == nil {
			entry := object{"index": len(s.tools), "id": id, "type": "function", "function": object{"name": name, "arguments": ""}}
			chunks = append(chunks, s.chunk(object{"tool_calls": []any{entry}}, nil))
			s.tools[i] = &chatTool{index: len(s.tools), id: id, name: name}
		} else if tool.id != id || tool.name != name {
			return nil, openai.SIWCProtocolError()
		}
		if item["arguments"] != nil {
			return s.addArguments(chunks, i, item["arguments"], true)
		}
	case "message":
		content, ok := item["content"].([]any)
		if !ok && item["content"] != nil {
			return nil, openai.SIWCProtocolError()
		}
		for n, v := range content {
			part, ok := v.(object)
			if !ok {
				return nil, openai.SIWCProtocolError()
			}
			var err error
			switch part["type"] {
			case "output_text":
				chunks, err = s.addPart(chunks, partKey{i, n, "content"}, part["text"], true)
			case "refusal":
				chunks, err = s.addPart(chunks, partKey{i, n, "refusal"}, part["refusal"], true)
			}
			if err != nil {
				return nil, err
			}
		}
	}
	return chunks, nil
}

func chatUsage(resp object) (object, error) {
	if resp["usage"] == nil {
		return nil, nil
	}
	usage, _ := resp["usage"].(object)
	input, err := eventIndex(usage, "input_tokens")
	if err != nil {
		return nil, err
	}
	output, err := eventIndex(usage, "output_tokens")
	if err != nil {
		return nil, err
	}
	total, err := eventIndex(usage, "total_tokens")
	if err != nil {
		return nil, err
	}
	out := object{"prompt_tokens": input, "completion_tokens": output, "total_tokens": total}
	if details, ok := usage["input_tokens_details"].(object); ok && details["cached_tokens"] != nil {
		out["prompt_tokens_details"] = object{"cached_tokens": details["cached_tokens"]}
	}
	if details, ok := usage["output_tokens_details"].(object); ok && details["reasoning_tokens"] != nil {
		out["completion_tokens_details"] = object{"reasoning_tokens": details["reasoning_tokens"]}
	}
	return out, nil
}

func appendCitations(notes []any, part object, offset int) []any {
	annotations, _ := part["annotations"].([]any)
	for _, v := range annotations {
		note, _ := v.(object)
		if note["type"] != "url_citation" || requiredString(note, "url") == "" {
			continue
		}
		cite := object{"url": note["url"], "title": requiredString(note, "title")}
		for _, field := range []string{"start_index", "end_index"} {
			if n, err := eventIndex(note, field); err == nil {
				cite[field] = n + offset
			}
		}
		notes = append(notes, object{"type": "url_citation", "url_citation": cite})
	}
	return notes
}

func (s *ChatStream) finish(chunks []object, resp object, kind string, indices []int) ([]object, error) {
	output, ok := resp["output"].([]any)
	if !ok || resp["status"] != strings.TrimPrefix(kind, "response.") {
		return nil, openai.SIWCProtocolError()
	}
	usage, err := chatUsage(resp)
	if err != nil {
		return nil, err
	}
	var text, refusal strings.Builder
	var calls, notes []any
	offset, partCount := 0, 0
	for position, v := range output {
		i := position
		if len(indices) > 0 {
			i = indices[position]
		}
		item, _ := v.(object)
		chunks, err = s.addItem(chunks, i, item)
		if err != nil {
			return nil, err
		}
		switch item["type"] {
		case "message":
			content, _ := item["content"].([]any)
			for _, p := range content {
				part, _ := p.(object)
				switch part["type"] {
				case "output_text":
					t := requiredString(part, "text")
					notes = appendCitations(notes, part, offset)
					_, _ = text.WriteString(t)
					offset += utf8.RuneCountInString(t)
					partCount++
				case "refusal":
					_, _ = refusal.WriteString(requiredString(part, "refusal"))
					partCount++
				}
			}
		case "function_call":
			tool := s.tools[i]
			calls = append(calls, object{"id": tool.id, "type": "function", "function": object{"name": tool.name, "arguments": tool.arguments.String()}})
		}
	}
	if len(s.tools) != len(calls) || len(s.parts) != partCount {
		return nil, openai.SIWCProtocolError()
	}
	finish := "stop"
	if len(calls) > 0 {
		finish = "tool_calls"
	}
	if kind == "response.incomplete" {
		details, _ := resp["incomplete_details"].(object)
		switch details["reason"] {
		case "max_output_tokens":
			finish = "length"
		case "content_filter":
			finish = "content_filter"
		default:
			return nil, openai.SIWCFailure(resp)
		}
	}
	msg := object{"role": "assistant", "content": nil, "refusal": nil}
	if text.Len() > 0 {
		msg["content"] = text.String()
	}
	if refusal.Len() > 0 {
		msg["refusal"] = refusal.String()
	}
	if len(calls) > 0 {
		msg["tool_calls"] = calls
	}
	if len(notes) > 0 {
		msg["annotations"] = notes
		chunks = append(chunks, s.chunk(object{"annotations": notes}, nil))
	}
	s.completion = s.envelope("chat.completion", []any{object{"index": 0, "message": msg, "finish_reason": finish, "logprobs": nil}})
	s.completion["usage"] = usage
	chunks = append(chunks, s.chunk(object{}, finish))
	if s.includeUsage {
		c := s.envelope("chat.completion.chunk", []any{})
		c["usage"] = usage
		chunks = append(chunks, c)
	}
	return chunks, nil
}

func (s *ChatStream) Consume(event object) ([]object, error) {
	if s.completion != nil {
		return nil, openai.SIWCProtocolError()
	}
	indices := s.patcher.Patch(event)
	kind := requiredString(event, "type")
	resp, _ := event["response"].(object)
	switch kind {
	case "error", "response.failed":
		return nil, openai.SIWCFailure(event)
	case "response.created":
		if s.started || resp == nil {
			return nil, openai.SIWCProtocolError()
		}
		if model := requiredString(resp, "model"); model != "" {
			s.model = model
		}
		if resp["created_at"] != nil {
			s.created = resp["created_at"]
		}
	case "response.output_item.added", "response.output_item.done", "response.output_text.delta", "response.output_text.done",
		"response.refusal.delta", "response.refusal.done", "response.function_call_arguments.delta", "response.function_call_arguments.done",
		"response.completed", "response.incomplete":
	default:
		return nil, nil
	}
	var out []object
	if !s.started {
		s.started = true
		out = append(out, s.chunk(object{"role": "assistant", "content": ""}, nil))
	}
	if kind == "response.completed" || kind == "response.incomplete" {
		return s.finish(out, resp, kind, indices)
	}
	if kind == "response.created" {
		return out, nil
	}
	idx, err := eventIndex(event, "output_index")
	if err != nil {
		return nil, err
	}
	full := strings.HasSuffix(kind, ".done")
	val := event["delta"]
	switch kind {
	case "response.output_item.added", "response.output_item.done":
		item, _ := event["item"].(object)
		return s.addItem(out, idx, item)
	case "response.function_call_arguments.delta", "response.function_call_arguments.done":
		if full {
			val = event["arguments"]
		}
		return s.addArguments(out, idx, val, full)
	default:
		pos, err := eventIndex(event, "content_index")
		if err != nil {
			return nil, err
		}
		field := "content"
		if strings.HasPrefix(kind, "response.refusal.") {
			field = "refusal"
			if full {
				val = event["refusal"]
			}
		} else if full {
			val = event["text"]
		}
		return s.addPart(out, partKey{idx, pos, field}, val, full)
	}
}
