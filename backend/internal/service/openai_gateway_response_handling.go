package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
)

// Events are read on one goroutine. Only consumeSIWCStream touches the Gin
// writer, so commitment and failure handling cannot race with a keepalive.
type siwcFrame struct {
	event   string
	data    []byte
	comment bool
	err     error
}

func splitSIWCLine(buf []byte, eof bool) (int, []byte, error) {
	if i := bytes.IndexAny(buf, "\r\n"); i >= 0 {
		n := i + 1
		if buf[i] == '\r' {
			if n == len(buf) && !eof {
				return 0, nil, nil
			}
			if n < len(buf) && buf[n] == '\n' {
				n++
			}
		}
		return n, buf[:i], nil
	}
	if eof && len(buf) > 0 {
		return len(buf), buf, nil
	}
	return 0, nil, nil
}

func readSIWCFrames(ctx context.Context, r io.Reader, cfg *config.Config, frames chan<- siwcFrame) {
	defer close(frames)
	maxLine := defaultMaxLineSize
	if cfg != nil && cfg.Gateway.MaxLineSize > 0 {
		maxLine = cfg.Gateway.MaxLineSize
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, min(32<<10, maxLine)), maxLine)
	scanner.Split(newBoundedSSESplit(cfg, maxLine, splitSIWCLine))
	var f siwcFrame
	send := func() bool {
		if len(f.data) == 0 && !f.comment && f.err == nil {
			f = siwcFrame{}
			return true
		}
		select {
		case frames <- f:
			f = siwcFrame{}
			return true
		case <-ctx.Done():
			return false
		}
	}
	first := true
	for scanner.Scan() {
		line := scanner.Bytes()
		if first {
			line = bytes.TrimPrefix(line, []byte("\xef\xbb\xbf"))
			first = false
		}
		if len(line) == 0 {
			if !send() {
				return
			}
			continue
		}
		name, value, _ := bytes.Cut(line, []byte(":"))
		value = bytes.TrimPrefix(value, []byte(" "))
		switch string(name) {
		case "":
			f.comment = true
		case "event":
			f.event = string(value)
		case "data":
			if len(f.data) > 0 {
				f.data = append(f.data, '\n')
			}
			f.data = append(f.data, value...)
		}
	}
	if err := scanner.Err(); err != nil {
		f = siwcFrame{err: err}
	}
	send()
}

func usageCount(values map[string]any, name string) int {
	n, _ := values[name].(json.Number)
	v, err := n.Int64()
	if err != nil || v <= 0 {
		return 0
	}
	return int(v)
}

func siwcUsage(values map[string]any) OpenAIUsage {
	details, _ := values["input_tokens_details"].(map[string]any)
	input := usageCount(values, "input_tokens")
	cached := min(input, max(usageCount(details, "cached_tokens"), usageCount(values, "cache_read_input_tokens")))
	return OpenAIUsage{
		InputTokens: input, OutputTokens: usageCount(values, "output_tokens"),
		ImageInputTokens:     min(input, usageCount(details, "image_tokens")),
		ImageCacheReadTokens: min(cached, usageCount(details, "cached_image_tokens")),
		CacheReadInputTokens: cached, CacheCreationInputTokens: min(input-cached, usageCount(values, "cache_creation_input_tokens")),
	}
}

func (r *OpenAIForwardResult) HasSIWCUsage() bool {
	return r != nil && (r.Usage.InputTokens > 0 || r.Usage.OutputTokens > 0)
}

