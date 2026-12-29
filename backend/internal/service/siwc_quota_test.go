package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type quotaTestRepo struct {
	AccountRepository
	updates chan map[string]any
}

func (r *quotaTestRepo) UpdateExtra(_ context.Context, _ int64, values map[string]any) error {
	r.updates <- values
	return nil
}

func TestSIWCQuotaObservations(t *testing.T) {
	for _, source := range []string{"gateway", "probe", "models"} {
		t.Run(source, func(t *testing.T) {
			repo := &quotaTestRepo{updates: make(chan map[string]any, 1)}
			reset := time.Now().Truncate(time.Second).Add(time.Hour)
			h := http.Header{}
			h.Set("x-codex-secondary-window-minutes", "300")
			h.Set("x-codex-secondary-used-percent", "0")
			h.Set("x-codex-secondary-reset-at", fmt.Sprint(reset.Unix()))
			stream := fmt.Sprintf("data: "+`{"type":"codex.rate_limits","rate_limits":{"primary":{"used_percent":37.5,"window_minutes":10080,"reset_at":%d}}}`+"\n\n", reset.Unix()) + probeEvents
			if source == "models" {
				stream = `{"models":[]}`
			}
			response := &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(stream))}
			if source == "gateway" {
				svc := &OpenAIGatewayService{accountRepo: repo, openAITokenProvider: &siwcGatewayTokens{}, siwcSnapshotThrottle: newAccountWriteThrottle(0)}
				svc.httpUpstream = siwcGatewayTransport(func(*http.Request, string) (*http.Response, error) { return response, nil })
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
				_, failure := svc.ForwardSIWC(c, readyGatewayAccount(1), &SIWCInference{SIWCRequest: &openai.SIWCRequest{Body: map[string]any{}, Stream: true}, Model: "test", MappedModel: "test"})
				require.Nil(t, failure)
				require.NotContains(t, w.Body.String(), "codex.rate_limits")
				require.Contains(t, w.Body.String(), "response.completed")
			} else {
				f := newSIWCTest(t)
				repo.AccountRepository = f.repo
				svc := NewAccountTestService(repo, nil, f.provider, siwcProbeUpstream(func(*http.Request) (*http.Response, error) { return response, nil }))
				a := f.account()
				if source == "models" {
					_, err := svc.FetchOpenAIAccountModels(t.Context(), a)
					require.NoError(t, err)
				} else {
					_, err := svc.runProbe(t.Context(), a, "test", "alias", "sample")
					require.NoError(t, err)
				}
			}
			select {
			case q := <-repo.updates:
				require.Equal(t, 0.0, q["codex_5h_used_percent"])
				require.Equal(t, reset.Format(time.RFC3339), q["codex_5h_reset_at"])
				if source != "models" {
					require.Equal(t, 37.5, q["codex_7d_used_percent"])
					require.Equal(t, reset.Format(time.RFC3339), q["codex_7d_reset_at"])
				}
			case <-time.After(time.Second):
				t.Fatal("no quota snapshot")
			}
		})
	}
}

func TestSIWCQuotaRejectsUnrelatedOrInvalidWindows(t *testing.T) {
	var q siwcQuotaObservation
	for _, event := range []string{
		`{"metered_limit_name":"codex_other","rate_limits":{"primary":{"used_percent":90,"window_minutes":300}}}`,
		`{"rate_limits":{"primary":{"used_percent":90,"window_minutes":60}}}`,
		`{"rate_limits":{"primary":{"used_percent":-1,"window_minutes":300}}}`,
		`{"rate_limits":{"primary":{"window_minutes":10080}}}`,
		`{"rate_limits":{"primary":{"used_percent":2}}}`,
	} {
		q.observeEvent([]byte(event))
		require.Empty(t, q)
	}
}

func TestSIWCPartialQuotaDoesNotThrottleCompleteObservation(t *testing.T) {
	throttle := newAccountWriteThrottle(time.Minute)
	now := time.Now()
	partial := quotaWriteKey{accountID: 1, fiveHour: true}
	require.True(t, throttle.Allow(partial, now))
	require.False(t, throttle.Allow(partial, now))
	require.True(t, throttle.Allow(quotaWriteKey{accountID: 1, fiveHour: true, sevenDay: true}, now))
}
