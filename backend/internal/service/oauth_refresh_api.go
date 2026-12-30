package service

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

const (
	refreshLockTTL        = time.Minute
	refreshPersistTimeout = 10 * time.Second
	refreshCacheTimeout   = 2 * time.Second
)

type siwcCredentialRepository interface {
	ApplyOpenAISIWCCredentials(ctx context.Context, id, expectedTokenVersion int64, credentials, extraPatch map[string]any) (bool, error)
	UpdateOpenAIOAuthTerminalErrorIfCredentialsUnchanged(ctx context.Context, id int64, expectedCreds map[string]any, expectedProxyID *int64, sanitizedCreds map[string]any, errorMsg string) (bool, error)
	SetOpenAIOAuthErrorIfCredentialsUnchanged(ctx context.Context, id int64, expectedCreds map[string]any, expectedProxyID *int64, errorMsg string) (bool, error)
}

type refreshLock struct {
	token chan struct{}
	refs  int
}

// OAuthRefreshAPI serializes all account credential mutations. Background
// refresh, manual refresh and 401 retries recheck the same durable snapshot.
type OAuthRefreshAPI struct {
	accountRepo         AccountRepository
	credentials         siwcCredentialRepository
	proxyRepo           ProxyRepository
	client              OpenAIOAuthClient
	tokenCache          OAuthTokenCache
	allowSingleInstance bool
	mu                  sync.Mutex
	localLocks          map[string]*refreshLock
}

func NewOAuthRefreshAPI(accountRepo AccountRepository, tokenCache OAuthTokenCache, proxyRepo ProxyRepository, client OpenAIOAuthClient, cfg *config.Config) *OAuthRefreshAPI {
	credentials, _ := accountRepo.(siwcCredentialRepository)
	return &OAuthRefreshAPI{
		accountRepo: accountRepo, credentials: credentials, tokenCache: tokenCache, proxyRepo: proxyRepo, client: client,
		allowSingleInstance: cfg.OpenAI.SIWC.AllowSingleInstanceLockFallback, localLocks: make(map[string]*refreshLock),
	}
}

func (api *OAuthRefreshAPI) withLock(ctx context.Context, key string, fn func(context.Context) error) error {
	api.mu.Lock()
	lock := api.localLocks[key]
	if lock == nil {
		lock = &refreshLock{token: make(chan struct{}, 1)}
		api.localLocks[key] = lock
	}
	lock.refs++
	api.mu.Unlock()
	defer func() {
		api.mu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(api.localLocks, key)
		}
		api.mu.Unlock()
	}()
	select {
	case lock.token <- struct{}{}:
		defer func() { <-lock.token }()
	case <-ctx.Done():
		return ctx.Err()
	}

	// Reserve lease time for an irreversible rotation's detached CAS, cache
	// eviction and compare-and-delete, even if the caller goes away.
	ctx, cancel := context.WithTimeout(ctx, refreshLockTTL-refreshPersistTimeout-2*refreshCacheTimeout-5*time.Second)
	defer cancel()
	if api.tokenCache != nil {
		for delay := 50 * time.Millisecond; ; delay = min(500*time.Millisecond, 2*delay) {
			owner, acquired, err := api.tokenCache.AcquireRefreshLock(ctx, key, refreshLockTTL)
			if err != nil {
				if !api.allowSingleInstance {
					return infraerrors.ServiceUnavailable("SIWC_LOCK_UNAVAILABLE", "Cannot acquire ChatGPT credential lock")
				}
				break
			}
			if acquired {
				defer func() {
					releaseCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), refreshCacheTimeout)
					defer stop()
					if err := api.tokenCache.ReleaseRefreshLock(releaseCtx, key, owner); err != nil {
						slog.Warn("siwc_refresh_lock_release_failed")
					}
				}()
				break
			}
			if err := waitOAuthRetry(ctx, delay); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return fn(ctx)
}

