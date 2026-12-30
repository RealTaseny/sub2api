package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/gin-gonic/gin"
)

type siwcTokenSource interface {
	GetAccessToken(context.Context, *Account) (string, error)
	ForceRefreshAccessToken(context.Context, *Account, string) (string, error)
}

func (s *OpenAIGatewayService) siwcResponseHeaders(headers http.Header) http.Header {
	dst := responseheaders.FilterHeaders(headers, s.responseHeaderFilter)
	// The outbound representation can be JSON, Chat SSE, or Responses SSE.
	dst.Del("Content-Type")
	dst.Set("Cache-Control", "no-store")
	return dst
}

func siwcCredentialFailure(err error) *openai.SIWCError {
	switch infraerrors.Reason(err) {
	case "chatgpt_client_rejected":
		return openai.NewSIWCError(502, "chatgpt_client_rejected", "OpenAI rejected the account registration.")
	case "chatgpt_login_required":
		return openai.NewSIWCError(401, "chatgpt_login_required", "Sign in with ChatGPT again.")
	case "chatgpt_consent_required":
		return openai.NewSIWCError(403, "chatgpt_consent_required", "ChatGPT plan usage requires consent.")
	}
	return openai.NewSIWCError(502, "credential_refresh_failed", "Could not obtain a valid ChatGPT access token.")
}

func siwcTransportFailure(err error) *openai.SIWCError {
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout() {
		return openai.NewSIWCError(504, "upstream_timeout", "OpenAI request timed out.")
	}
	return openai.NewSIWCError(502, "upstream_connection_error", "Could not reach OpenAI.")
}

