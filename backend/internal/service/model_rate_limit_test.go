package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSIWCModelRateLimits(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	account := &Account{Platform: PlatformOpenAI, Credentials: map[string]any{"model_mapping": map[string]any{"alias": "gpt-model"}}}
	for _, a := range []*Account{nil, account, {Extra: map[string]any{modelRateLimitsKey: "invalid"}}} {
		require.False(t, a.isModelRateLimitedWithContext(ctx, "alias"))
		require.Zero(t, a.GetModelRateLimitRemainingTime("alias"))
	}
	setAccountModelRateLimitSnapshot(account, "gpt-model", now.Add(10*time.Minute), "openai_rate_limited: upstream", now)
	for _, model := range []string{"alias", "gpt-model"} {
		require.True(t, account.isModelRateLimitedWithContext(ctx, model))
		require.Greater(t, account.GetModelRateLimitRemainingTime(model), 9*time.Minute)
		require.LessOrEqual(t, account.GetModelRateLimitRemainingTime(model), 10*time.Minute)
		details, ok := account.activeModelRateLimitDiagnostic(ctx, model)
		require.True(t, ok)
		require.Equal(t, "gpt-model", details.Scope)
		require.Equal(t, "openai_rate_limited", details.Reason)
	}
	require.False(t, account.isModelRateLimitedWithContext(ctx, "other"))
	before := *account
	clearAccountModelRateLimitSnapshot(account, "gpt-model")
	require.True(t, before.isModelRateLimitedWithContext(ctx, "alias"))
	require.False(t, account.isModelRateLimitedWithContext(ctx, "alias"))
	setAccountModelRateLimitSnapshot(account, "gpt-model", now.Add(-time.Hour), "", now)
	require.False(t, account.isModelRateLimitedWithContext(ctx, "gpt-model"))
	require.Zero(t, account.GetModelRateLimitRemainingTime("alias"))
}
