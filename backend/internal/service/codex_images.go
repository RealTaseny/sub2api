package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

const (
	codexEndpoint       = "/backend-api/codex/responses"
	codexModelsEndpoint = "/backend-api/codex/models"
	codexHost           = "https://chatgpt.com"
	codexCLIVersion     = "0.177.3"
	codexCLIOriginator  = "codex_cli_rs"
	codexCLIUserAgent   = codexCLIOriginator + "/" + codexCLIVersion + " (Ubuntu 22.4.0; x86_64) xterm-256color"
	imagePrompt         = "Use the user's image prompt verbatim. Do not rewrite or translate it."
)

func prepareCodexResponsesBody(body map[string]any) {
	if body == nil {
		return
	}
	body["store"] = false
	body["stream"] = true
	if body["instructions"] == nil {
		body["instructions"] = ""
	}
	for _, key := range []string{
		"max_completion_tokens", "temperature", "top_p",
		"frequency_penalty", "presence_penalty",
		"chat_template_kwargs", "user", "metadata",
		"prompt_cache_retention", "safety_identifier",
		"stream_options", "truncation", "stop_sequences", "max_tool_calls",
	} {
		delete(body, key)
	}
	if v, ok := body["max_output_tokens"]; ok && v == nil {
		delete(body, "max_output_tokens")
	}
	if input, ok := body["input"].([]any); ok {
		var cloned []any
		for i, raw := range input {
			item, ok := raw.(map[string]any)
			if !ok || item["role"] != "system" {
				continue
			}
			if cloned == nil {
				cloned = append([]any(nil), input...)
			}
			itemCopy := maps.Clone(item)
			itemCopy["role"] = "developer"
			cloned[i] = itemCopy
		}
		if cloned != nil {
			body["input"] = cloned
		}
	}
}

func codexModelsQuery(rawQuery string) string {
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		values = url.Values{}
	}
	values.Del("format")
	if strings.TrimSpace(values.Get("client_version")) == "" {
		values.Set("client_version", codexCLIVersion)
	}
	return values.Encode()
}

func applyCodexGatewayHeaders(req *http.Request, a *Account, sessionID string, stream bool, endpoint string) {
	req.Host = "chatgpt.com"
	authorizeCodex(req, a)
	if endpoint == codexEndpoint || endpoint == codexModelsEndpoint {
		req.Header.Set("Originator", codexCLIOriginator)
		req.Header.Set("Version", codexCLIVersion)
		req.Header.Set("User-Agent", codexCLIUserAgent)
	}
	req.Header.Set("Accept-Encoding", "identity")
	if req.Method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	if endpoint == codexEndpoint {
		req.Header.Set("OpenAI-Beta", "responses=experimental")
	}
	if sessionID != "" {
		req.Header.Set("Session-Id", sessionID)
	}
}

func hasImageTool(body map[string]any) bool {
	if body["tool_choice"] == "none" {
		return false
	}
	if choice, ok := body["tool_choice"].(map[string]any); ok {
		if choice["type"] != "allowed_tools" {
			return choice["type"] == "image_generation"
		}
		if !listsImageTool(choice["tools"]) {
			return false
		}
	}
	return listsImageTool(body["tools"])
}

func listsImageTool(value any) bool {
	tools, _ := value.([]any)
	for _, v := range tools {
		if tool, ok := v.(map[string]any); ok && tool["type"] == "image_generation" {
			return true
		}
	}
	return false
}

// Responses clients can replay an image call in full or reference its ID.
// Both require Codex even when tools are disabled for the current turn.
func hasImageGenerationHistory(body map[string]any) bool {
	input, _ := body["input"].([]any)
	for _, raw := range input {
		item, _ := raw.(map[string]any)
		if item["type"] == "image_generation_call" {
			return true
		}
		id, _ := item["id"].(string)
		if strings.HasPrefix(id, "ig_") && (item["type"] == "item_reference" || len(item) == 1) {
			return true
		}
	}
	return false
}

func imageFields(raw []byte, contentType string) (map[string]any, error) {
	kind, params, _ := mime.ParseMediaType(contentType)
	if kind != "multipart/form-data" {
		return openai.DecodeSIWCObject(raw)
	}
	if params["boundary"] == "" {
		return nil, openai.InvalidSIWCParam("image", "Missing multipart boundary.")
	}
	r := multipart.NewReader(bytes.NewReader(raw), params["boundary"])
	fields := map[string]any{}
	var images []any
	for i := 0; ; i++ {
		part, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil || i >= 64 {
			return nil, openai.InvalidSIWCParam("image", "Invalid multipart image request.")
		}
		k := part.FormName()
		if k == "image[]" || k == "images" {
			k = "image"
		}
		if k == "" || fields[k] != nil {
			return nil, openai.InvalidSIWCParam(k, "Invalid or duplicate image field.")
		}
		data, err := io.ReadAll(io.LimitReader(part, (50<<20)+1))
		if err != nil || len(data) > 50<<20 {
			return nil, openai.InvalidSIWCParam(k, "Invalid or oversized upload.")
		}
		if k == "image" || k == "mask" {
			typ := http.DetectContentType(data)
			if typ != "image/png" && typ != "image/jpeg" && typ != "image/webp" {
				return nil, openai.InvalidSIWCParam(k, "Expected PNG, JPEG or WebP.")
			}
			value := "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(data)
			if k == "image" {
				images = append(images, value)
			} else {
				fields[k] = value
			}
		} else if k == "n" || k == "partial_images" || k == "output_compression" || k == "stream" {
			var value any
			if json.Unmarshal(data, &value) != nil {
				return nil, openai.InvalidSIWCParam(k, "Invalid image option.")
			}
			fields[k] = value
		} else {
			fields[k] = string(data)
		}
	}
	if len(images) > 0 {
		fields["image"] = images
	}
	return fields, nil
}