func waitSIWCRetry(ctx context.Context, attempt int, header string) bool {
	delay := time.Duration(1<<attempt) * 250 * time.Millisecond
	if seconds, err := strconv.ParseFloat(header, 64); err == nil && seconds >= 0 {
		delay = time.Duration(min(seconds, 10) * float64(time.Second))
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// sendSIWC never forwards downstream credentials, cookies or organization
// headers. A configured proxy is resolved by ID outside the scheduler cache.
func (s *OpenAIGatewayService) sendSIWC(ctx context.Context, account *Account, headers http.Header, query string, payload []byte, sessionID string) (*http.Response, *openai.SIWCError) {
	if !s.siwcEligible(account) {
		return nil, openai.NewSIWCError(503, "account_unavailable", "The selected account is not available.")
	}
	proxyURL := ""
	if account.ProxyID != nil {
		if s.proxyRepo == nil {
			return nil, openai.NewSIWCError(502, "proxy_unavailable", "The selected account's proxy is unavailable.")
		}
		proxy, err := s.proxyRepo.GetByID(ctx, *account.ProxyID)
		if err != nil || proxy == nil || proxy.ID != *account.ProxyID || !proxy.IsActive() || proxy.IsExpired(time.Now()) || proxy.URL() == "" {
			return nil, openai.NewSIWCError(502, "proxy_unavailable", "The selected account's proxy is unavailable.")
		}
		proxyURL = proxy.URL()
	}
	token, err := s.openAITokenProvider.GetAccessToken(ctx, account)
	if err != nil || token == "" {
		return nil, siwcCredentialFailure(err)
	}
	refreshed := false
	attempts := 0
	for {
		if ctx.Err() != nil {
			return nil, siwcTransportFailure(ctx.Err())
		}
		reqCtx := WithHTTPUpstreamRedirectsDisabled(WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI))
		if payload != nil {
			reqCtx = httputil.DetachUpstreamContext(reqCtx)
		}
		method, url := http.MethodGet, openai.SIWCAPIBaseURL+"/models"
		if payload != nil {
			method, url = http.MethodPost, openai.SIWCAPIBaseURL+"/responses"
		}
		req, err := http.NewRequestWithContext(reqCtx, method, url, bytes.NewReader(payload))
		if err != nil {
			return nil, siwcTransportFailure(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept-Encoding", "identity")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "text/event-stream")
			req.Header.Set("Session-Id", sessionID)
		} else {
			req.URL.RawQuery = query
			req.Header.Set("Accept", "application/json")
		}
		for _, k := range []string{"OpenAI-Beta", "Idempotency-Key", "X-Client-Request-Id"} {
			if val := headers.Get(k); val != "" {
				req.Header.Set(k, val)
			}
		}
		resp, err := s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
		if err != nil {
			if resp != nil && resp.Body != nil {
				_ = resp.Body.Close()
			}
			var op *net.OpError
			// Only a failed dial proves that inference has not started.
			if attempts < 2 && errors.As(err, &op) && op.Op == "dial" && waitSIWCRetry(ctx, attempts, "") {
				attempts++
				continue
			}
			return nil, siwcTransportFailure(err)
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp, nil
		}
		if resp.StatusCode < 400 {
			_ = resp.Body.Close()
			return resp, openai.SIWCProtocolError()
		}
		if resp.StatusCode == http.StatusUnauthorized && !refreshed && ctx.Err() == nil {
			_ = resp.Body.Close()
			refreshed = true
			token, err = s.openAITokenProvider.ForceRefreshAccessToken(ctx, account, token)
			if err != nil || token == "" {
				return resp, siwcCredentialFailure(err)
			}
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		_ = resp.Body.Close()
		if err != nil {
			return resp, siwcTransportFailure(err)
		}
		failure := openai.NormalizeSIWCErrorBody(resp.StatusCode, raw)
		if attempts < 2 && resp.StatusCode == 503 && (failure.Code == "subscription_sharing_usage_unavailable" || failure.Code == "subscription_sharing_user_unavailable") && waitSIWCRetry(ctx, attempts, resp.Header.Get("Retry-After")) {
			attempts++
			continue
		}
		return resp, failure
	}
}

func (s *OpenAIGatewayService) observeSIWCLimit(ctx context.Context, a *Account, headers http.Header, model string, failure *openai.SIWCError) {
	if failure != nil && failure.Status == http.StatusTooManyRequests && s.rateLimitService != nil {
		stateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		s.rateLimitService.HandleUpstreamError(stateCtx, a, failure.Status, headers, failure.Body(), model)
	}
}

// ForwardSIWC writes successful responses. Only the handler may finalize an
// error, after deciding whether a pre-commit failure can switch accounts.
func (s *OpenAIGatewayService) ForwardSIWC(c *gin.Context, a *Account, in *SIWCInference) (*OpenAIForwardResult, *openai.SIWCError) {
	started := time.Now()
	ctx := c.Request.Context()
	useCodexResponses := !in.CodexImage && a.IsCodexOnly()
	endpoint := openAIResponsesUpstreamEndpoint
	if in.CodexImage || useCodexResponses {
		endpoint = codexEndpoint
	}
	SetActualOpenAIUpstreamEndpoint(c, endpoint)
	body := maps.Clone(in.Body)
	upstream := a.GetMappedModel(in.MappedModel)
	body["model"] = upstream
	if in.ForceUltrafast && openAIModelSupportsUltrafast(upstream) {
		body["service_tier"] = "ultrafast"
	} else if in.ForceFast {
		body["service_tier"] = "priority"
	}
	SetOpsUpstreamEndpoint(c, endpoint)
	SetOpsUpstreamModel(c, upstream)
	result := &OpenAIForwardResult{Model: in.Model, Stream: in.Stream, UpstreamEndpoint: endpoint,
		ServiceTier: extractOpenAIServiceTier(body), RequestedReasoningEffort: in.RequestedReasoningEffort}
	if upstream != in.Model {
		result.UpstreamModel = upstream
	}
	if reasoning, ok := body["reasoning"].(map[string]any); ok {
		if effort, ok := reasoning["effort"].(string); ok {
			result.ReasoningEffort = optionalTrimmedStringPtr(effort)
		}
	}
	if tier, ok := body["service_tier"].(string); ok && tier == "fast" {
		body["service_tier"] = "priority"
	}
	if in.CodexImage {
		if err := codexImageBody(body, in.ImageEvent != ""); err != nil {
			return nil, openai.InvalidSIWCParam("model", err.Error())
		}
	}
	var resp *http.Response
	var failure *openai.SIWCError
	if in.CodexImage {
		resp, endpoint, failure = s.sendCodexImage(ctx, a, in, body, upstream)
		result.UpstreamEndpoint = endpoint
		SetOpsUpstreamEndpoint(c, endpoint)
		SetActualOpenAIUpstreamEndpoint(c, endpoint)
	} else if useCodexResponses {
		prepareCodexResponsesBody(body)
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, openai.InvalidSIWCParam("", "Invalid request.")
		}
		resp, failure = s.sendCodexResponses(ctx, a, payload, in.SessionID)
	} else {
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, openai.InvalidSIWCParam("", "Invalid request.")
		}
		resp, failure = s.sendSIWC(ctx, a, c.Request.Header, "", payload, in.SessionID)
	}
	if resp != nil {
		result.quota = quotaFromHeaders(resp.Header)
		result.ResponseHeaders = s.siwcResponseHeaders(resp.Header)
		if name := UpstreamRequestIDHeaderName(a); name != "" {
			// Retain only the requested correlation field for asynchronous billing.
			result.UpstreamHeaders = make(http.Header)
			result.UpstreamHeaders.Set(name, resp.Header.Get(name))
		}
		result.RequestID = resp.Header.Get("X-Request-Id")
		if result.RequestID == "" {
			result.RequestID = resp.Header.Get("X-Oai-Request-Id")
		}
	}
	if failure == nil {
		defer func() { _ = resp.Body.Close() }()
		if in.ImageEvent != "" && endpoint != codexEndpoint && (!in.Stream || strings.Contains(resp.Header.Get("Content-Type"), "application/json")) {
			failure = consumeNativeImageJSON(c, resp.Body, in, result, started)
		} else {
			failure = s.consumeSIWCStream(c, resp.Body, in, result, started)
		}
	}
	result.Duration = time.Since(started)
	if failure != nil {
		markOpenAICyberPolicyEvent(c, failure.Body(), failure.Status, &result.Usage)
		MarkOpenAIUpstreamSafetyEvent(c, failure.Status, failure.Body(), result.RequestID)
		// The writer, including bytes committed by a heartbeat, is the sole
		// retry boundary. Never charge an attempt that will be failed over.
		if !c.Writer.Written() {
			result.Usage = OpenAIUsage{}
		}
	}
	if resp != nil {
		s.observeSIWCLimit(ctx, a, resp.Header, upstream, failure)
		if !in.CodexImage {
			result.quota.persistForAccount(s.accountRepo, s.getSIWCSnapshotThrottle(), a)
			if s.rateLimitService != nil {
				if resetAt := exhaustedQuotaResetAtFromMap(result.quota, time.Now()); resetAt != nil {
					stateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
					s.rateLimitService.MarkQuotaExhausted(stateCtx, a, *resetAt)
					cancel()
				}
			}
		}
	}
	return result, failure
}

// RecordSIWCUpstreamFailure retains one credential-free Ops event per attempted
// account, including an attempt recovered by switching before output.
func RecordSIWCUpstreamFailure(c *gin.Context, a *Account, headers http.Header, failure *openai.SIWCError) {
	code, _ := failure.Code.(string)
	proxyID, proxyName := opsUpstreamProxyAttribution(a)
	if a.ProxyID != nil && a.Proxy == nil {
		id := *a.ProxyID
		proxyID, proxyName = &id, opsProxyNameUnknown
	}
	endpoint := GetActualOpenAIUpstreamEndpoint(c)
	event := OpsUpstreamErrorEvent{Platform: PlatformOpenAI, AccountID: a.ID, AccountName: a.Name,
		ProxyID: proxyID, ProxyName: proxyName, UpstreamStatusCode: failure.Status,
		UpstreamRequestID: headers.Get("X-Request-Id"), UpstreamURL: strings.TrimSuffix(openai.SIWCAPIBaseURL, "/v1") + endpoint,
		Stage: GatewayFailureStageInference, Kind: "http_error", Reason: code, Message: failure.Message}
	if strings.HasPrefix(endpoint, "/backend-api/codex/") {
		event.UpstreamURL = codexHost + endpoint
	}
	switch code {
	case "credential_refresh_failed", "chatgpt_login_required", "chatgpt_consent_required", "chatgpt_client_rejected", "codex_login_required":
		event.Stage, event.Scope, event.Kind = GatewayFailureStageAccountAuth, GatewayFailureScopeAccount, "request_error"
		event.UpstreamURL, event.UpstreamStatusCode = "", 0
	case "account_unavailable", "proxy_unavailable", "upstream_connection_error", "upstream_timeout":
		event.Kind, event.UpstreamStatusCode = "request_error", 0
	}
	appendOpsUpstreamError(c, event)
	SetOpsUpstreamError(c, event.UpstreamStatusCode, event.Message, "")
}
