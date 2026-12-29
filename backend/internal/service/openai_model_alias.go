package service

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

func canonicalizeOpenAIModelAliasSpelling(model string) string {
	return openai.CanonicalizeOpenAIModelAliasSpelling(model)
}

func normalizeKnownOpenAIBillingModel(model string) string {
	normalized := canonicalizeOpenAIModelAliasSpelling(model)
	if normalized == "" {
		return ""
	}

	if base := openai.GPT63ModelID(normalized); base != "" {
		return base
	}
	if base := openai.GPT62ModelID(normalized); base != "" {
		return base
	}
	if openai.IsGPT61TerraModelSpelling(normalized) {
		return "gpt-6.1-terra"
	}
	if openai.IsGPT61SolModelSpelling(normalized) {
		return "gpt-6.1-sol"
	}
	if openai.IsGPT6SolOrLunaModelSpelling(normalized) {
		if strings.HasPrefix(normalized, "gpt-6-sol") {
			return "gpt-6-sol"
		}
		return "gpt-6-luna"
	}

	for _, base := range []string{"gpt-6-astra", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna", "gpt-5.5-pro", "gpt-5.5", "gpt-5.4-mini", "gpt-5.4-nano", "gpt-5.4", "gpt-5.2"} {
		if normalized == base {
			return base
		}
		if suffix, ok := strings.CutPrefix(normalized, base+"-"); ok && isKnownOpenAIModelSuffix(suffix) {
			return base
		}
	}
	if normalized == "gpt-6" {
		return "gpt-6-astra"
	}
	if normalized == "gpt-5.6" {
		return "gpt-5.6-sol"
	}
	if suffix, ok := strings.CutPrefix(normalized, "gpt-5.6-"); ok && isKnownOpenAIModelSuffix(suffix) {
		return "gpt-5.6-sol"
	}
	return ""
}

func isOpenAIGPT56Model(model string) bool {
	return strings.HasPrefix(normalizeKnownOpenAIBillingModel(model), "gpt-5.6-")
}

func isOpenAIGPT6AstraModel(model string) bool {
	return normalizeKnownOpenAIBillingModel(model) == "gpt-6-astra"
}

func appendUsageBillingModelCandidate(candidates []string, seen map[string]struct{}, model string) []string {
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return candidates
	}
	add := func(candidate string) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			return
		}
		key := strings.ToLower(candidate)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		candidates = append(candidates, candidate)
	}

	add(trimmed)
	if canonical := canonicalizeOpenAIModelAliasSpelling(trimmed); canonical != "" {
		add(canonical)
	}
	if normalized := normalizeKnownOpenAIBillingModel(trimmed); normalized != "" {
		add(normalized)
	}
	return candidates
}

func usageBillingModelCandidates(primary string, alternates ...string) []string {
	seen := make(map[string]struct{}, 1+len(alternates))
	candidates := appendUsageBillingModelCandidate(nil, seen, primary)
	for _, alternate := range alternates {
		candidates = appendUsageBillingModelCandidate(candidates, seen, alternate)
	}
	return candidates
}

func firstUsageBillingModel(candidates []string) string {
	for _, candidate := range candidates {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func isKnownOpenAIModelSuffix(suffix string) bool {
	switch suffix {
	case "none", "minimal", "low", "medium", "high", "xhigh", "max", "openai-compact":
		return true
	}
	return isOpenAIModelDateSuffix(suffix)
}

func isOpenAIModelDateSuffix(suffix string) bool {
	parts := strings.Split(suffix, "-")
	if len(parts) != 3 || len(parts[0]) != 4 || len(parts[1]) != 2 || len(parts[2]) != 2 {
		return false
	}
	for _, part := range parts {
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}
