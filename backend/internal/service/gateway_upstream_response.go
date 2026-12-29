package service

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/tidwall/gjson"
)

// ExtractUpstreamErrorMessage 从上游响应体中提取错误消息
func ExtractUpstreamErrorMessage(body []byte) string {
	return extractUpstreamErrorMessage(body)
}

// SanitizeUpstreamErrorMessage redacts sensitive query parameter values before
// an upstream error message is recorded or returned to a client.
func SanitizeUpstreamErrorMessage(message string) string {
	return sanitizeUpstreamErrorMessage(message)
}

func extractUpstreamErrorMessage(body []byte) string {
	// OpenAI error envelope: {"type":"error","error":{"type":"...","message":"..."}}
	if m := gjson.GetBytes(body, "error.message").String(); strings.TrimSpace(m) != "" {
		inner := strings.TrimSpace(m)
		// 有些上游会把完整 JSON 作为字符串塞进 message
		if strings.HasPrefix(inner, "{") {
			if innerMsg := gjson.Get(inner, "error.message").String(); strings.TrimSpace(innerMsg) != "" {
				return innerMsg
			}
		}
		return m
	}

	// ChatGPT 内部 API 风格：{"detail":"..."}
	if d := gjson.GetBytes(body, "detail").String(); strings.TrimSpace(d) != "" {
		return d
	}

	// 兜底：尝试顶层 message
	return gjson.GetBytes(body, "message").String()
}

var sensitiveQueryParamRegex = regexp.MustCompile(`(?i)([?&](?:key|api_key|client_secret|access_token|id_token|refresh_token|code)=)[^&"\s]+`)

func sanitizeUpstreamErrorMessage(msg string) string {
	if msg == "" {
		return msg
	}
	return sensitiveQueryParamRegex.ReplaceAllString(msg, `$1***`)
}

func extractOpenAISSEErrorMessage(payload []byte) string {
	if len(payload) == 0 {
		return ""
	}
	for _, path := range []string{"response.error.message", "error.message", "message"} {
		if msg := strings.TrimSpace(gjson.GetBytes(payload, path).String()); msg != "" {
			return sanitizeUpstreamErrorMessage(msg)
		}
	}
	return sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(payload)))
}

// containsASCIIFold reports whether haystack contains needle under ASCII case
// folding.
//
// 逐字节比较在 1MiB 级请求体上等于整段扫描；只按首字节 memchr 又会为每个候选
// 重新探测「大小写两种首字节」各自的整段尾部，候选一多就退化成平方级。这里给
// 大小写两条候选游标，每条只在自身未消费的区间上前进，整体保持线性，
// 结果与逐字节折叠比较完全一致。
func containsASCIIFold(haystack, needle []byte) bool {
	if len(needle) == 0 || len(haystack) < len(needle) {
		return false
	}
	first := needle[0]
	upper := first
	if 'a' <= first && first <= 'z' {
		upper = first - ('a' - 'A')
	}
	last := len(haystack) - len(needle)

	lowerPos := bytes.IndexByte(haystack, first)
	upperPos := -1
	if upper != first {
		upperPos = bytes.IndexByte(haystack, upper)
	}
	for lowerPos >= 0 || upperPos >= 0 {
		pos := lowerPos
		if pos < 0 || (upperPos >= 0 && upperPos < pos) {
			pos = upperPos
		}
		if pos > last {
			return false
		}
		if bytes.EqualFold(haystack[pos:pos+len(needle)], needle) {
			return true
		}
		// 只推进刚刚消费掉的那条游标。
		if pos == lowerPos {
			lowerPos = -1
			if next := bytes.IndexByte(haystack[pos+1:], first); next >= 0 {
				lowerPos = pos + 1 + next
			}
			continue
		}
		upperPos = -1
		if next := bytes.IndexByte(haystack[pos+1:], upper); next >= 0 {
			upperPos = pos + 1 + next
		}
	}
	return false
}
