//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type updateAccountCredsRepoStub struct {
	AccountRepository
	account     *Account
	updateCalls int
}

func (r *updateAccountCredsRepoStub) GetByID(ctx context.Context, id int64) (*Account, error) {
	return r.account, nil
}

func (r *updateAccountCredsRepoStub) UpdateAccountMetadata(_ context.Context, a *Account, _ AccountMetadataPatch) error {
	r.updateCalls++
	r.account = a
	return nil
}

func TestUpdateAccountOnlyPermitsPublicModelMapping(t *testing.T) {
	repo := &updateAccountCredsRepoStub{account: &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"refresh_token": "server-only", "_token_version": 42, "siwc_state": "ready"}}}
	svc := &adminServiceImpl{accountRepo: repo, accountMetadataRepo: repo}
	_, err := svc.UpdateAccount(context.Background(), 1, &UpdateAccountInput{Credentials: map[string]any{"model_mapping": map[string]any{"alias": "gpt-6"}}})
	require.NoError(t, err)
	require.Equal(t, "server-only", repo.account.Credentials["refresh_token"])
	require.Equal(t, "gpt-6", repo.account.GetMappedModel("alias"))
	for _, key := range []string{"client_id", "subject", "access_token", "refresh_token", "id_token", "siwc_state", "scope", "_token_version", "ext_agent_host_id", "base_url", "api_key", "email"} {
		patch := map[string]any{key: "not-authoritative"}
		_, err = svc.UpdateAccount(context.Background(), 1, &UpdateAccountInput{Credentials: patch})
		require.Error(t, err, key)
		_, err = svc.BulkUpdateAccounts(context.Background(), &BulkUpdateAccountsInput{AccountIDs: []int64{1}, Credentials: patch})
		require.Error(t, err, key)
	}
	require.Equal(t, 1, repo.updateCalls)
	require.Equal(t, 42, repo.account.Credentials["_token_version"])
}

func TestDefaultSIWCGroupsOnlyUseMigrationNames(t *testing.T) {
	active := func(id int64, name string) Group {
		return Group{ID: id, Name: name, Platform: PlatformOpenAI, Status: StatusActive}
	}
	for _, name := range []string{"default", "openai-default-", "openai-default-team", "openai-default-01", "openai-default-0", "openai-default-2-live"} {
		require.Empty(t, defaultSIWCGroups([]Group{active(4, name)}), name)
	}
	inactive := active(8, "openai-default")
	inactive.Status = "inactive"
	other := active(10, "openai-default")
	other.Platform = "retired"
	groups := []Group{inactive, other, active(5, "openai-default-2"), active(1, "openai-default-support")}
	require.Equal(t, []int64{5}, defaultSIWCGroups(groups))
	groups = append(groups, active(9, "openai-default-12"))
	require.Empty(t, defaultSIWCGroups(groups))
	groups = append(groups, active(2, "openai-default"))
	require.Equal(t, []int64{2}, defaultSIWCGroups(groups))
}
