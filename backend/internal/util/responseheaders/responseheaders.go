package responseheaders

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

// SIWC responses are decoded and re-encoded for the downstream API.
// Only request correlation, rate limits and SDK retry hints describe both.
var defaultAllowed = map[string]struct{}{
	"content-type":         {},
	"x-request-id":         {},
	"x-should-retry":       {},
	"retry-after":          {},
	"retry-after-ms":       {},
	"x-reasoning-included": {},
}

type CompiledHeaderFilter struct {
	allowed     map[string]struct{}
	forceRemove map[string]struct{}
}

var defaultCompiledHeaderFilter = CompileHeaderFilter(config.ResponseHeaderConfig{})

func CompileHeaderFilter(cfg config.ResponseHeaderConfig) *CompiledHeaderFilter {
	allowed := make(map[string]struct{}, len(defaultAllowed)+len(cfg.AdditionalAllowed))
	for key := range defaultAllowed {
		allowed[key] = struct{}{}
	}
	// 关闭时只使用默认白名单，additional/force_remove 不生效
	if cfg.Enabled {
		for _, key := range cfg.AdditionalAllowed {
			normalized := strings.ToLower(strings.TrimSpace(key))
			if normalized == "" {
				continue
			}
			allowed[normalized] = struct{}{}
		}
	}

	forceRemove := map[string]struct{}{}
	if cfg.Enabled {
		forceRemove = make(map[string]struct{}, len(cfg.ForceRemove))
		for _, key := range cfg.ForceRemove {
			normalized := strings.ToLower(strings.TrimSpace(key))
			if normalized == "" {
				continue
			}
			forceRemove[normalized] = struct{}{}
		}
	}

	return &CompiledHeaderFilter{
		allowed:     allowed,
		forceRemove: forceRemove,
	}
}

func FilterHeaders(src http.Header, filter *CompiledHeaderFilter) http.Header {
	if filter == nil {
		filter = defaultCompiledHeaderFilter
	}
	filtered := make(http.Header, len(src))
	var requestID string
	for key, values := range src {
		name := strings.ToLower(key)
		if _, blocked := filter.forceRemove[name]; blocked {
			continue
		}
		switch name {
		case "authorization", "cookie", "set-cookie", "proxy-authorization", "proxy-authenticate",
			"content-length", "content-encoding", "transfer-encoding", "connection", "keep-alive", "trailer", "upgrade", "location":
			continue
		case "x-oai-request-id":
			if len(values) > 0 {
				requestID = values[0]
			}
			continue
		}
		if _, allowed := filter.allowed[name]; !allowed && !strings.HasPrefix(name, "x-codex-") && !strings.HasPrefix(name, "x-ratelimit-") && !strings.HasPrefix(name, "openai-") {
			continue
		}
		for _, value := range values {
			filtered.Add(key, value)
		}
	}
	if _, blocked := filter.forceRemove["x-request-id"]; !blocked && requestID != "" && filtered.Get("X-Request-Id") == "" {
		filtered.Set("X-Request-Id", requestID)
	}
	return filtered
}
