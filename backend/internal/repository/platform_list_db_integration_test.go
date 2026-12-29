//go:build integration

package repository

import (
	"context"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// 删除 CHECK 约束后，平台合法性由应用层保证：原生 SQL 写入前的 repository 校验。
func TestUserPlatformQuotaRepository_RejectsUnregisteredPlatform(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	txCtx := dbent.NewTxContext(ctx, tx)
	client := tx.Client()

	userID := mustCreateUserForQuota(t, client)
	repo := NewUserPlatformQuotaRepository(client)
	daily := 5.0
	require.NoError(t, repo.UpsertForUser(txCtx, userID, []UserPlatformQuotaRecord{
		{UserID: userID, Platform: service.PlatformOpenAI, DailyLimitUSD: &daily},
	}))

	for _, platform := range []string{"bogus", "moonshot", "Kimi", "composite"} {
		err := repo.BulkInsertInitial(txCtx, []UserPlatformQuotaRecord{
			{UserID: userID, Platform: service.PlatformOpenAI, DailyLimitUSD: &daily},
			{UserID: userID, Platform: platform, DailyLimitUSD: &daily},
		})
		require.ErrorContains(t, err, "is not allowed", platform)
		err = repo.UpsertForUser(txCtx, userID, []UserPlatformQuotaRecord{
			{UserID: userID, Platform: platform, DailyLimitUSD: &daily},
		})
		require.ErrorContains(t, err, "is not allowed", platform)
	}

	// 被拒绝的写入不产生任何副作用：既有记录保留、未新增任何行。
	got, err := repo.ListByUser(txCtx, userID)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, service.PlatformOpenAI, got[0].Platform)

	// 三档全空的记录不写入，也不参与校验（与既有 configuredRecords 语义一致）。
	require.NoError(t, repo.BulkInsertInitial(txCtx, []UserPlatformQuotaRecord{{UserID: userID, Platform: "bogus"}}))
}
