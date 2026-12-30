package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/google/uuid"
)

// Probes may record passive quota observations, but never change scheduling,
// recovery, credential or rate-limit enforcement state.
type AccountTestService struct {
	accounts      AccountRepository
	proxies       ProxyRepository
	tokens        *OpenAITokenProvider
	upstream      HTTPUpstream
	quotaThrottle *accountWriteThrottle
}

func NewAccountTestService(accounts AccountRepository, proxies ProxyRepository, tokens *OpenAITokenProvider, upstream HTTPUpstream) *AccountTestService {
	return &AccountTestService{accounts: accounts, proxies: proxies, tokens: tokens, upstream: upstream, quotaThrottle: newAccountWriteThrottle(siwcSnapshotPersistMinInterval)}
}

type FingerprintOutput struct {
	MappedModel  string  `json:"mapped_model"`
	Text         string  `json:"text"`
	TTFT         float64 `json:"ttft_ms"`
	TPS          float64 `json:"tps"`
	OutputTokens int     `json:"output_tokens"`
	Duration     int64   `json:"duration_ms"`
}

func (s *AccountTestService) request(ctx context.Context, a *Account, token, path string, body []byte) (*http.Response, error) {
	var proxyURL string
	if a.ProxyID != nil {
		proxy, err := s.proxies.GetByID(ctx, *a.ProxyID)
		if err != nil || proxy == nil || !proxy.IsActive() || proxy.IsExpired(time.Now()) {
			return nil, infraerrors.BadRequest("PROXY_UNAVAILABLE", "Account proxy unavailable")
		}
		proxyURL = proxy.URL()
	}
	method := http.MethodPost
	if body == nil {
		method = http.MethodGet
	}
	ctx = WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI)
	req, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(ctx), method, openai.SIWCAPIBaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("session-id", uuid.NewString())
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
	}
	resp, err := s.upstream.Do(req, proxyURL, a.ID, a.Concurrency)
	if err != nil {
		return nil, infraerrors.New(http.StatusBadGateway, "PROBE_FAILED", "Could not reach OpenAI")
	}
	if body == nil || resp.StatusCode/100 != 2 {
		quotaFromHeaders(resp.Header).persist(s.accounts, s.quotaThrottle, a.ID)
	}
	if resp.StatusCode/100 != 2 {
		_ = resp.Body.Close()
		// Preserve the observed status in the diagnostic, not as a panel
		// authentication challenge (which would sign out the administrator).
		return nil, infraerrors.New(http.StatusBadGateway, "PROBE_REJECTED", fmt.Sprintf("OpenAI returned HTTP %d", resp.StatusCode))
	}
	return resp, nil
}

func (s *AccountTestService) codexRequest(ctx context.Context, a *Account, path, query string, body []byte) (*http.Response, *Account, error) {
	rejected := ""
	for {
		current, err := s.tokens.GetCodexAccount(ctx, a, rejected)
		if err != nil {
			return nil, nil, err
		}
		var proxyURL string
		if current.ProxyID != nil {
			proxy, err := s.proxies.GetByID(ctx, *current.ProxyID)
			if err != nil || proxy == nil || !proxy.IsActive() || proxy.IsExpired(time.Now()) {
				return nil, nil, infraerrors.BadRequest("PROXY_UNAVAILABLE", "Account proxy unavailable")
			}
			proxyURL = proxy.URL()
		}
		method := http.MethodPost
		var bodyReader io.Reader
		if body == nil {
			method = http.MethodGet
		} else {
			bodyReader = bytes.NewReader(body)
		}
		reqCtx := WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI)
		req, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(reqCtx), method, codexHost+path, bodyReader)
		if err != nil {
			return nil, nil, err
		}
		if query != "" {
			req.URL.RawQuery = query
		}
		applyCodexGatewayHeaders(req, current, uuid.NewString(), body != nil, path)
		resp, err := s.upstream.Do(req, proxyURL, current.ID, current.Concurrency)
		if err != nil {
			return nil, nil, infraerrors.New(http.StatusBadGateway, "PROBE_FAILED", "Could not reach OpenAI")
		}
		if resp.StatusCode == http.StatusUnauthorized && rejected == "" {
			_ = resp.Body.Close()
			rejected = current.codexGrant().GetCredential("access_token")
			continue
		}
		if body == nil || resp.StatusCode/100 != 2 {
			quotaFromHeaders(resp.Header).persistForAccount(s.accounts, s.quotaThrottle, current)
		}
		if resp.StatusCode/100 != 2 {
			_ = resp.Body.Close()
			return nil, nil, infraerrors.New(http.StatusBadGateway, "PROBE_REJECTED", fmt.Sprintf("OpenAI returned HTTP %d", resp.StatusCode))
		}
		return resp, current, nil
	}
}

