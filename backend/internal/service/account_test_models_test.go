package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/stretchr/testify/require"
)

type siwcProbeUpstream func(*http.Request) (*http.Response, error)

func (up siwcProbeUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return up(req)
}

func TestFetchOpenAIAccountModelsUsesCurrentGrantReadOnly(t *testing.T) {
	f := newSIWCTest(t)
	calls := 0
	upstream := siwcProbeUpstream(func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, http.MethodGet, req.Method)
		require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
		require.Equal(t, HTTPUpstreamProfileOpenAI, HTTPUpstreamProfileFromContext(req.Context()))
		require.Equal(t, "https://api.openai.com/v1/models", req.URL.String())
		require.Equal(t, "Bearer old-at", req.Header.Get("Authorization"))
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"gpt-model","object":"model","owned_by":"openai"}]}`))}, nil
	})
	svc := NewAccountTestService(f.repo, nil, f.provider, upstream)
	models, err := svc.FetchOpenAIAccountModels(context.Background(), f.account())
	require.NoError(t, err)
	require.Len(t, models, 1)
	require.Equal(t, "gpt-model", models[0].ID)
	for _, state := range []string{openai.SIWCStateVerifying, openai.SIWCStateConsentRequired, openai.SIWCStateReauthRequired, ""} {
		f.repo.account.Credentials["siwc_state"] = state
		_, err = svc.FetchOpenAIAccountModels(context.Background(), f.account())
		require.ErrorIs(t, err, ErrSIWCNotReady)
	}
	require.Equal(t, 1, calls)
	require.Zero(t, f.cache.locks)
	require.Zero(t, f.cache.sets)
	require.Empty(t, f.repo.writes)
}

type scheduledSIWCAccounts struct {
	*siwcTestRepo
	recovers int
}

func (r *scheduledSIWCAccounts) ClearError(context.Context, int64) error {
	r.recovers++
	r.account.Status = StatusActive
	return nil
}

type scheduledSIWCPlans struct {
	ScheduledTestPlanRepository
	updates int
}

func (p *scheduledSIWCPlans) UpdateAfterRun(context.Context, int64, time.Time, time.Time) error {
	p.updates++
	return nil
}

type scheduledSIWCResults struct {
	ScheduledTestResultRepository
	status string
}

func (r *scheduledSIWCResults) Create(_ context.Context, result *ScheduledTestResult) (*ScheduledTestResult, error) {
	r.status = result.Status
	return result, nil
}
func (r *scheduledSIWCResults) PruneOldResults(context.Context, int64, int) error { return nil }

func TestSIWCOnlySuccessfulScheduledTestsCanRecoverReadyGrant(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		auto                    bool
		state                   string
		reason                  string
		expired                 bool
		status                  string
		wantCalls, wantRecovers int
	}{
		{"observation", false, "ready", "temporary", false, "success", 1, 0},
		{"successful recovery", true, "ready", "temporary", false, "success", 1, 1},
		{"client rejected", true, "ready", "chatgpt_client_rejected", false, "failed", 0, 0},
		{"expired token", true, "ready", "temporary", true, "failed", 0, 0},
		{"unverified", true, "verifying", "", false, "failed", 0, 0},
		{"revoked", true, "reauth_required", "", false, "failed", 0, 0},
		{"missing permission", true, "consent_required", "", false, "failed", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSIWCTest(t)
			f.repo.account.Status = StatusError
			f.repo.account.ErrorMessage = tc.reason
			f.repo.account.Credentials["siwc_state"] = tc.state
			if tc.expired {
				f.repo.account.Credentials["expires_at"] = time.Now().Add(-time.Hour).Unix()
			}
			accounts := &scheduledSIWCAccounts{siwcTestRepo: f.repo}
			plans, results := new(scheduledSIWCPlans), new(scheduledSIWCResults)
			calls := 0
			upstream := siwcProbeUpstream(func(req *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "https://api.openai.com/v1/responses", req.URL.String())
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("data: {\"type\":\"response.output_text.delta\",\"delta\":\"OK\"}\n\ndata: {\"type\":\"response.completed\"}\n\n"))}, nil
			})
			svc := NewAccountTestService(accounts, nil, f.provider, upstream)
			runner := NewScheduledTestRunnerService(plans, NewScheduledTestService(plans, results), svc, NewRateLimitService(accounts, nil, nil), nil)
			runner.runOnePlan(context.Background(), &ScheduledTestPlan{ID: 11, AccountID: 1, ModelID: "alias", AutoRecover: tc.auto, CronExpression: "0 * * * *"})
			require.Equal(t, 1, plans.updates)
			require.Equal(t, tc.status, results.status)
			require.Equal(t, tc.wantCalls, calls)
			require.Equal(t, tc.wantRecovers, accounts.recovers)
			require.Zero(t, f.client.rotations.Load())
		})
	}
}
