package service

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

type OpenAIModelsResponse struct {
	Body    []byte
	Headers http.Header
}

func invalidSIWCModelCatalog() *openai.SIWCError {
	return openai.NewSIWCError(http.StatusBadGateway, "invalid_upstream_response", "OpenAI returned an invalid model catalog.")
}

func isCodexModelCatalogQuery(rawQuery string) bool {
	if strings.TrimSpace(rawQuery) == "" {
		return false
	}
	values, _ := url.ParseQuery(rawQuery)
	return strings.TrimSpace(values.Get("client_version")) != "" ||
		strings.EqualFold(strings.TrimSpace(values.Get("format")), "codex")
}

func upstreamSIWCModelsQuery(rawQuery string) string {
	if strings.TrimSpace(rawQuery) == "" {
		return rawQuery
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil || !values.Has("format") {
		return rawQuery
	}
	values.Del("format")
	return values.Encode()
}

func siwcCodexModelCatalog(raw []byte) ([]map[string]any, *openai.SIWCError) {
	catalog, err := openai.DecodeSIWCObject(raw)
	if err != nil {
		return nil, invalidSIWCModelCatalog()
	}
	if entries, ok := catalog["models"].([]any); ok {
		result := make([]map[string]any, 0, len(entries))
		for _, v := range entries {
			model, ok := v.(map[string]any)
			if !ok {
				return nil, invalidSIWCModelCatalog()
			}
			slug, _ := model["slug"].(string)
			if slug == "" {
				return nil, invalidSIWCModelCatalog()
			}
			result = append(result, maps.Clone(model))
		}
		return result, nil
	}
	entries, ok := catalog["data"].([]any)
	if !ok || catalog["object"] != "list" {
		return nil, invalidSIWCModelCatalog()
	}
	normalized, failure := normalizeSIWCModelEntries(entries, false)
	if failure != nil {
		return nil, failure
	}
	result := make([]map[string]any, 0, len(normalized))
	for i, entry := range normalized {
		slug, _ := entry["id"].(string)
		displayName, _ := entry["display_name"].(string)
		if displayName == "" {
			displayName = slug
		}
		codexEntry := map[string]any{
			"slug":             slug,
			"display_name":     displayName,
			"visibility":       "list",
			"supported_in_api": true,
			"priority":         i + 1,
		}
		for _, key := range []string{"description", "context_window", "max_context_window", "input_modalities", "default_reasoning_level", "supports_parallel_tool_calls", "support_verbosity", "supports_search_tool"} {
			if entry[key] != nil {
				codexEntry[key] = entry[key]
			}
		}
		if levels, ok := entry["supported_reasoning_levels"].([]string); ok && len(levels) > 0 {
			presets := make([]map[string]any, 0, len(levels))
			for _, effort := range levels {
				presets = append(presets, map[string]any{"effort": effort, "description": ""})
			}
			codexEntry["supported_reasoning_levels"] = presets
		}
		result = append(result, codexEntry)
	}
	return result, nil
}

func siwcModelCatalog(raw []byte) ([]map[string]any, *openai.SIWCError) {
	catalog, err := openai.DecodeSIWCObject(raw)
	if err != nil {
		return nil, invalidSIWCModelCatalog()
	}
	entries, ok := catalog["models"].([]any)
	siwcCatalog := ok
	if !ok {
		entries, ok = catalog["data"].([]any)
		if !ok || catalog["object"] != "list" {
			return nil, invalidSIWCModelCatalog()
		}
	}
	return normalizeSIWCModelEntries(entries, siwcCatalog)
}

func normalizeSIWCModelEntries(entries []any, siwcCatalog bool) ([]map[string]any, *openai.SIWCError) {
	result := make([]map[string]any, 0, len(entries))
	for _, v := range entries {
		model, ok := v.(map[string]any)
		if !ok {
			return nil, invalidSIWCModelCatalog()
		}
		id, _ := model["id"].(string)
		if siwcCatalog {
			if model["visibility"] != "list" {
				continue
			}
			id, _ = model["slug"].(string)
		}
		if id == "" {
			return nil, invalidSIWCModelCatalog()
		}
		entry := map[string]any{"id": id, "object": "model", "created": 0, "owned_by": "openai"}
		// Do not pass through upstream prompt templates or private client hints.
		for _, key := range []string{"created", "owned_by", "display_name", "description", "context_window", "max_context_window", "input_modalities", "default_reasoning_level", "supported_reasoning_levels", "supports_parallel_tool_calls", "support_verbosity", "supports_search_tool"} {
			if model[key] != nil {
				entry[key] = model[key]
			}
		}
		if levels, ok := entry["supported_reasoning_levels"].([]any); ok {
			flat := make([]string, 0, len(levels))
			for _, level := range levels {
				if m, ok := level.(map[string]any); ok {
					level = m["effort"]
				}
				if label, ok := level.(string); ok && label != "" {
					flat = append(flat, label)
				}
			}
			entry["supported_reasoning_levels"] = flat
		}
		result = append(result, entry)
	}
	return result, nil
}

// FetchOpenAIModelsList fetches the live account catalog for the admin UI.
func (s *OpenAIGatewayService) FetchOpenAIModelsList(ctx context.Context, account *Account) (*OpenAIModelsResponse, error) {
	response, failure := s.SIWCModels(ctx, account, nil, nil, "", "")
	if failure != nil {
		return nil, failure
	}
	return response, nil
}

func (s *OpenAIGatewayService) SIWCModels(ctx context.Context, account *Account, group *Group, headers http.Header, query, requested string) (*OpenAIModelsResponse, *openai.SIWCError) {
	codexCatalog := requested == "" && isCodexModelCatalogQuery(query)
	var resp *http.Response
	var failure *openai.SIWCError
	if account != nil && account.IsCodexOnly() {
		resp, failure = s.sendCodexModels(ctx, account, query)
	} else {
		resp, failure = s.sendSIWC(ctx, account, headers, upstreamSIWCModelsQuery(query), nil, "")
	}
	result := &OpenAIModelsResponse{}
	if resp != nil {
		result.Headers = s.siwcResponseHeaders(resp.Header)
		s.observeSIWCLimit(ctx, account, resp.Header, "", failure)
		quotaFromHeaders(resp.Header).persistForAccount(s.accountRepo, s.getSIWCSnapshotThrottle(), account)
	}
	if failure != nil {
		return result, failure
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := readUpstreamResponseBodyLimited(resp.Body, resolveUpstreamResponseReadLimit(s.cfg))
	if errors.Is(err, ErrUpstreamResponseBodyTooLarge) {
		return result, openai.NewSIWCError(502, "response_too_large", "OpenAI returned an oversized model catalog.")
	}
	if err != nil {
		return result, siwcTransportFailure(err)
	}
	if codexCatalog {
		entries, failure := siwcCodexModelCatalog(raw)
		if failure != nil {
			return result, failure
		}
		if group != nil {
			entries = s.projectSIWCModelsByKey(ctx, account, group, entries, "slug")
		}
		result.Body, _ = json.Marshal(map[string]any{"models": entries})
		return result, nil
	}
	entries, failure := siwcModelCatalog(raw)
	if failure != nil {
		return result, failure
	}
	if group != nil {
		entries = s.projectSIWCModels(ctx, account, group, entries)
	}
	if requested != "" {
		for _, model := range entries {
			if model["id"] == requested {
				result.Body, _ = json.Marshal(model)
				return result, nil
			}
		}
		return result, siwcMissingModelError()
	}
	result.Body, _ = json.Marshal(map[string]any{"object": "list", "data": entries})
	return result, nil
}

func siwcMissingModelError() *openai.SIWCError {
	failure := openai.NewSIWCError(404, "model_not_found", "The model does not exist or is not available.")
	failure.Param = "model"
	return failure
}

func (s *OpenAIGatewayService) projectSIWCModels(ctx context.Context, a *Account, group *Group, entries []map[string]any) []map[string]any {
	return s.projectSIWCModelsByKey(ctx, a, group, entries, "id")
}

func (s *OpenAIGatewayService) projectSIWCModelsByKey(ctx context.Context, a *Account, group *Group, entries []map[string]any, keyField string) []map[string]any {
	byID := make(map[string]map[string]any, len(entries))
	public := make([]string, 0, len(entries))
	for _, entry := range entries {
		id, _ := entry[keyField].(string)
		byID[id] = entry
		public = append(public, id)
	}
	public = append(public, slices.Sorted(maps.Keys(a.GetModelMapping()))...)
	if s.channelService != nil {
		if channel, err := s.channelService.GetChannelForGroup(ctx, group.ID); err == nil && channel != nil {
			public = append(public, slices.Sorted(maps.Keys(channel.ModelMapping[PlatformOpenAI]))...)
		}
	}
	seen := make(map[string]bool, len(public))
	selected := make([]map[string]any, 0, len(public))
	for _, name := range public {
		if seen[name] || strings.Contains(name, "*") || group.ModelAllowlistEnabled() && !group.ModelAllowlist.Allows(name) {
			continue
		}
		mapping := s.ResolveChannelMapping(ctx, group.ID, name)
		mapped := name
		if mapping.Mapped {
			mapped = mapping.MappedModel
		}
		if !s.siwcModelAllowed(ctx, group.ID, a, name, mapped, mapping) {
			continue
		}
		if entry := byID[a.GetMappedModel(mapped)]; entry != nil {
			projected := maps.Clone(entry)
			projected[keyField] = name
			selected = append(selected, projected)
			seen[name] = true
		}
	}
	return selected
}