func imageURL(v any) string {
	if item, ok := v.(map[string]any); ok {
		v = item["image_url"]
	}
	s, _ := v.(string)
	if strings.HasPrefix(s, "data:image/") && strings.Contains(s, ";base64,") {
		return s
	}
	if u, err := url.Parse(s); err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil {
		return s
	}
	return ""
}

// Convert Images input before the normal group, model, audit and billing checks.
// The public image model remains the scheduling key, never the driver model.
func NormalizeCodexImages(raw []byte, contentType string, edit bool) ([]byte, error) {
	f, err := imageFields(raw, contentType)
	if err != nil {
		return nil, err
	}
	prompt, _ := f["prompt"].(string)
	if strings.TrimSpace(prompt) == "" {
		return nil, openai.InvalidSIWCParam("prompt", "A prompt is required.")
	}
	model, _ := f["model"].(string)
	if f["model"] == nil {
		model = "gpt-image-2"
	}
	if !strings.HasPrefix(model, "gpt-image-") {
		return nil, openai.InvalidSIWCParam("model", "Use a GPT Image model.")
	}
	if format := f["response_format"]; format != nil && format != "b64_json" {
		return nil, openai.InvalidSIWCParam("response_format", "Codex images support b64_json.")
	}
	if n := f["n"]; n != nil && n != json.Number("1") && n != float64(1) {
		return nil, openai.InvalidSIWCParam("n", "Request one image at a time.")
	}
	action := "generate"
	content := []any{map[string]any{"type": "input_text", "text": prompt}}
	if edit {
		action = "edit"
		images := f["image"]
		if images == nil {
			images = f["images"]
		}
		list, ok := images.([]any)
		if !ok && images != nil {
			list = []any{images}
		}
		if len(list) == 0 || len(list) > 16 {
			return nil, openai.InvalidSIWCParam("image", "Edits require 1 to 16 input images.")
		}
		for _, v := range list {
			s := imageURL(v)
			if s == "" {
				return nil, openai.InvalidSIWCParam("image", "Use an uploaded image, data URL or HTTPS image URL.")
			}
			content = append(content, map[string]any{"type": "input_image", "image_url": s})
		}
	} else if f["image"] != nil || f["images"] != nil || f["mask"] != nil {
		return nil, openai.InvalidSIWCParam("image", "Use /v1/images/edits for input images.")
	}
	tool := map[string]any{"type": "image_generation", "action": action, "model": model}
	for _, k := range []string{"size", "quality", "complexity", "background", "output_format", "moderation", "output_compression", "partial_images", "input_fidelity", "style"} {
		if v := f[k]; v != nil {
			tool[k] = v
		}
	}
	if f["mask"] != nil {
		mask := imageURL(f["mask"])
		if mask == "" {
			return nil, openai.InvalidSIWCParam("mask", "Invalid mask.")
		}
		tool["input_image_mask"] = map[string]any{"image_url": mask}
	}
	body := map[string]any{"model": model, "stream": f["stream"], "instructions": imagePrompt,
		"input": []any{map[string]any{"type": "message", "role": "user", "content": content}},
		"tools": []any{tool}, "tool_choice": map[string]any{"type": "image_generation"}}
	return json.Marshal(body)
}

func codexImageBody(body map[string]any, imagesAPI bool) error {
	prepareCodexResponsesBody(body)
	if imagesAPI {
		model, _ := body["model"].(string)
		if !strings.HasPrefix(model, "gpt-image-") {
			return openai.InvalidSIWCParam("model", "Expected a mapped GPT Image model.")
		}
		tools, _ := body["tools"].([]any)
		if len(tools) != 1 {
			return openai.InvalidSIWCParam("tools", "Expected an image generation tool.")
		}
		tool, _ := tools[0].(map[string]any)
		if tool["type"] != "image_generation" {
			return openai.InvalidSIWCParam("tools", "Expected an image generation tool.")
		}
		copyTool := make(map[string]any, len(tool))
		for k, v := range tool {
			copyTool[k] = v
		}
		copyTool["model"] = model
		body["tools"] = []any{copyTool}
		driver := strings.TrimSpace(os.Getenv("SUB2API_IMAGES_MAIN_MODEL"))
		if driver == "" {
			driver = "gpt-5.6-luna"
		}
		body["model"] = driver
	}
	return nil
}