func (api *OAuthRefreshAPI) withAccountLock(ctx context.Context, id int64, permission string, fn func(context.Context, *Account) (*Account, error)) (*Account, error) {
	if api.credentials == nil {
		return nil, errors.New("SIWC credential persistence unavailable")
	}
	var result *Account
	err := api.withLock(ctx, OpenAITokenCacheKey(&Account{ID: id}), func(ctx context.Context) error {
		current, err := api.accountRepo.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if current == nil || current.ID != id {
			return ErrAccountNotFound
		}
		// A scoped operator may have waited on a rotation while the account
		// moved to another group. Check the fresh row before any issuer call.
		if principal := adminaccess.RestrictedFromContext(ctx); principal != nil &&
			(permission == "" || !principal.Policy.AllowsAccount(permission, scopedAccountResource(current))) {
			return ErrAccountNotFound
		}
		result, err = fn(ctx, current)
		return err
	})
	return result, err
}

func (api *OAuthRefreshAPI) invalidate(ctx context.Context, account *Account) {
	if api.tokenCache == nil {
		return
	}
	cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshCacheTimeout)
	defer cancel()
	if err := api.tokenCache.DeleteAccessToken(cacheCtx, OpenAITokenCacheKey(account)); err != nil {
		// The provider checks the durable version even on a cache hit.
		slog.Warn("siwc_token_cache_delete_failed", "account_id", account.ID)
	}
}

func (api *OAuthRefreshAPI) apply(parent context.Context, current *Account, credentials, extraPatch map[string]any) (*Account, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), refreshPersistTimeout)
	defer cancel()
	version := current.GetCredentialAsInt64("_token_version")
	credentials["_token_version"] = version + 1
	if mapping, ok := current.Credentials["model_mapping"]; ok {
		credentials["model_mapping"] = mapping
	}
	applied, err := api.credentials.ApplyOpenAISIWCCredentials(ctx, current.ID, version, credentials, extraPatch)
	if err != nil {
		return nil, err
	}
	if !applied {
		return nil, errSIWCChanged
	}
	api.invalidate(ctx, current)
	saved, err := api.accountRepo.GetByID(ctx, current.ID)
	if err != nil {
		return nil, err
	}
	if saved == nil || saved.ID != current.ID || saved.GetCredentialAsInt64("_token_version") != version+1 {
		return nil, errSIWCChanged
	}
	return saved, nil
}

func applySIWCTokens(creds map[string]any, token *openai.TokenResponse) {
	creds["access_token"] = token.AccessToken
	// Never verify a previous ID token against a newly rotated access token.
	creds["id_token"] = token.IDToken
	creds["token_type"] = token.TokenType
	if token.RefreshToken != "" {
		creds["refresh_token"] = token.RefreshToken
	}
	// An omitted scope in a refresh response retains the existing grant.
	// Enrollment and import start without any grant.
	if token.Scope != nil {
		creds["scope"] = *token.Scope
	}
	expiry := token.ExpiresAt
	if expiry == 0 && token.ExpiresIn > 0 {
		expiry = time.Now().Unix() + token.ExpiresIn
	}
	creds["expires_at"] = expiry
	delete(creds, "earliest_refresh_at")
	if token.EarliestRefreshAt > 0 {
		creds["earliest_refresh_at"] = int64(token.EarliestRefreshAt)
	}
}

func validSIWCTokens(a *Account) bool {
	expires := a.GetCredentialAsTime("expires_at")
	kind := a.GetCredential("token_type")
	return strings.TrimSpace(a.GetCredential("access_token")) != "" &&
		strings.TrimSpace(a.GetCredential("refresh_token")) != "" &&
		(kind == "" || strings.EqualFold(kind, "bearer")) && expires != nil && time.Now().Before(*expires)
}

