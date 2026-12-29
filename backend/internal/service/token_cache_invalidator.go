package service

import "context"

type TokenCacheInvalidator interface {
	InvalidateToken(ctx context.Context, account *Account) error
}

type CompositeTokenCacheInvalidator struct {
	cache OAuthTokenCache
}

func NewCompositeTokenCacheInvalidator(cache OAuthTokenCache) *CompositeTokenCacheInvalidator {
	return &CompositeTokenCacheInvalidator{cache: cache}
}

func (c *CompositeTokenCacheInvalidator) InvalidateToken(ctx context.Context, account *Account) error {
	if c == nil || c.cache == nil || account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeOAuth {
		return nil
	}
	return c.cache.DeleteAccessToken(ctx, OpenAITokenCacheKey(account))
}