func (s *OpenAIGatewayService) sendCodexRequest(ctx context.Context, selected *Account, payload []byte, endpoint string, stream bool) (*http.Response, *openai.SIWCError) {
	return s.sendCodexHTTP(ctx, selected, http.MethodPost, endpoint, "", payload, "", stream)
}

func (s *OpenAIGatewayService) sendCodexResponses(ctx context.Context, selected *Account, payload []byte, sessionID string) (*http.Response, *openai.SIWCError) {
	return s.sendCodexHTTP(ctx, selected, http.MethodPost, codexEndpoint, "", payload, sessionID, true)
}

func (s *OpenAIGatewayService) sendCodexModels(ctx context.Context, selected *Account, rawQuery string) (*http.Response, *openai.SIWCError) {
	return s.sendCodexHTTP(ctx, selected, http.MethodGet, codexModelsEndpoint, codexModelsQuery(rawQuery), nil, "", false)
}

func (s *OpenAIGatewayService) sendCodexHTTP(ctx context.Context, selected *Account, method, endpoint, query string, payload []byte, sessionID string, stream bool) (*http.Response, *openai.SIWCError) {
	rejected := ""
	if s.codexRefresh == nil {
		return nil, openai.NewSIWCError(503, "codex_unavailable", "Codex credentials are unavailable.")
	}
	for {
		a, err := s.codexRefresh.codexAccess(ctx, selected.ID, rejected)
		if err != nil || !s.siwcEligible(a) || !sameProxyID(a.ProxyID, selected.ProxyID) {
			return nil, openai.NewSIWCError(503, "codex_login_required", "A linked Codex account is required.")
		}
		proxy, err := s.codexRefresh.proxyURL(ctx, a.ProxyID)
		if err != nil {
			return nil, openai.NewSIWCError(502, "proxy_unavailable", "The selected proxy is unavailable.")
		}
		upstream := WithHTTPUpstreamRedirectsDisabled(WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI))
		if payload != nil {
			upstream = httputil.DetachUpstreamContext(upstream)
		}
		var bodyReader io.Reader
		if payload != nil {
			bodyReader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(upstream, method, codexHost+endpoint, bodyReader)
		if err != nil {
			return nil, siwcTransportFailure(err)
		}
		if query != "" {
			req.URL.RawQuery = query
		}
		applyCodexGatewayHeaders(req, a, sessionID, stream, endpoint)
		resp, err := s.httpUpstream.Do(req, proxy, a.ID, a.Concurrency)
		if err != nil {
			if resp != nil && resp.Body != nil {
				resp.Body.Close()
			}
			return nil, siwcTransportFailure(err)
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp, nil
		}
		if resp.StatusCode == 401 && rejected == "" {
			resp.Body.Close()
			rejected = a.codexGrant().GetCredential("access_token")
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		resp.Body.Close()
		if err != nil || resp.StatusCode < 400 {
			return resp, openai.SIWCProtocolError()
		}
		if resp.StatusCode == 401 {
			return resp, openai.NewSIWCError(502, "codex_login_required", "Reconnect the Codex account.")
		}
		return resp, openai.NormalizeSIWCErrorBody(resp.StatusCode, raw)
	}
}

func imageItems(resp map[string]any) []map[string]any {
	out, _ := resp["output"].([]any)
	var data []map[string]any
	for _, v := range out {
		item, _ := v.(map[string]any)
		b64, _ := item["result"].(string)
		if item["type"] != "image_generation_call" || b64 == "" {
			continue
		}
		image := map[string]any{"b64_json": b64}
		for _, k := range []string{"revised_prompt", "size", "quality", "output_format", "background"} {
			if item[k] != nil {
				image[k] = item[k]
			}
		}
		data = append(data, image)
	}
	return data
}

func codexImageUsage(resp map[string]any, result *OpenAIForwardResult, imagesAPI bool) map[string]any {
	tool, _ := resp["tool_usage"].(map[string]any)
	usage, _ := tool["image_gen"].(map[string]any)
	if usage == nil {
		usage, _ = tool["image_generation"].(map[string]any)
	}
	if usage != nil {
		u := siwcUsage(usage)
		if imagesAPI {
			result.Usage = u
		} else {
			result.Usage.InputTokens += u.InputTokens
			result.Usage.OutputTokens += u.OutputTokens
			result.Usage.ImageInputTokens += u.ImageInputTokens
			result.Usage.CacheReadInputTokens += u.CacheReadInputTokens
			result.Usage.ImageCacheReadTokens += u.ImageCacheReadTokens
		}
		result.Usage.ImageOutputTokens = u.OutputTokens
	}
	return usage
}

func imageStreamFrame(write func(string, []byte), prefix, kind string, fields map[string]any) {
	name := prefix + "." + kind
	fields["type"] = name
	fields["created_at"] = time.Now().Unix()
	raw, _ := json.Marshal(fields)
	write(name, raw)
}
