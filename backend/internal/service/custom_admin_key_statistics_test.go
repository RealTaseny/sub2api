//go:build unit

package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

func scopedStatisticsServiceContext(action string) context.Context {
	return adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{{Permissions: []string{action}, GroupIDs: []int64{1}, AccountTypes: []string{"oauth"}, Platforms: []string{"openai"}}}}})
}

type scopedStatisticsBatchRepo struct {
	AccountRepository
	accounts map[int64]*Account
	clears   int
}

func (r *scopedStatisticsBatchRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	a := r.accounts[id]
	if a == nil {
		return nil, ErrAccountNotFound
	}
	return a, nil
}

func (r *scopedStatisticsBatchRepo) ClearError(context.Context, int64) error {
	r.clears++
	return nil
}

func TestScopedAdminUsageServiceRechecksScopeBeforeSnapshot(t *testing.T) {
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, GroupIDs: []int64{2}, Extra: map[string]any{"codex_5h_used_percent": 25.0}}
	repo := &scopedStatisticsBatchRepo{accounts: map[int64]*Account{1: a}}
	svc := NewAccountUsageService(repo, nil, nil)
	ctx := scopedStatisticsServiceContext("accounts.usage.read")
	u, err := svc.GetPassiveUsage(ctx, 1)
	require.Nil(t, u)
	require.Equal(t, 404, infraerrors.Code(err))
	a.GroupIDs = []int64{1}
	a.Status = StatusError
	u, err = svc.GetPassiveUsage(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, 25.0, u.FiveHour.Utilization)
	require.Zero(t, repo.clears)
	require.Equal(t, StatusError, a.Status)
}
func (r *scopedStatisticsBatchRepo) GetByIDs(ctx context.Context, ids []int64) ([]*Account, error) {
	out := []*Account{}
	for _, id := range ids {
		a, err := r.GetByID(ctx, id)
		if err != nil {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

type scopedStatisticsLogRepo struct {
	usageBatchLogRepoStub
	reads int
}

func (r *scopedStatisticsLogRepo) GetAccountTodayStats(context.Context, int64) (*usagestats.AccountStats, error) {
	r.reads++
	return &usagestats.AccountStats{Cost: 23}, nil
}
func (r *scopedStatisticsLogRepo) GetAccountWindowStats(context.Context, int64, time.Time) (*usagestats.AccountStats, error) {
	r.reads++
	return &usagestats.AccountStats{Cost: 23}, nil
}

func TestScopedAdminBatchRejectsWholeRequestBeforeData(t *testing.T) {
	for _, action := range []string{"accounts.usage.read", "accounts.stats.read"} {
		for _, id := range []int64{2, 3} {
			t.Run(fmt.Sprintf("%s/id=%d", action, id), func(t *testing.T) {
				repo := &scopedStatisticsBatchRepo{accounts: map[int64]*Account{1: {ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, GroupIDs: []int64{1}}, 2: {ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth, GroupIDs: []int64{2}}}}
				logs := &scopedStatisticsLogRepo{}
				svc := &AccountUsageService{accountRepo: repo, usageLogRepo: logs}
				ctx := scopedStatisticsServiceContext(action)
				var err error
				if action == "accounts.usage.read" {
					_, _, err = svc.GetUsageBatch(ctx, []int64{1, id})
				} else {
					_, err = svc.GetTodayStatsBatch(ctx, []int64{1, id})
				}
				require.Equal(t, 404, infraerrors.Code(err))
				require.Zero(t, logs.reads)
				require.Zero(t, repo.clears)
			})
		}
	}
}
