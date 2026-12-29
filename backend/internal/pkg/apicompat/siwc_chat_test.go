package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/stretchr/testify/require"
)

func TestSIWCChatNormalization(t *testing.T) {
	raw := []byte(`{"model":"gpt-6","stream":true,"stream_options":{"include_usage":true},"seed":3,"metadata":{},
      "messages":[{"role":"system","content":"test"},{"role":"user","name":"u","content":[{"type":"text","text":"hello"},{"type":"image_url","image_url":{"url":"https://example.com/a.png"}}]},
      {"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"fn","arguments":"{}"}}]},
      {"role":"tool","tool_call_id":"c1","content":[{"type":"text","text":"one"},{"type":"text","text":"two"}]}],
      "tools":[{"type":"function","function":{"name":"fn"}}],
      "tool_choice":{"type":"function","function":{"name":"fn"}},
      "response_format":{"type":"json_schema","json_schema":{"name":"answer","schema":{"type":"object"}}},
      "reasoning_effort":"low","max_completion_tokens":4,"verbosity":"low","web_search_options":{"search_context_size":"low"}}`)
	req, err := ChatCompletionsToResponses(raw, false)
	require.NoError(t, err)
	require.True(t, req.Stream)
	require.True(t, req.IncludeUsage)
	require.Equal(t, []string{"seed", "metadata", "messages[].name"}, req.Ignored)
	b, err := json.Marshal(req.Body)
	require.NoError(t, err)
	require.JSONEq(t, `{"model":"gpt-6","stream":true,"store":false,"input":[{"role":"system","content":"test"},{"role":"user","content":[{"type":"input_text","text":"hello"},{"type":"input_image","image_url":"https://example.com/a.png","detail":"auto"}]},{"type":"function_call","call_id":"c1","name":"fn","arguments":"{}"},{"type":"function_call_output","call_id":"c1","output":"onetwo"}],"tools":[{"type":"function","name":"fn","strict":false},{"type":"web_search","search_context_size":"low"}],"tool_choice":{"type":"function","name":"fn"},"max_output_tokens":4,"reasoning":{"effort":"low"},"text":{"verbosity":"low","format":{"name":"answer","type":"json_schema","schema":{"type":"object"}}}}`, string(b))
	_, err = ChatCompletionsToResponses(raw, true)
	require.Error(t, err)
	for _, option := range []string{`"n":2`, `"logprobs":true`, `"functions":[]`, `"audio":{}`, `"stream":1`, `"max_tokens":0`, `"max_tokens":1,"max_completion_tokens":2`, `"stream":true,"stream_options":{"include_usage":"yes"}`, `"tool_choice":{"type":"function","function":{}}`, `"unknown":true`} {
		_, err = ChatCompletionsToResponses([]byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],`+option+`}`), false)
		require.Error(t, err, option)
	}
	for _, message := range []string{`{"role":"assistant","tool_calls":[{"id":"id","type":"function","function":{"name":"x","arguments":"{}"}}]}`, `{"role":"tool","tool_call_id":"x","content":"bad"}`, `{"role":"user","content":[{"type":"image_url","image_url":{"url":"http://invalid"}}]}`, `{"role":"user","content":[{"type":"input_audio"}]}`} {
		_, err = ChatCompletionsToResponses([]byte(`{"model":"m","messages":[`+message+`]}`), false)
		require.Error(t, err, message)
	}
}

func TestSIWCChatStreamingAndCompletion(t *testing.T) {
	stream := NewChatStream("m", true)
	var chunks []object
	for _, raw := range []string{
		`{"type":"response.created","response":{"model":"m","created_at":123}}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning"}}`,
		`{"type":"response.output_text.delta","output_index":1,"content_index":0,"delta":"哈"}`,
		`{"type":"response.output_text.done","output_index":1,"content_index":0,"text":"哈喽"}`,
		`{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","call_id":"c1","name":"fn","arguments":""}}`,
		`{"type":"response.function_call_arguments.delta","output_index":2,"delta":"{"}`,
		`{"type":"response.output_item.done","output_index":2,"item":{"type":"function_call","call_id":"c1","name":"fn","arguments":"{}"}}`,
		`{"type":"response.output_item.done","output_index":1,"item":{"type":"message","content":[{"type":"output_text","text":"哈喽"},{"type":"output_text","text":"world","annotations":[{"type":"url_citation","url":"https://example.org","start_index":1,"end_index":2}]}]}}`,
		`{"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":7,"output_tokens":3,"total_tokens":10,"input_tokens_details":{"cached_tokens":4},"output_tokens_details":{"reasoning_tokens":2}}}}`,
	} {
		event, err := openai.DecodeSIWCObject([]byte(raw))
		require.NoError(t, err)
		out, err := stream.Consume(event)
		require.NoError(t, err)
		chunks = append(chunks, out...)
	}
	enc, err := json.Marshal(chunks)
	require.NoError(t, err)
	require.Contains(t, string(enc), `"content":"喽"`)
	require.NotContains(t, string(enc), `"content":"哈喽"`)
	require.Contains(t, string(enc), `"index":0,"type":"function"`)
	require.Empty(t, chunks[len(chunks)-1]["choices"])
	got := stream.Completion()
	require.Equal(t, "chat.completion", got["object"])
	choices, ok := got["choices"].([]any)
	require.True(t, ok)
	choice, ok := choices[0].(object)
	require.True(t, ok)
	require.Equal(t, "tool_calls", choice["finish_reason"])
	msg, ok := choice["message"].(object)
	require.True(t, ok)
	require.Equal(t, "哈喽world", msg["content"])
	annotations, ok := msg["annotations"].([]any)
	require.True(t, ok)
	annotation, ok := annotations[0].(object)
	require.True(t, ok)
	cite, ok := annotation["url_citation"].(object)
	require.True(t, ok)
	require.Equal(t, 3, cite["start_index"])
	require.Equal(t, 4, cite["end_index"])
	usage, ok := got["usage"].(object)
	require.True(t, ok)
	require.Equal(t, 7, usage["prompt_tokens"])
	require.Equal(t, got["usage"], chunks[len(chunks)-1]["usage"])
}