func applySIWCClaims(creds map[string]any, claims *openai.SIWCClaims) {
	creds["subject"] = claims.Subject
	creds["email_verified"] = claims.EmailVerified
	if claims.Auth.AccountID != "" {
		creds["siwc_workspace"] = claims.Auth.AccountID
	}
	creds["issuer"] = openai.SIWCIssuer
	if claims.Email != "" {
		creds["email"] = claims.Email
	}
	if claims.Name != "" {
		creds["name"] = claims.Name
	}
	delete(creds, "verifying_since")
	creds["siwc_state"] = openai.SIWCStateConsentRequired
	if scope, _ := creds["scope"].(string); openai.HasDirectScope(scope) {
		creds["siwc_state"] = openai.SIWCStateReady
	}
}

// Rebuild from an allowlist: access, refresh, ID tokens, provider-specific
// secrets and every token lifetime or grant field must disappear together.
func clearedSIWCCredentials(account *Account, forget bool) map[string]any {
	clean := map[string]any{
		"siwc_state":     openai.SIWCStateReauthRequired,
		"_token_version": account.GetCredentialAsInt64("_token_version") + 1,
	}
	if mapping, ok := account.Credentials["model_mapping"]; ok {
		clean["model_mapping"] = mapping
	}
	if !forget {
		preserveCodex(account, clean)
		for _, key := range []string{"client_id", "subject", "email", "name", "ext_agent_host_id", "issuer"} {
			if value := account.GetCredential(key); value != "" {
				clean[key] = value
			}
		}
	}
	return clean
}

func (api *OAuthRefreshAPI) tryRecoverFromRefreshRace(ctx context.Context, attempted *Account) (*Account, bool) {
	current, err := api.accountRepo.GetByID(ctx, attempted.ID)
	if err != nil || current == nil || current.ID != attempted.ID {
		return nil, false
	}
	changed := current.GetCredentialAsInt64("_token_version") != attempted.GetCredentialAsInt64("_token_version") ||
		current.GetCredential("refresh_token") != attempted.GetCredential("refresh_token")
	return current, changed
}

func (api *OAuthRefreshAPI) reject(parent context.Context, attempted *Account, reason string) (*Account, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), refreshPersistTimeout)
	defer cancel()
	if current, changed := api.tryRecoverFromRefreshRace(ctx, attempted); changed {
		if siwcReady(current) && validSIWCTokens(current) {
			return current, nil
		}
		return nil, errSIWCChanged
	}
	var applied bool
	var err error
	var rejection error
	if reason == "invalid_client" {
		applied, err = api.credentials.SetOpenAIOAuthErrorIfCredentialsUnchanged(ctx, attempted.ID, attempted.Credentials, attempted.ProxyID, "chatgpt_client_rejected")
		rejection = infraerrors.New(http.StatusBadGateway, "chatgpt_client_rejected", "OpenAI rejected this account's client registration")
	} else {
		applied, err = api.credentials.UpdateOpenAIOAuthTerminalErrorIfCredentialsUnchanged(ctx, attempted.ID, attempted.Credentials, attempted.ProxyID, clearedSIWCCredentials(attempted, false), reason)
		rejection = infraerrors.BadRequest("chatgpt_login_required", "Sign in with ChatGPT again")
	}
	if err != nil {
		return nil, err
	}
	if !applied {
		return nil, errSIWCChanged
	}
	api.invalidate(ctx, attempted)
	return nil, rejection
}

// RefreshAccount is the manual entry point. Concurrent requests carrying the
// same account snapshot share the first successful rotation.
func (api *OAuthRefreshAPI) RefreshAccount(ctx context.Context, account *Account) (*Account, error) {
	if account != nil && account.IsCodexOnly() {
		return api.codexAccessWithOptions(ctx, account.ID, "", true)
	}
	return api.refresh(ctx, account, 0, true, "")
}