func (s *AccountTestService) FetchOpenAIAccountModels(ctx context.Context, a *Account) ([]openai.Model, error) {
	var resp *http.Response
	var err error
	if a != nil && a.IsCodexOnly() {
		resp, _, err = s.codexRequest(ctx, a, codexModelsEndpoint, codexModelsQuery(""), nil)
	} else {
		var token string
		token, err = s.tokens.GetAccessTokenReadOnly(ctx, a)
		if err != nil {
			return nil, err
		}
		resp, err = s.request(ctx, a, token, "/models", nil)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := readUpstreamResponseBodyLimited(resp.Body, 4<<20)
	if err != nil {
		return nil, infraerrors.New(http.StatusBadGateway, "PROBE_FAILED", "Could not read OpenAI model catalog").WithCause(err)
	}
	return parseAccountModels(raw)
}

func parseAccountModels(raw []byte) ([]openai.Model, error) {
	// Some /models responses omit "object":"list". Keep accepting those
	// for account probes without relaxing the public gateway's validation.
	var result struct {
		Data   []openai.Model `json:"data"`
		Models []any          `json:"models"`
	}
	invalid := infraerrors.New(http.StatusBadGateway, "PROBE_FAILED", "OpenAI returned an invalid model catalog")
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, invalid
	}
	if result.Models == nil {
		if result.Data == nil {
			return nil, invalid
		}
		for _, model := range result.Data {
			if model.ID == "" {
				return nil, invalid
			}
		}
		return result.Data, nil
	}

	// Use the gateway's visibility and slug rules for ChatGPT catalogs.
	entries, failure := normalizeSIWCModelEntries(result.Models, true)
	if failure != nil {
		return nil, invalid
	}
	models := make([]openai.Model, 0, len(entries))
	for _, entry := range entries {
		id, _ := entry["id"].(string)
		name, _ := entry["display_name"].(string)
		owner, _ := entry["owned_by"].(string)
		models = append(models, openai.Model{ID: id, Object: "model", OwnedBy: owner, DisplayName: name})
	}
	return models, nil
}

func (s *AccountTestService) Fingerprint(ctx context.Context, id int64, model, prompt string) (*FingerprintOutput, error) {
	account, err := s.accounts.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if account.IsCodexOnly() {
		return s.runCodexProbe(ctx, account, model, prompt)
	}
	token, err := s.tokens.GetAccessTokenReadOnly(ctx, account)
	if err != nil {
		return nil, err
	}
	return s.runProbe(ctx, account, token, model, prompt)
}

func (s *AccountTestService) runCodexProbe(ctx context.Context, a *Account, model, prompt string) (*FingerprintOutput, error) {
	if strings.TrimSpace(prompt) == "" || len(prompt) > 8192 || strings.TrimSpace(model) == "" || len(model) > 256 || !a.IsModelSupported(model) {
		return nil, infraerrors.BadRequest("INVALID_CHALLENGE", "A supported model and challenge are required")
	}
	payload, err := json.Marshal(map[string]any{
		"model": a.GetMappedModel(model), "instructions": "", "store": false, "stream": true, "prompt_cache_key": uuid.NewString(),
		"input": []any{map[string]any{
			"type": "message", "role": "user",
			"content": []any{map[string]any{"type": "input_text", "text": prompt}},
		}},
	})
	if err != nil {
		return nil, err
	}
	start := time.Now()
	resp, current, err := s.codexRequest(ctx, a, codexEndpoint, "", payload)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	quota := quotaFromHeaders(resp.Header)
	result, err := readProbeResponse(resp.Body, start, &quota)
	quota.persistForAccount(s.accounts, s.quotaThrottle, current)
	if err != nil {
		return nil, infraerrors.New(http.StatusBadGateway, "PROBE_FAILED", err.Error())
	}
	result.MappedModel = a.GetMappedModel(model)
	return result, nil
}

