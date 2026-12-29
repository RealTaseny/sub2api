package service

import (
	"context"
	"time"
)

// OAuthTokenCache stores short-lived access tokens and coordinates refresh to avoid stampedes.
type OAuthTokenCache interface {
	// cacheKey identifies one persistent account.
	GetAccessToken(ctx context.Context, cacheKey string) (string, error)
	SetAccessToken(ctx context.Context, cacheKey string, token string, ttl time.Duration) error
	DeleteAccessToken(ctx context.Context, cacheKey string) error

	AcquireRefreshLock(ctx context.Context, cacheKey string, ttl time.Duration) (owner string, acquired bool, err error)
	ReleaseRefreshLock(ctx context.Context, cacheKey, owner string) error
}
