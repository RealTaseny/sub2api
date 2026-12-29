package service

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
)

const (
	codexGenerations = "/backend-api/codex/images/generations"
	codexEdits       = "/backend-api/codex/images/edits"
)

func nativeCodexModel(model string) bool {
	switch model {
	case "gpt-image-1.5", "gpt-image-2", "gpt-image-2.5-flare", "gpt-image-2.5-sunburst",
		"gpt-image-2.5-flare-2026-09-08", "gpt-image-2.5-sunburst-2026-09-08":
		return true
	}
	return model == "gpt-image-2.6" || strings.HasPrefix(model, "gpt-image-2.6-")
}

// Only normalized Images API requests enter this adapter. Responses clients
// always keep the original tool protocol, including any other tools.
func nativeImagePayload(body map[string]any, stream bool) ([]byte, error) {
	tools, _ := body["tools"].([]any)
	input, _ := body["input"].([]any)
	if len(tools) != 1 || len(input) != 1 {
		return nil, openai.SIWCProtocolError()
	}
	tool, _ := tools[0].(map[string]any)
	message, _ := input[0].(map[string]any)
	content, _ := message["content"].([]any)
	if tool["type"] != "image_generation" || len(content) == 0 {
		return nil, openai.SIWCProtocolError()
	}
	native := maps.Clone(tool)
	delete(native, "type")
	delete(native, "action")
	if stream {
		native["stream"] = true
	}
	if v, ok := native["input_image_mask"]; ok {
		native["mask"] = v
		delete(native, "input_image_mask")
	}
	var images []map[string]any
	for _, v := range content {
		item, _ := v.(map[string]any)
		switch item["type"] {
		case "input_text":
			native["prompt"] = item["text"]
		case "input_image":
			images = append(images, map[string]any{"image_url": item["image_url"]})
		}
	}
	if len(images) > 0 {
		native["images"] = images
	}
	return json.Marshal(native)
}

// A missing route is the only reason to try a second endpoint. Never replay a
// transport failure, a model rejection, or a response that already has output.
func (s *OpenAIGatewayService) sendCodexImage(ctx context.Context, a *Account, in *SIWCInference, body map[string]any, model string) (*http.Response, string, *openai.SIWCError) {
	if in.ImageEvent != "" && nativeCodexModel(model) {
		endpoint := codexGenerations
		if in.ImageEvent == "image_edit" {
			endpoint = codexEdits
		}
		payload, err := nativeImagePayload(body, in.Stream)
		if err != nil {
			return nil, endpoint, openai.SIWCProtocolError()
		}
		for {
			resp, failure := s.sendCodexRequest(ctx, a, payload, endpoint, in.Stream)
			missing := failure != nil && resp != nil && (resp.StatusCode == 405 || resp.StatusCode == 404 && failure.Code != "model_not_found" && !strings.Contains(strings.ToLower(failure.Message), "model"))
			if !missing {
				return resp, endpoint, failure
			}
			if endpoint == codexEdits {
				endpoint = codexGenerations
				continue
			}
			if strings.HasPrefix(model, "gpt-image-2.6") {
				return resp, endpoint, failure
			}
			break
		}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, codexEndpoint, openai.InvalidSIWCParam("", "Invalid image request.")
	}
	resp, failure := s.sendCodexRequest(ctx, a, payload, codexEndpoint, true)
	return resp, codexEndpoint, failure
}

func nativeUsage(data map[string]any) OpenAIUsage {
	usage, _ := data["usage"].(map[string]any)
	u := siwcUsage(usage)
	output, _ := usage["output_tokens_details"].(map[string]any)
	u.ImageOutputTokens = u.OutputTokens
	if output["image_tokens"] != nil {
		u.ImageOutputTokens = min(u.OutputTokens, usageCount(output, "image_tokens"))
	}
	input, _ := usage["input_tokens_details"].(map[string]any)
	cached, _ := input["cached_tokens_details"].(map[string]any)
	if cached != nil {
		images := min(u.InputTokens, usageCount(cached, "image_tokens"))
		if input["cached_tokens"] == nil {
			u.CacheReadInputTokens = images + min(u.InputTokens-images, usageCount(cached, "text_tokens"))
		}
		u.ImageCacheReadTokens = min(images, u.ImageInputTokens, u.CacheReadInputTokens)
	}
	return u
}

func consumeNativeImageJSON(c *gin.Context, body io.Reader, in *SIWCInference, result *OpenAIForwardResult, started time.Time) *openai.SIWCError {
	const limit = 128 << 20
	raw, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil || len(raw) > limit {
		return openai.SIWCProtocolError()
	}
	data, err := openai.DecodeSIWCObject(raw)
	if err != nil {
		return openai.SIWCProtocolError()
	}
	if data["error"] != nil {
		return openai.SIWCFailure(data)
	}
	items, _ := data["data"].([]any)
	var images []map[string]any
	for _, v := range items {
		item, _ := v.(map[string]any)
		if b64, _ := item["b64_json"].(string); b64 != "" {
			images = append(images, item)
		}
	}
	if len(images) == 0 {
		return openai.SIWCProtocolError()
	}
	result.ImageCount = len(images)
	result.Usage = nativeUsage(data)
	result.UpstreamResponseModel, _ = data["model"].(string)
	ms := int(time.Since(started).Milliseconds())
	result.FirstTokenMs = &ms
	if in.Stream {
		for _, image := range images {
			if data["usage"] != nil {
				image["usage"] = data["usage"]
			}
			imageStreamFrame(func(name string, raw []byte) {
				if writeSIWCFrame(c.Writer, result.ResponseHeaders, name, raw) != nil {
					result.ClientDisconnect = true
				}
			}, in.ImageEvent, "completed", image)
		}
	} else {
		maps.Copy(c.Writer.Header(), result.ResponseHeaders)
		c.Data(http.StatusOK, "application/json", raw)
	}
	return nil
}
