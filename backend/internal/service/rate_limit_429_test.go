//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type rateLimit429AccountRepoStub struct {
	AccountRepository
	rateLimitCalls     int
	lastRateLimitID    int64
	lastRateLimitReset time.Time
}

func (r *rateLimit429AccountRepoStub) SetRateLimited(_ context.Context, id int64, resetAt time.Time) error {
	r.rateLimitCalls++
	r.lastRateLimitID = id
	r.lastRateLimitReset = resetAt
	return nil
}

func TestSIWCPassiveRateLimits(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		headers map[string]string
		body    string
		delay   time.Duration
	}{
		{"retry-after", 429, map[string]string{"Retry-After": "3.5"}, "", 3500 * time.Millisecond},
		{"remaining requests", 429, map[string]string{"X-RateLimit-Remaining-Requests": "0", "X-RateLimit-Reset-Requests": "2m30s"}, "", 150 * time.Second},
		{"remaining tokens", 429, map[string]string{"X-RateLimit-Remaining-Tokens": "0", "X-RateLimit-Reset-Tokens": "50s", "Retry-After": "10"}, "", 50 * time.Second},
		{"body code", 429, nil, `{"error":{"type":"rate_limit_error","code":"subscription_sharing_usage_limit_exceeded","resets_in_seconds":120}}`, 120 * time.Second},
		{"no reset", 429, nil, `{"error":{"type":"subscription_sharing_usage_limit_exceeded"}}`, defaultRateLimit429Cooldown},
		{"not exhausted", 429, map[string]string{"X-RateLimit-Remaining-Tokens": "70", "X-RateLimit-Reset-Tokens": "30m"}, "", defaultRateLimit429Cooldown},
		{"not rate limited", 401, map[string]string{"Retry-After": "10"}, "", 0},
		{"bad duration", 429, map[string]string{"Retry-After": "invalid"}, "", defaultRateLimit429Cooldown},
		{"past", 429, map[string]string{"Retry-After": "-9"}, "", defaultRateLimit429Cooldown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := new(rateLimit429AccountRepoStub)
			limits := NewRateLimitService(repo, nil, nil)
			blocker := new(runtimeBlockRecorder)
			limits.SetAccountRuntimeBlocker(blocker)
			headers := make(http.Header)
			for k, v := range tc.headers {
				headers.Set(k, v)
			}
			before := time.Now()
			changed := limits.HandleUpstreamError(context.Background(), &Account{ID: 42, Platform: PlatformOpenAI, Type: AccountTypeOAuth}, tc.status, headers, []byte(tc.body))
			require.Equal(t, tc.delay > 0, changed)
			if tc.delay == 0 {
				require.Zero(t, repo.rateLimitCalls)
				require.Empty(t, blocker.accounts)
			} else {
				require.Equal(t, 1, repo.rateLimitCalls)
				require.Equal(t, int64(42), repo.lastRateLimitID)
				require.WithinDuration(t, before.Add(tc.delay), repo.lastRateLimitReset, time.Second)
				require.Equal(t, []time.Time{repo.lastRateLimitReset}, blocker.until)
			}
		})
	}
}

type stubCodexPlanRefresher struct {
	called chan int64
}

func (s *stubCodexPlanRefresher) RefreshCodexPlan(_ context.Context, id int64) (*Account, error) {
	s.called <- id
	return nil, nil
}

func TestExhaustedQuotaBlocksSchedulingAndExtends429(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	future := now.Add(2 * time.Hour)
	past := now.Add(-10 * time.Minute)

	readyAccount := func(extra map[string]any, codexState string) *Account {
		creds := map[string]any{"siwc_state": "ready"}
		if codexState != "" {
			creds["codex_state"] = codexState
		}
		return &Account{
			ID:          9,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Schedulable: true,
			Credentials: creds,
			Extra:       extra,
		}
	}

	exhausted := readyAccount(map[string]any{
		"codex_plan": map[string]any{
			"codex_5h_used_percent": 100.0,
			"codex_5h_reset_at":     future.Format(time.RFC3339),
		},
	}, "ready")
	require.False(t, exhausted.IsSchedulable(), "account with 100% 5h quota and future reset must not be schedulable")

	rolledOver := readyAccount(map[string]any{
		"codex_plan": map[string]any{
			"codex_5h_used_percent": 100.0,
			"codex_5h_reset_at":     past.Format(time.RFC3339),
		},
	}, "ready")
	require.True(t, rolledOver.IsSchedulable(), "account whose exhausted window reset is in the past must self-heal")

	// HandleUpstreamError with no reset header/body should use known codex_plan reset time.
	repo := new(rateLimit429AccountRepoStub)
	limits := NewRateLimitService(repo, nil, nil)
	blocker := new(runtimeBlockRecorder)
	limits.SetAccountRuntimeBlocker(blocker)
	changed := limits.HandleUpstreamError(context.Background(), exhausted, http.StatusTooManyRequests, http.Header{}, []byte(`{"error":{"type":"subscription_sharing_usage_limit_exceeded"}}`))
	require.True(t, changed)
	require.Equal(t, 1, repo.rateLimitCalls)
	require.WithinDuration(t, future, repo.lastRateLimitReset, time.Second)
	require.Equal(t, []time.Time{repo.lastRateLimitReset}, blocker.until)

	// When no exhausted window reset is known yet, a Codex-linked account should trigger async RefreshCodexPlan.
	repo2 := new(rateLimit429AccountRepoStub)
	limits2 := NewRateLimitService(repo2, nil, nil)
	refresher := &stubCodexPlanRefresher{called: make(chan int64, 1)}
	limits2.SetCodexPlanRefresher(refresher)
	fresh := readyAccount(map[string]any{}, "ready")
	changed = limits2.HandleUpstreamError(context.Background(), fresh, http.StatusTooManyRequests, http.Header{}, []byte(`{"error":{"type":"subscription_sharing_usage_limit_exceeded"}}`))
	require.True(t, changed)
	select {
	case id := <-refresher.called:
		require.Equal(t, int64(9), id)
	case <-time.After(2 * time.Second):
		t.Fatal("expected async RefreshCodexPlan probe on no-reset-time 429")
	}
}
