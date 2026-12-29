package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	oauthTokenKeyPrefix       = "oauth:token:"
	oauthRefreshLockKeyPrefix = "oauth:refresh_lock:"
)

type oauthTokenCache struct {
	rdb *redis.Client
}

func NewOAuthTokenCache(rdb *redis.Client) service.OAuthTokenCache {
	return &oauthTokenCache{rdb: rdb}
}

func (c *oauthTokenCache) GetAccessToken(ctx context.Context, cacheKey string) (string, error) {
	key := fmt.Sprintf("%s%s", oauthTokenKeyPrefix, cacheKey)
	return c.rdb.Get(ctx, key).Result()
}

func (c *oauthTokenCache) SetAccessToken(ctx context.Context, cacheKey string, token string, ttl time.Duration) error {
	key := fmt.Sprintf("%s%s", oauthTokenKeyPrefix, cacheKey)
	return c.rdb.Set(ctx, key, token, ttl).Err()
}

func (c *oauthTokenCache) DeleteAccessToken(ctx context.Context, cacheKey string) error {
	key := fmt.Sprintf("%s%s", oauthTokenKeyPrefix, cacheKey)
	return c.rdb.Del(ctx, key).Err()
}

func (c *oauthTokenCache) AcquireRefreshLock(ctx context.Context, cacheKey string, ttl time.Duration) (string, bool, error) {
	key := oauthRefreshLockKeyPrefix + cacheKey
	owner := uuid.NewString()
	err := c.rdb.Do(ctx, "SET", key, owner, "NX", "PX", ttl.Milliseconds()).Err()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return owner, true, nil
}

var releaseOAuthRefreshLock = redis.NewScript(`
	if redis.call('GET', KEYS[1]) == ARGV[1] then
		return redis.call('DEL', KEYS[1])
	end
	return 0
`)

func (c *oauthTokenCache) ReleaseRefreshLock(ctx context.Context, cacheKey, owner string) error {
	return releaseOAuthRefreshLock.Run(ctx, c.rdb, []string{oauthRefreshLockKeyPrefix + cacheKey}, owner).Err()
}
