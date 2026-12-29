//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/stretchr/testify/require"
)

func TestScopedAdminPermissionFieldClassification(t *testing.T) {
	for _, tc := range []struct {
		body string
		want []string
	}{
		{`{"rate_multiplier":0.5}`, []string{"accounts.rate.write"}},
	} {
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(tc.body), &fields))
		got, err := scopedAccountFieldPermissions(fields)
		require.NoError(t, err)
		require.ElementsMatch(t, tc.want, got)
	}
}

func TestScopedAdminPermissionRejectsUnlistedOptions(t *testing.T) {
	for _, body := range []string{`{"extra":{"codex_7d_used_percent":100}}`, `{"extra":{"openai_timezone_mode":"fixed"}}`, `{"extra":{"secret":"x"}}`, `{"extra":{"openai_long_context_billing_enabled":null}}`, `{"extra":{"openai_oauth_responses_websockets_v2_mode":null}}`, `{"rate_multiplier":-1}`, `{"rate_multiplier":null}`} {
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(body), &fields))
		_, err := scopedAccountFieldPermissions(fields)
		require.Error(t, err, body)
	}
}

type scopedPermissionsCapacityGroups struct{ groupCapacityGroupRepoStub }

func (*scopedPermissionsCapacityGroups) ListScopedAdminCapacityGroupIDs(context.Context) ([]int64, error) {
	return []int64{2}, nil
}
func TestScopedAdminPermissionCapacityScopesBeforeAggregation(t *testing.T) {
	groups := &scopedPermissionsCapacityGroups{groupCapacityGroupRepoStub{groupIDs: []int64{1, 2, 3}}}
	accounts := &groupCapacityAccountRepoStub{}
	svc := NewGroupCapacityService(accounts, groups, nil, nil, nil)
	ctx := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{})
	result, err := svc.GetAllGroupCapacity(ctx)
	require.NoError(t, err)
	require.Equal(t, []int64{2}, accounts.requested)
	require.Equal(t, []GroupCapacitySummary{{GroupID: 2}}, result)
	require.Zero(t, groups.listCalls)
	svc.groupRepo = &groupCapacityGroupRepoStub{}
	_, err = svc.GetAllGroupCapacity(ctx)
	require.Error(t, err)
}
