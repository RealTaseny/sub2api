package service

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func scopedAccountAccess(ctx context.Context, a *Account, action string) error {
	p := adminaccess.RestrictedFromContext(ctx)
	if p == nil {
		return nil
	}

	if a == nil || !p.Policy.AllowsAccount(action, scopedAccountResource(a)) {
		return infraerrors.NotFound("SCOPED_ACCOUNT_NOT_FOUND", "账户不存在")
	}

	return nil
}
func scopedAccountIDAccess(ctx context.Context, repo AccountRepository, id int64, action string) error {
	if adminaccess.RestrictedFromContext(ctx) == nil {
		return nil
	}
	if repo == nil {
		return infraerrors.NotFound("SCOPED_ACCOUNT_NOT_FOUND", "账户不存在")
	}
	a, err := repo.GetByID(ctx, id)
	if err != nil {
		return infraerrors.NotFound("SCOPED_ACCOUNT_NOT_FOUND", "账户不存在")
	}
	return scopedAccountAccess(ctx, a, action)
}
