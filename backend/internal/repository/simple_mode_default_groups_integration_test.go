//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/ent/group"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestEnsureSimpleModeDefaultGroups(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	client := tx.Client()

	_, err := client.Group.Delete().Where(group.NameEQ("openai-default")).Exec(ctx)
	require.NoError(t, err)
	before, err := client.Group.Query().Count(ctx)
	require.NoError(t, err)
	for i := 0; i < 2; i++ {
		require.NoError(t, ensureSimpleModeDefaultGroups(ctx, client))
	}
	after, err := client.Group.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, before+1, after)
	seed, err := client.Group.Query().Where(group.NameEQ("openai-default")).Only(ctx)
	require.NoError(t, err)
	require.Equal(t, service.PlatformOpenAI, seed.Platform)
	require.Equal(t, service.StatusActive, seed.Status)
	require.Equal(t, service.SubscriptionTypeStandard, seed.SubscriptionType)
	require.False(t, seed.IsExclusive)

	err = client.Group.UpdateOneID(seed.ID).SetStatus(service.StatusDisabled).Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, ensureSimpleModeDefaultGroups(ctx, client))
	updated, err := client.Group.Get(ctx, seed.ID)
	require.NoError(t, err)
	require.Equal(t, service.StatusDisabled, updated.Status)
}
