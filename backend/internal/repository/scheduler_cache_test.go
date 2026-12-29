package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func checkSIWCSchedulerCache(t *testing.T, client *redis.Client) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, client.Set(ctx, "sched:acc:7", "legacy-token", 0).Err())
	require.NoError(t, client.Set(ctx, "sched:v2:retain", "v2", 0).Err())
	cache := NewSchedulerCache(client)
	require.EqualValues(t, 0, client.Exists(ctx, "sched:acc:7").Val())
	require.Equal(t, "v2", client.Get(ctx, "sched:v2:retain").Val())
	proxyID := int64(33)
	secret := "credential-that-must-not-be-cached"
	account := &service.Account{
		ID: 7, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Status: service.StatusActive, Schedulable: true,
		Credentials: map[string]any{
			"siwc_state": "ready", "codex_state": "ready", "codex_oauth": map[string]any{"access_token": secret, "refresh_token": secret}, "_token_version": 42, "model_mapping": map[string]any{"alias": "gpt-6"},
			"client_id": secret, "email": secret, "subject": secret, "access_token": secret, "refresh_token": secret,
			"id_token": secret, "api_key": secret, "session_key": secret, "cookie": secret, "unrecognized_key": secret,
		},
		Extra:        map[string]any{"api_key": secret, "admin_paused": false, "openai_long_context_billing_enabled": true},
		ErrorMessage: secret, TempUnschedulableReason: secret,
		ProxyID: &proxyID, Proxy: &service.Proxy{ID: proxyID, Username: secret, Password: secret},
		Groups: []*service.Group{{ID: 3, Name: secret}}, GroupIDs: []int64{3},
	}
	account.AccountGroups = []service.AccountGroup{{GroupID: 3, AccountID: 7, Account: account}}
	require.NoError(t, cache.SetAccount(ctx, account))
	for _, key := range []string{"sched:v2:acc:7", "sched:v2:meta:7"} {
		raw, err := client.Get(ctx, key).Bytes()
		require.NoError(t, err)
		for _, private := range []string{secret, "access_token", "refresh_token", "id_token", "api_key", "session_key", "cookie", "Username", "Password"} {
			require.NotContains(t, string(raw), private)
		}
		var cached service.Account
		require.NoError(t, json.Unmarshal(raw, &cached))
		require.Equal(t, "ready", cached.GetCredential("codex_state"))
		require.EqualValues(t, 42, cached.GetCredentialAsInt64("_token_version"))
		require.Equal(t, proxyID, *cached.ProxyID)
		require.True(t, cached.IsSchedulable())
		require.True(t, cached.IsOpenAILongContextBillingEnabled())
		require.Equal(t, "gpt-6", cached.GetMappedModel("alias"))
		require.Equal(t, []int64{3}, cached.GroupIDs)
	}
	require.WithinDuration(t, time.Now().Add(24*time.Hour), time.Now().Add(client.TTL(ctx, "sched:v2:acc:7").Val()), 2*time.Second)
	require.Equal(t, secret, account.Proxy.Password)
	require.Equal(t, secret, account.GetCredential("refresh_token"))
	for _, state := range []string{"verifying", "consent_required", "reauth_required", ""} {
		account.Credentials["siwc_state"] = state
		require.NoError(t, cache.SetAccount(ctx, account))
		current, err := cache.GetAccount(ctx, 7)
		require.NoError(t, err)
		require.False(t, current.IsSchedulable())
	}
}

func TestSIWCSchedulerCacheProjections(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	checkSIWCSchedulerCache(t, client)
}
