package openai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const SIWCUsageLimitCode = "subscription_sharing_usage_limit_exceeded"

// SIWCError carries the same OpenAI error object in HTTP and SSE responses.
type SIWCError struct {
	ResetsAt        any    `json:"resets_at,omitempty"`
	ResetsInSeconds any    `json:"resets_in_seconds,omitempty"`
	Status          int    `json:"-"`
	Message         string `json:"message"`
	Type            string `json:"type"`
	Param           any    `json:"param"`
	Code            any    `json:"code"`
}

func (e *SIWCError) Error() string { return e.Message }

func (e *SIWCError) Body() []byte {
	b, _ := json.Marshal(map[string]any{"error": e})
	return b
}

func (e *SIWCError) Headers(h http.Header) {
	if e.Status == http.StatusUnauthorized {
		h.Set("WWW-Authenticate", "Bearer")
	}
	if e.Code == SIWCUsageLimitCode {
		h.Set("X-Should-Retry", "false")
	}
}

func SIWCStatusForCode(code string, status int) int {
	switch code {
	case SIWCUsageLimitCode:
		return http.StatusTooManyRequests
	case "subscription_sharing_usage_unavailable", "subscription_sharing_user_unavailable":
		return http.StatusServiceUnavailable
	case "subscription_sharing_user_not_eligible", "subscription_sharing_route_not_supported":
		return http.StatusForbidden
	case "subscription_sharing_unsupported_capability":
		return http.StatusBadRequest
	case "subscription_sharing_invalid_user":
		return http.StatusUnauthorized
	}
	if strings.HasPrefix(code, "chatpass_v2_") {
		return http.StatusForbidden
	}
	return status
}

func NewSIWCError(status int, code, message string) *SIWCError {
	status = SIWCStatusForCode(code, status)
	e := &SIWCError{Status: status, Message: message, Type: "api_error"}
	if code != "" {
		e.Code = code
	}
	switch status {
	case 400:
		e.Type = "invalid_request_error"
	case 401:
		e.Type = "authentication_error"
	case 403:
		e.Type = "permission_error"
	case 404:
		e.Type = "not_found_error"
	case 429:
		e.Type = "rate_limit_error"
	}
	return e
}

func InvalidSIWCParam(param, message string) *SIWCError {
	e := NewSIWCError(http.StatusBadRequest, "", message)
	if param != "" {
		e.Param = param
	}
	return e
}

func SIWCProtocolError() *SIWCError {
	return NewSIWCError(http.StatusBadGateway, "invalid_upstream_response", "OpenAI returned an invalid or interrupted Responses stream.")
}

// SIWCFailure handles both response.failed and top-level error events.
func SIWCFailure(event map[string]any) *SIWCError {
	detail := event
	if response, ok := event["response"].(map[string]any); ok {
		detail = response
	}
	if child, ok := detail["error"].(map[string]any); ok {
		detail = child
	}
	code, _ := detail["code"].(string)
	if code == "" {
		code = "upstream_response_failed"
	}
	msg, _ := detail["message"].(string)
	if msg == "" {
		msg = "OpenAI did not complete the response."
	}
	const usageURL = "https://chatgpt.com/settings/usage"
	if code == SIWCUsageLimitCode && !strings.Contains(msg, usageURL) {
		msg += " Manage usage: " + usageURL
	}
	e := NewSIWCError(http.StatusBadGateway, code, msg)
	e.Param = detail["param"]
	e.ResetsAt, e.ResetsInSeconds = detail["resets_at"], detail["resets_in_seconds"]
	return e
}

// NormalizeSIWCErrorBody accepts OpenAI and SIWC detail envelopes. Never relay
// HTML, proxy diagnostics or plain-text failures as the SDK error message.
func NormalizeSIWCErrorBody(status int, body []byte) *SIWCError {
	var envelope map[string]any
	if json.Unmarshal(body, &envelope) != nil {
		envelope = nil
	}
	detail, openAI := envelope["error"].(map[string]any)
	var msg string
	if !openAI {
		detail, _ = envelope["detail"].(map[string]any)
		msg, _ = envelope["detail"].(string)
	}
	if msg == "" {
		msg, _ = detail["message"].(string)
	}
	if msg == "" {
		msg, _ = detail["detail"].(string)
	}
	if msg == "" {
		msg = fmt.Sprintf("OpenAI returned HTTP %d.", status)
	}
	code, _ := detail["code"].(string)
	e := NewSIWCError(status, code, msg)
	if typ, ok := detail["type"].(string); openAI && ok && typ != "" {
		e.Type = typ
	}
	e.Param = detail["param"]
	e.ResetsAt, e.ResetsInSeconds = detail["resets_at"], detail["resets_in_seconds"]
	return e
}