// Timing is independent of HTTP commitment. Visible mode waits until
// nonempty text, reasoning, a refusal or tool data can reach a client.
func siwcStartsTTFT(event map[string]any, kind string, visibleOnly bool) bool {
	switch kind {
	case "response.created", "response.queued", "response.in_progress", "response.metadata", "response.failed", "error", "keepalive":
		return false
	}
	if !visibleOnly {
		return true
	}
	hasText := func(fields map[string]any) bool {
		for _, key := range []string{"text", "delta", "refusal", "arguments", "input", "result", "transcript"} {
			if v, ok := fields[key].(string); ok && v != "" {
				return true
			}
		}
		return false
	}
	visibleItem := func(v any) bool {
		item, _ := v.(map[string]any)
		if hasText(item) {
			return true
		}
		for _, key := range []string{"content", "summary"} {
			parts, _ := item[key].([]any)
			for _, p := range parts {
				part, _ := p.(map[string]any)
				if hasText(part) {
					return true
				}
			}
		}
		return false
	}
	if hasText(event) || visibleItem(event["item"]) || visibleItem(event["part"]) {
		return true
	}
	response, _ := event["response"].(map[string]any)
	output, _ := response["output"].([]any)
	return slices.ContainsFunc(output, visibleItem)
}

// Reported usage is cumulative, never a delta. On a failed terminal event the
// final usage replaces any earlier estimate. EOF retains only observed usage.
func (r *OpenAIForwardResult) observeSIWCEvent(event map[string]any, kind string, started time.Time, visibleOnly bool) {
	resp, _ := event["response"].(map[string]any)
	if id, ok := resp["id"].(string); ok && id != "" {
		r.ResponseID = id
		if r.RequestID == "" {
			r.RequestID = id
		}
	}
	if model, ok := resp["model"].(string); ok && model != "" {
		r.UpstreamResponseModelConflict = r.UpstreamResponseModelConflict || r.UpstreamResponseModel != "" && r.UpstreamResponseModel != model
		r.UpstreamResponseModel = model
	}
	if tier, ok := resp["service_tier"].(string); ok && tier != "" {
		r.UpstreamResponseServiceTier = tier
	}
	usage, _ := resp["usage"].(map[string]any)
	if usage == nil {
		usage, _ = event["usage"].(map[string]any)
	}
	if usage != nil || kind == "response.failed" || kind == "error" {
		r.Usage = siwcUsage(usage)
	}
	if r.FirstTokenMs == nil && siwcStartsTTFT(event, kind, visibleOnly) {
		ms := int(time.Since(started).Milliseconds())
		r.FirstTokenMs = &ms
	}
}

func writeSIWCFrame(w gin.ResponseWriter, headers http.Header, event string, data []byte) error {
	if !w.Written() {
		maps.Copy(w.Header(), headers)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
	}
	frame := make([]byte, 0, len(event)+len(data)+24)
	if len(data) == 0 {
		frame = append(frame, ": keep-alive\n\n"...)
	} else {
		if event != "" {
			frame = append(frame, "event: "...)
			frame = append(frame, event...)
			frame = append(frame, '\n')
		}
		frame = append(frame, "data: "...)
		frame = append(frame, data...)
		frame = append(frame, '\n', '\n')
	}
	if _, err := w.Write(frame); err != nil {
		return err
	}
	w.Flush()
	return nil
}

