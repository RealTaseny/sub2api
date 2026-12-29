//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type accountRepoStub struct {
	AccountRepository
	getErr     error
	deleteErr  error
	deletedIDs []int64
}

func (s *accountRepoStub) GetByID(_ context.Context, id int64) (*Account, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	return &Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeOAuth}, nil
}

func (s *accountRepoStub) Delete(_ context.Context, id int64) error {
	s.deletedIDs = append(s.deletedIDs, id)
	return s.deleteErr
}

func TestAdminServiceDeleteAccount(t *testing.T) {
	for _, tc := range []struct {
		name               string
		readErr, deleteErr error
	}{
		{"not found", ErrAccountNotFound, nil},
		{"lookup failure", errors.New("db unavailable"), nil},
		{"delete failure", nil, errors.New("delete failed")},
		{"success", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &accountRepoStub{getErr: tc.readErr, deleteErr: tc.deleteErr}
			svc := &adminServiceImpl{accountRepo: repo}
			err := svc.DeleteAccount(context.Background(), 55)
			if tc.readErr != nil {
				require.ErrorIs(t, err, tc.readErr)
				require.Empty(t, repo.deletedIDs)
				return
			}
			require.ErrorIs(t, err, tc.deleteErr)
			require.Equal(t, []int64{55}, repo.deletedIDs)
		})
	}
}
