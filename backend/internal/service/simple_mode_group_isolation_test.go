package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type siwcIsolationCache struct {
	SchedulerCache
	pool    []*Account
	account map[int64]*Account
}

func (c *siwcIsolationCache) GetSnapshot(context.Context, SchedulerBucket) ([]*Account, bool, error) {
	return c.pool, true, nil
}

func (c *siwcIsolationCache) GetAccount(_ context.Context, id int64) (*Account, error) {
	return c.account[id], nil
}

func TestSIWCSnapshotGroupIsolationAndHydration(t *testing.T) {
	cfg := &config.Config{RunMode: config.RunModeSimple, SimpleMode: config.SimpleModeConfig{GroupIsolation: true}}
	account := func(id, group int64, state string) *Account {
		return &Account{
			ID: id, GroupIDs: []int64{group}, Status: StatusActive, Schedulable: true, Type: AccountTypeOAuth, Platform: PlatformOpenAI,
			Credentials: map[string]any{"siwc_state": state},
		}
	}
	cache := &siwcIsolationCache{pool: []*Account{account(1, 7, "ready"), account(2, 11, "ready"), account(3, 11, "ready"), account(4, 11, "ready"), account(5, 11, "consent_required")},
		account: map[int64]*Account{1: account(1, 7, "ready"), 2: account(2, 7, "ready"), 3: account(3, 11, "verifying"), 4: account(4, 11, "ready")}}
	snapshot := NewSchedulerSnapshotService(cache, nil, nil, nil, cfg)
	gateway := &OpenAIGatewayService{cfg: cfg, schedulerSnapshot: snapshot}
	groupID := int64(11)
	pool, _, err := snapshot.ListSchedulableAccounts(context.Background(), &groupID, PlatformOpenAI, false)
	require.NoError(t, err)
	require.Len(t, pool, 3)
	selected, err := gateway.SelectSIWCAccount(context.Background(), groupID, nil, nil)
	require.NoError(t, err)
	require.Equal(t, int64(4), selected.Account.ID)
	_, err = gateway.SelectSIWCAccount(context.Background(), groupID, nil, map[int64]bool{4: true})
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	_, err = gateway.SelectSIWCAccount(context.Background(), 0, nil, nil)
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
}
