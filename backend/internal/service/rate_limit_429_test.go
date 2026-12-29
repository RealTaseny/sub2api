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
		{"no reset", 429, nil, `{"error":{"type":"subscription_sharing_usage_limit_exceeded"}}`, 0},
		{"not exhausted", 429, map[string]string{"X-RateLimit-Remaining-Tokens": "70", "X-RateLimit-Reset-Tokens": "30m"}, "", 0},
		{"not rate limited", 401, map[string]string{"Retry-After": "10"}, "", 0},
		{"bad duration", 429, map[string]string{"Retry-After": "invalid"}, "", 0},
		{"past", 429, map[string]string{"Retry-After": "-9"}, "", 0},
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