func (s *OpenAIGatewayService) consumeSIWCStream(c *gin.Context, body io.Reader, in *SIWCInference, result *OpenAIForwardResult, started time.Time) *openai.SIWCError {
	client := c.Request.Context()
	ctx, cancel := context.WithCancel(context.WithoutCancel(client))
	defer cancel()
	frames := make(chan siwcFrame)
	go readSIWCFrames(ctx, body, s.cfg, frames)
	var chat *apicompat.ChatStream
	if in.Chat {
		chat = apicompat.NewChatStream(in.Model, in.IncludeUsage)
	}
	var patcher openai.SIWCSSEOutputPatcher
	visibleOnly := s.settingService != nil && s.settingService.GetOpenAITTFTMode(client) == OpenAITTFTModeVisible
	var idle, keepalive time.Duration
	if s.cfg != nil {
		idle = time.Duration(s.cfg.Gateway.StreamDataIntervalTimeout) * time.Second
		keepalive = time.Duration(s.cfg.Gateway.StreamKeepaliveInterval) * time.Second
	}
	var timeout, heartbeat <-chan time.Time
	var timer, ping *time.Timer
	if idle > 0 {
		timer = time.NewTimer(idle)
		timeout = timer.C
		defer timer.Stop()
	}
	if in.Stream && keepalive > 0 {
		// No heartbeat until an upstream SSE frame actually arrives.
		ping = time.NewTimer(keepalive)
		ping.Stop()
		defer ping.Stop()
	}
	// A disconnect stops downstream writes. Keep a bounded read open only
	// for already-started streams so the final usage can still settle.
	clientDone := client.Done()
	var drain *time.Timer
	var drainExpired <-chan time.Time
	defer func() {
		if drain != nil {
			drain.Stop()
		}
	}()
	disconnected := func() {
		if result.ClientDisconnect {
			return
		}
		result.ClientDisconnect = true
		clientDone = nil
		heartbeat = nil
		budget := idle
		if budget <= 0 {
			budget = httputil.DefaultUpstreamDrainTimeout
		}
		drain = time.NewTimer(budget)
		drainExpired = drain.C
	}
	write := func(name string, data []byte) {
		if result.ClientDisconnect {
			return
		}
		if client.Err() != nil || writeSIWCFrame(c.Writer, result.ResponseHeaders, name, data) != nil {
			disconnected()
		}
	}
	for {
		select {
		case <-clientDone:
			disconnected()
		case <-drainExpired:
			return siwcTransportFailure(context.DeadlineExceeded)
		case <-timeout:
			return siwcTransportFailure(context.DeadlineExceeded)
		case <-heartbeat:
			write("", nil)
			ping.Reset(keepalive)
		case f, ok := <-frames:
			if !ok || f.err != nil {
				return openai.SIWCProtocolError()
			}
			if timer != nil {
				timer.Reset(idle)
			}
			if ping != nil && !result.ClientDisconnect {
				ping.Reset(keepalive)
				heartbeat = ping.C
			}
			if len(f.data) == 0 {
				if in.Stream && f.comment {
					write("", nil)
				}
				continue
			}
			event, err := openai.DecodeSIWCObject(f.data)
			if err != nil {
				return openai.SIWCProtocolError()
			}
			kind, _ := event["type"].(string)
			if kind == "" {
				return openai.SIWCProtocolError()
			}
			if kind == "codex.rate_limits" {
				result.quota.observeEvent(f.data)
				continue // Account-level quota details stay private to the operator.
			}
			result.observeSIWCEvent(event, kind, started, visibleOnly)
			if kind == "response.failed" || kind == "error" {
				return openai.SIWCFailure(event)
			}
			if in.ImageEvent != "" && result.UpstreamEndpoint != codexEndpoint {
				if !strings.HasPrefix(kind, "image_generation.") && !strings.HasPrefix(kind, "image_edit.") {
					continue
				}
				_, suffix, _ := strings.Cut(kind, ".")
				if suffix == "failed" || event["error"] != nil {
					return openai.SIWCFailure(event)
				}
				if suffix != "partial_image" && suffix != "completed" {
					continue
				}
				name := in.ImageEvent + "." + suffix
				event["type"] = name
				if suffix == "completed" {
					if b64, _ := event["b64_json"].(string); b64 == "" {
						return openai.SIWCProtocolError()
					}
					result.Usage = nativeUsage(event)
					result.ImageCount = 1
				}
				data, _ := json.Marshal(event)
				write(name, data)
				if suffix == "completed" {
					return nil
				}
				continue
			}
			terminal := kind == "response.completed" || kind == "response.incomplete"
			resp, _ := event["response"].(map[string]any)
			if terminal && resp == nil {
				return openai.SIWCProtocolError()
			}
			if terminal || strings.Contains(kind, "refusal") || kind == "response.output_item.done" {
				MarkOpenAIUpstreamSafetyEvent(c, http.StatusOK, f.data, result.RequestID)
			}
			if client.Err() != nil {
				disconnected()
			}
			if chat == nil {
				patcher.Patch(event)
			}
			var images []map[string]any
			var imageUsage map[string]any
			if terminal && in.CodexImage {
				images = imageItems(resp)
				result.ImageCount = len(images)
				imageUsage = codexImageUsage(resp, result, in.ImageEvent != "")
			}
			if result.ClientDisconnect {
				if terminal {
					return nil
				}
				continue
			}
			if in.ImageEvent != "" {
				if !terminal {
					if in.Stream && kind == "response.image_generation_call.partial_image" {
						imageStreamFrame(write, in.ImageEvent, "partial_image", map[string]any{"b64_json": event["partial_image_b64"], "partial_image_index": event["partial_image_index"]})
					}
					continue
				}
				if len(images) == 0 {
					return openai.NewSIWCError(502, "image_generation_failed", "Codex returned no image.")
				}
				if in.Stream {
					for _, image := range images {
						if imageUsage != nil {
							image["usage"] = imageUsage
						}
						imageStreamFrame(write, in.ImageEvent, "completed", image)
					}
				} else {
					maps.Copy(c.Writer.Header(), result.ResponseHeaders)
					data := map[string]any{"created": time.Now().Unix(), "data": images}
					if imageUsage != nil {
						data["usage"] = imageUsage
					}
					c.JSON(http.StatusOK, data)
				}
				return nil
			}
			if in.Model != result.UpstreamModel && result.UpstreamModel != "" && resp["model"] == result.UpstreamModel {
				resp["model"] = in.Model
			}
			if chat != nil {
				chunks, err := chat.Consume(event)
				if err != nil {
					var failure *openai.SIWCError
					if errors.As(err, &failure) {
						return failure
					}
					return openai.SIWCProtocolError()
				}
				if in.Stream {
					for _, chunk := range chunks {
						data, _ := json.Marshal(chunk)
						write("", data)
					}
					if terminal {
						write("", []byte("[DONE]"))
					}
				}
			} else if in.Stream {
				data, _ := json.Marshal(event)
				write(f.event, data)
			}
			if terminal {
				if !in.Stream {
					if chat != nil {
						resp = chat.Completion()
					}
					maps.Copy(c.Writer.Header(), result.ResponseHeaders)
					c.JSON(http.StatusOK, resp)
				}
				return nil
			}
		}
	}
}

