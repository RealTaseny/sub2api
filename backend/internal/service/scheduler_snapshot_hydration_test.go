//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type snapshotHydrationCache struct {
	SchedulerCache
	selected *Account
	current  *Account
}

func (c *snapshotHydrationCache) GetSnapshot(context.Context, SchedulerBucket) ([]*Account, bool, error) {
	return []*Account{c.selected}, true, nil
}
func (c *snapshotHydrationCache) GetAccount(context.Context, int64) (*Account, error) {
	return c.current, nil
}

func TestSIWCHydrationRechecksSnapshotMembershipAndIdentity(t *testing.T) {
	cfg := &config.Config{RunMode: config.RunModeSimple}
	cfg.SimpleMode.GroupIsolation = true
	groupID := int64(3)
	selected := &Account{ID: 42, GroupIDs: []int64{groupID}, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"siwc_state": "ready", "_token_version": 1}, Status: StatusActive, Schedulable: true}
	fresh := *selected
	fresh.Credentials = map[string]any{"siwc_state": "ready", "_token_version": 2}
	cache := &snapshotHydrationCache{selected: selected, current: &fresh}
	scheduler := NewSchedulerSnapshotService(cache, nil, nil, nil, cfg)
	current, err := scheduler.hydrateSelectedAccount(t.Context(), &groupID, selected)
	require.NoError(t, err)
	require.EqualValues(t, 2, current.GetCredentialAsInt64("_token_version"))
	fresh.GroupIDs = []int64{4}
	_, err = scheduler.hydrateSelectedAccount(t.Context(), &groupID, selected)
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	cache.selected = &fresh
	visible, _, err := scheduler.ListSchedulableAccounts(t.Context(), &groupID, PlatformOpenAI, false)
	require.NoError(t, err)
	require.Empty(t, visible)
	cache.current = nil
	_, err = scheduler.hydrateSelectedAccount(t.Context(), &groupID, selected)
	require.ErrorIs(t, err, ErrSchedulerCacheNotReady)
}
