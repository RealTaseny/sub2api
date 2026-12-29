package service

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// opsCyberPolicyKey 在 gin context 中携带 cyber_policy 命中标记。
// 由 gateway 服务层在检测到上游 error.code=="cyber_policy" 时设置，
// handler 在 Forward 返回后读取以触发风控记录、邮件与 tokens=0 用量行。
const opsCyberPolicyKey = "ops_cyber_policy"

// CyberPolicyMark stores upstream safety evidence for the risk center.
type CyberPolicyMark struct {
	Code           string
	Action         string
	Category       string
	Provider       string
	Message        string // 上游 error.message 或拒答说明
	Body           string // 上游 response.failed / 400 / refusal 原始响应片段（未脱敏，落库前统一脱敏）
	UpstreamStatus int    // 上游 HTTP 状态（流式/refusal=200，非流式=400）
	UpstreamInTok  int    // 上游已报 input tokens（如有）
	UpstreamOutTok int    // 上游已报 output tokens（如有）
}

// EffectiveAction 返回风控日志使用的 action（缺省回退 "cyber_policy"）。
func (m *CyberPolicyMark) EffectiveAction() string {
	if m != nil {
		if a := strings.TrimSpace(m.Action); a != "" {
			return a
		}
	}
	return ContentModerationActionCyberPolicy
}

// EffectiveCategory 返回风控日志使用的 highest_category（缺省回退 EffectiveAction）。
func (m *CyberPolicyMark) EffectiveCategory() string {
	if m != nil {
		if c := strings.TrimSpace(m.Category); c != "" {
			return c
		}
	}
	return m.EffectiveAction()
}

// EffectiveProvider 返回风控日志使用的 provider（优先 mark.Provider，其次 fallback，最后按 action 回退）。
func (m *CyberPolicyMark) EffectiveProvider(fallback string) string {
	if m != nil {
		if p := strings.TrimSpace(m.Provider); p != "" {
			return p
		}
	}
	if fb := strings.TrimSpace(fallback); fb != "" {
		return fb
	}
	return PlatformOpenAI
}

// EffectiveOpsErrorType 返回 ops_error_logs 使用的 error_type。
func (m *CyberPolicyMark) EffectiveOpsErrorType() string {
	return "cyber_policy"
}

// MarkOpsCyberPolicy records only the first policy signal in a request.
func MarkOpsCyberPolicy(c *gin.Context, mark CyberPolicyMark) {
	if c == nil {
		return
	}
	if GetOpsCyberPolicy(c) != nil {
		return
	}
	if strings.TrimSpace(mark.Code) == "" {
		mark.Code = "cyber_policy"
	} else {
		mark.Code = strings.TrimSpace(mark.Code)
	}
	mark.Action = strings.TrimSpace(mark.Action)
	mark.Category = strings.TrimSpace(mark.Category)
	mark.Provider = strings.TrimSpace(mark.Provider)
	mark.Message = strings.TrimSpace(mark.Message)
	mark.Body = strings.TrimSpace(mark.Body)
	c.Set(opsCyberPolicyKey, &mark)
}

// GetOpsCyberPolicy returns nil when no policy signal was observed.
func GetOpsCyberPolicy(c *gin.Context) *CyberPolicyMark {
	if c == nil {
		return nil
	}
	if v, ok := c.Get(opsCyberPolicyKey); ok {
		if m, ok := v.(*CyberPolicyMark); ok && m != nil {
			return m
		}
	}
	return nil
}

// detectOpenAICyberPolicy recognizes an explicit cyber_policy error in HTTP or SSE.
func detectOpenAICyberPolicy(payload []byte) (bool, string, string) {
	code := gjson.GetBytes(payload, "error.code").String()
	if code == "" {
		code = gjson.GetBytes(payload, "response.error.code").String()
	}
	if !strings.EqualFold(strings.TrimSpace(code), "cyber_policy") {
		return false, "", ""
	}
	msg := gjson.GetBytes(payload, "error.message").String()
	if msg == "" {
		msg = gjson.GetBytes(payload, "response.error.message").String()
	}
	return true, "cyber_policy", strings.TrimSpace(msg)
}

func markOpenAICyberPolicyEvent(c *gin.Context, payload []byte, upstreamStatus int, usage *OpenAIUsage) bool {
	hit, code, message := detectOpenAICyberPolicy(payload)
	if !hit {
		return false
	}
	mark := CyberPolicyMark{
		Code:           code,
		Message:        message,
		Body:           truncateString(string(payload), 4096),
		UpstreamStatus: upstreamStatus,
	}
	if usage != nil {
		mark.UpstreamInTok = usage.InputTokens
		mark.UpstreamOutTok = usage.OutputTokens
	}
	MarkOpsCyberPolicy(c, mark)
	return true
}