func TestSIWCChatRejectsInconsistentStreams(t *testing.T) {
	for _, last := range []string{
		`{"type":"response.completed","response":{"status":"completed","output":[]}}`,
		`{"type":"response.output_text.done","output_index":0,"content_index":0,"text":"different"}`,
		`{"type":"response.function_call_arguments.delta","output_index":0,"delta":"{}"}`,
	} {
		s := NewChatStream("m", false)
		first, err := openai.DecodeSIWCObject([]byte(`{"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":"hi"}`))
		require.NoError(t, err)
		_, err = s.Consume(first)
		require.NoError(t, err)
		event, err := openai.DecodeSIWCObject([]byte(last))
		require.NoError(t, err)
		_, err = s.Consume(event)
		require.Error(t, err)
	}
}

func TestSIWCChatSparseTerminalOutput(t *testing.T) {
	stream := NewChatStream("gpt-5.4", false)
	for _, raw := range []string{
		`{"type":"response.output_item.done","output_index":7,"item":{"type":"function_call","call_id":"call-b","name":"lookup","arguments":"{}"}}`,
		`{"type":"response.output_item.done","output_index":4,"item":{"type":"message","content":[{"type":"output_text","text":"hello"}]}}`,
		`{"type":"response.completed","response":{"status":"completed","output":[]}}`,
	} {
		event, err := openai.DecodeSIWCObject([]byte(raw))
		require.NoError(t, err)
		_, err = stream.Consume(event)
		require.NoError(t, err)
	}
	got, err := json.Marshal(stream.Completion())
	require.NoError(t, err)
	require.Contains(t, string(got), `"content":"hello"`)
	require.Contains(t, string(got), `"id":"call-b"`)
}