func (s *AccountTestService) runProbe(ctx context.Context, a *Account, token, model, prompt string) (*FingerprintOutput, error) {
	if strings.TrimSpace(prompt) == "" || len(prompt) > 8192 || strings.TrimSpace(model) == "" || len(model) > 256 || !a.IsModelSupported(model) {
		return nil, infraerrors.BadRequest("INVALID_CHALLENGE", "A supported model and challenge are required")
	}
	payload, err := json.Marshal(map[string]any{
		"model": a.GetMappedModel(model), "store": false, "stream": true, "prompt_cache_key": uuid.NewString(),
		"input": []map[string]string{{"role": "user", "content": prompt}},
	})
	if err != nil {
		return nil, err
	}
	start := time.Now()
	resp, err := s.request(ctx, a, token, "/responses", payload)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	quota := quotaFromHeaders(resp.Header)
	result, err := readProbeResponse(resp.Body, start, &quota)
	quota.persist(s.accounts, s.quotaThrottle, a.ID)
	if err != nil {
		return nil, infraerrors.New(http.StatusBadGateway, "PROBE_FAILED", err.Error())
	}
	result.MappedModel = a.GetMappedModel(model)
	return result, nil
}

func readProbeResponse(r io.Reader, start time.Time, quota *siwcQuotaObservation) (*FingerprintOutput, error) {
	scan := bufio.NewScanner(io.LimitReader(r, 8<<20))
	scan.Buffer(make([]byte, 8192), 2<<20)
	var first, last time.Time
	var text strings.Builder
	for scan.Scan() {
		data, ok := strings.CutPrefix(scan.Text(), "data:")
		if !ok || strings.TrimSpace(data) == "[DONE]" {
			continue
		}
		var e struct {
			Type     string `json:"type"`
			Delta    string `json:"delta"`
			Text     string `json:"text"`
			Response struct {
				Usage struct {
					Output int `json:"output_tokens"`
				} `json:"usage"`
				Output []struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"output"`
			} `json:"response"`
		}
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			return nil, errors.New("malformed probe event")
		}
		switch e.Type {
		case "codex.rate_limits":
			quota.observeEvent([]byte(data))
		case "response.failed", "response.incomplete", "error":
			return nil, errors.New("OpenAI did not complete the probe")
		case "response.output_text.delta", "response.output_text.done":
			if e.Type == "response.output_text.delta" {
				_, _ = text.WriteString(e.Delta)
			} else if text.Len() == 0 {
				_, _ = text.WriteString(e.Text)
			}
			if e.Delta != "" || (first.IsZero() && text.Len() > 0) {
				last = time.Now()
				if first.IsZero() {
					first = last
				}
			}
		case "response.completed":
			if text.Len() == 0 {
				for _, item := range e.Response.Output {
					for _, part := range item.Content {
						_, _ = text.WriteString(part.Text)
					}
				}
			}
			if text.Len() == 0 {
				return nil, errors.New("empty probe response")
			}
			end := time.Now()
			result := &FingerprintOutput{Text: text.String(), OutputTokens: e.Response.Usage.Output, Duration: end.Sub(start).Milliseconds()}
			if !first.IsZero() {
				result.TTFT = float64(first.Sub(start).Microseconds()) / 1000
				// A single buffered chunk has no measurable token interval.
				// Exclude the delay before the final usage trailer.
				if elapsed := last.Sub(first); result.OutputTokens > 1 && elapsed.Milliseconds() > 0 {
					result.TPS = float64(result.OutputTokens-1) / elapsed.Seconds()
				}
			}
			return result, nil
		}
	}
	return nil, errors.New("probe stream ended before completion")
}

// Scheduled tests have their own token and recovery policy. A manual
// fingerprint result can never reach ScheduledTestRunnerService.tryRecoverAccount.
func (s *AccountTestService) RunTestBackground(ctx context.Context, id int64, model string) (*ScheduledTestResult, error) {
	result := &ScheduledTestResult{StartedAt: time.Now(), Status: "failed"}
	a, err := s.accounts.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	var output *FingerprintOutput
	if a.IsCodexOnly() {
		output, err = s.runCodexProbe(ctx, a, model, "Reply with OK.")
		if err == nil {
			result.Status = "success"
			result.ResponseText = output.Text
		}
	} else {
		var token string
		token, err = s.tokens.GetAccessTokenForScheduledTest(ctx, a)
		if err == nil {
			output, err = s.runProbe(ctx, a, token, model, "Reply with OK.")
			if err == nil {
				result.Status = "success"
				result.ResponseText = output.Text
			}
		}
	}
	if err != nil {
		result.ErrorMessage = err.Error()
	}
	result.FinishedAt = time.Now()
	result.LatencyMs = result.FinishedAt.Sub(result.StartedAt).Milliseconds()
	return result, nil
}