// WriteSIWCFailure is used after the handler has decided whether an
// uncommitted failure can switch accounts. A failed stream never sends DONE.
func WriteSIWCFailure(c *gin.Context, headers http.Header, failure *openai.SIWCError, chat bool) {
	if status, typ, message, matched := applyErrorPassthroughRule(c, PlatformOpenAI, failure.Status, failure.Body(), failure.Status, failure.Type, failure.Message); matched {
		failure.Status, failure.Type, failure.Message = status, typ, message
	}
	if c.Writer.Written() {
		code, _ := failure.Code.(string)
		MarkOpsStreamFailure(c, failure.Type, code, failure.Message, failure.Status)
		if chat {
			_ = writeSIWCFrame(c.Writer, nil, "", failure.Body())
			return
		}
		event := map[string]any{"type": "error", "code": failure.Code, "message": failure.Message, "param": failure.Param, "error": failure}
		data, _ := json.Marshal(event)
		_ = writeSIWCFrame(c.Writer, nil, "error", data)
		return
	}
	maps.Copy(c.Writer.Header(), headers)
	c.Header("Cache-Control", "no-store")
	failure.Headers(c.Writer.Header())
	c.Data(failure.Status, "application/json", failure.Body())
}

// Existing Ops records retain the original transport error codes.
const (
	OpenAIUpstreamHTTP2StreamErrorCode = "upstream_http2_stream_error"
	OpenAIUpstreamStreamReadErrorCode  = "upstream_stream_read_error"
	OpenAIUpstreamStreamTruncatedCode  = "upstream_stream_truncated"
)