func (api *OAuthRefreshAPI) refresh(ctx context.Context, account *Account, window time.Duration, force bool, rejectedToken string) (*Account, error) {
	if !siwcAccount(account) {
		return nil, ErrSIWCNotReady
	}
	return api.withAccountLock(ctx, account.ID, "accounts.refresh", func(ctx context.Context, current *Account) (*Account, error) {
		if !siwcAccount(current) || current.ErrorMessage == "chatgpt_client_rejected" {
			return nil, ErrSIWCNotReady
		}
		if current.GetCredential("siwc_state") == openai.SIWCStateVerifying {
			return api.verifyRotation(ctx, current, true)
		}
		if !siwcReady(current) {
			return nil, ErrSIWCNotReady
		}
		if rejectedToken != "" && current.GetCredential("access_token") != rejectedToken && validSIWCTokens(current) {
			return current, nil
		}
		if !force && !siwcRefreshDue(current, window) {
			return current, nil
		}
		if force && rejectedToken == "" && current.GetCredentialAsInt64("_token_version") != account.GetCredentialAsInt64("_token_version") && validSIWCTokens(current) {
			return current, nil
		}
		return api.rotate(ctx, current)
	})
}

func (api *OAuthRefreshAPI) rotate(ctx context.Context, current *Account) (*Account, error) {
	clientID, token := current.GetCredential("client_id"), current.GetCredential("refresh_token")
	if !siwcClientID(clientID) || token == "" || current.GetCredential("subject") == "" {
		return api.reject(ctx, current, "invalid_refresh_token")
	}
	proxyURL, err := api.proxyURL(ctx, current.ProxyID)
	if err != nil {
		return nil, err
	}
	issued, err := api.client.RefreshToken(ctx, clientID, token, proxyURL)
	if err != nil {
		var oauthErr *openai.OAuthError
		if errors.As(err, &oauthErr) && oauthErr.Status >= 400 && oauthErr.Status < 500 &&
			(openai.SIWCTerminalRefreshErrors[oauthErr.Code] || oauthErr.Code == "invalid_client") {
			return api.reject(ctx, current, oauthErr.Code)
		}
		if oauthErr != nil {
			return nil, errSIWCUpstream.WithCause(oauthErr)
		}
		return nil, errSIWCUpstream
	}
	if issued == nil {
		return nil, errSIWCUpstream
	}
	// The provider may already have consumed the old refresh token. First
	// persist the replacement in a non-routable state, even on cancellation.
	credentials := maps.Clone(current.Credentials)
	applySIWCTokens(credentials, issued)
	credentials["siwc_state"] = openai.SIWCStateVerifying
	credentials["verifying_since"] = time.Now().UTC().Format(time.RFC3339)
	pending, err := api.apply(ctx, current, credentials, nil)
	if err != nil {
		return nil, err
	}
	return api.verifyRotation(ctx, pending, false)
}

func (api *OAuthRefreshAPI) verifyRotation(ctx context.Context, pending *Account, recoverExpired bool) (*Account, error) {
	if ctx.Err() != nil {
		return nil, errSIWCVerification
	}
	proxyURL, err := api.proxyURL(ctx, pending.ProxyID)
	if err != nil {
		return nil, err
	}
	claims, err := api.client.VerifyIDToken(ctx, pending.GetCredential("id_token"), pending.GetCredential("client_id"), "", proxyURL)
	if errors.Is(err, openai.ErrSIWCOIDCUnavailable) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return nil, errSIWCVerification
	}
	// Only a signed, matching subject can authorize another rotation. A
	// different account's expired ID token is a permanent verification failure.
	var expired *openai.ExpiredSIWCIdentity
	if recoverExpired && errors.As(err, &expired) && expired.Subject == pending.GetCredential("subject") {
		return api.rotate(ctx, pending)
	}
	if err != nil || claims == nil || claims.Subject == "" || claims.Subject != pending.GetCredential("subject") {
		return api.reject(ctx, pending, "invalid_id_token")
	}
	if recoverExpired {
		if expiry := pending.GetCredentialAsTime("expires_at"); expiry != nil && !time.Now().Before(*expiry) {
			return api.rotate(ctx, pending)
		}
	}
	if !validSIWCTokens(pending) {
		return api.reject(ctx, pending, "invalid_token_response")
	}
	verified := maps.Clone(pending.Credentials)
	applySIWCClaims(verified, claims)
	return api.apply(ctx, pending, verified, nil)
}
