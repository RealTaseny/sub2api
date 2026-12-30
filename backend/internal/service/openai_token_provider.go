package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

const siwcRefreshSkew = time.Minute

type siwcVersionReader interface {
	SIWCReadyVersion(ctx context.Context, accountID int64) (int64, error)
}

type cachedSIWCToken struct {
	Version int64  `json:"version"`
	Expiry  int64  `json:"expires_at"`
	Token   string `json:"token"`
}

type OpenAITokenProvider struct {
	accountRepo AccountRepository
	tokenCache  OAuthTokenCache
	refreshAPI  *OAuthRefreshAPI
}

func NewOpenAITokenProvider(accountRepo AccountRepository, tokenCache OAuthTokenCache, refreshAPI *OAuthRefreshAPI) *OpenAITokenProvider {
	return &OpenAITokenProvider{accountRepo: accountRepo, tokenCache: tokenCache, refreshAPI: refreshAPI}
}

func siwcReady(account *Account) bool {
	return account != nil && account.Status == StatusActive && siwcAuthorized(account)
}

func siwcAuthorized(account *Account) bool {
	return siwcAccount(account) && account.ErrorMessage != "chatgpt_client_rejected" &&
		account.GetCredentialAsInt64("_token_version") > 0 &&
		account.GetCredential("siwc_state") == openai.SIWCStateReady &&
		siwcClientID(account.GetCredential("client_id")) && account.GetCredential("subject") != "" &&
		account.GetCredential("ext_agent_host_id") != "" && openai.HasDirectScope(account.GetCredential("scope"))
}

func siwcRefreshDue(account *Account, window time.Duration) bool {
	if !validSIWCTokens(account) {
		return true
	}
	if earliest := account.GetCredentialAsTime("earliest_refresh_at"); earliest != nil && time.Now().Before(*earliest) {
		return false
	}
	return time.Until(*account.GetCredentialAsTime("expires_at")) <= window
}

func (p *OpenAITokenProvider) cached(ctx context.Context, account *Account) (string, error) {
	version := account.GetCredentialAsInt64("_token_version")
	reader, ok := p.accountRepo.(siwcVersionReader)
	if p.tokenCache == nil || !ok || version <= 0 {
		return "", nil
	}
	raw, err := p.tokenCache.GetAccessToken(ctx, OpenAITokenCacheKey(account))
	var cached cachedSIWCToken
	if err != nil || json.Unmarshal([]byte(raw), &cached) != nil || cached.Token == "" ||
		cached.Version != version || cached.Expiry <= time.Now().Unix() {
		return "", nil
	}
	// The scheduler can lag a revoke or rotation. A quick version-only SQL
	// lookup also covers cache eviction outages and late writes by old readers.
	current, err := reader.SIWCReadyVersion(ctx, account.ID)
	if err != nil {
		return "", err
	}
	if current != version {
		return "", nil
	}
	return cached.Token, nil
}

func (p *OpenAITokenProvider) cache(ctx context.Context, account *Account) {
	version := account.GetCredentialAsInt64("_token_version")
	if p.tokenCache == nil || version <= 0 {
		return
	}
	expiry := account.GetCredentialAsTime("expires_at")
	if expiry == nil {
		return
	}
	ttl := min(time.Until(*expiry)-siwcRefreshSkew, 30*time.Minute)
	if ttl <= 0 {
		return
	}
	payload, err := json.Marshal(cachedSIWCToken{
		Version: version, Expiry: expiry.Unix(), Token: account.GetCredential("access_token"),
	})
	if err != nil {
		return
	}
	if err := p.tokenCache.SetAccessToken(ctx, OpenAITokenCacheKey(account), string(payload), ttl); err != nil {
		slog.Warn("siwc_access_token_cache_write_failed", "account_id", account.ID)
	}
}

func (p *OpenAITokenProvider) GetAccessToken(ctx context.Context, account *Account) (string, error) {
	return p.accessToken(ctx, account, false, "")
}

// GetAccessTokenReadOnly never rotates credentials, changes scheduling state,
// populates the token cache, or writes an error to the account.
func (p *OpenAITokenProvider) GetAccessTokenReadOnly(ctx context.Context, account *Account) (string, error) {
	return p.accessToken(ctx, account, true, "")
}

// GetAccessTokenForScheduledTest permits a probe to recover a transient
// account error only when its durable SIWC grant is still usable. Administrators
// do not route through this path when collecting a fingerprint.
func (p *OpenAITokenProvider) GetAccessTokenForScheduledTest(ctx context.Context, account *Account) (string, error) {
	if account == nil || account.Status != StatusError {
		return p.GetAccessToken(ctx, account)
	}
	current, err := p.accountRepo.GetByID(ctx, account.ID)
	if err != nil {
		return "", err
	}
	if !siwcAuthorized(current) || current.ID != account.ID || current.Status != StatusError ||
		!validSIWCTokens(current) {
		return "", ErrSIWCNotReady
	}
	return current.GetCredential("access_token"), nil
}

func (p *OpenAITokenProvider) ForceRefreshAccessToken(ctx context.Context, account *Account, rejectedToken string) (string, error) {
	if rejectedToken == "" {
		return "", ErrSIWCNotReady
	}
	return p.accessToken(ctx, account, false, rejectedToken)
}

func (p *OpenAITokenProvider) GetCodexAccount(ctx context.Context, account *Account, rejectedToken string) (*Account, error) {
	if account == nil || !account.IsCodexOnly() {
		return nil, ErrSIWCNotReady
	}
	if p.refreshAPI != nil {
		return p.refreshAPI.codexAccess(ctx, account.ID, rejectedToken)
	}
	if p.accountRepo == nil {
		return nil, errCodexLogin
	}
	current, err := p.accountRepo.GetByID(ctx, account.ID)
	if err != nil {
		return nil, err
	}
	if !usableCodex(current, account.ID) {
		return nil, errCodexLogin
	}
	grant := current.codexGrant()
	if rejectedToken != "" && grant.GetCredential("access_token") == rejectedToken {
		return nil, errCodexLogin
	}
	if !validSIWCTokens(grant) {
		return nil, errCodexLogin
	}
	return current, nil
}

func (p *OpenAITokenProvider) accessToken(ctx context.Context, account *Account, readOnly bool, rejectedToken string) (string, error) {
	if !siwcAccount(account) || account.Status != StatusActive || account.GetCredential("siwc_state") != openai.SIWCStateReady || account.ErrorMessage == "chatgpt_client_rejected" {
		return "", ErrSIWCNotReady
	}
	if rejectedToken == "" {
		if token, err := p.cached(ctx, account); err != nil || token != "" {
			return token, err
		}
	}
	current, err := p.accountRepo.GetByID(ctx, account.ID)
	if err != nil {
		return "", err
	}
	if !siwcReady(current) || current.ID != account.ID {
		return "", ErrSIWCNotReady
	}
	if !readOnly && (rejectedToken != "" || siwcRefreshDue(current, siwcRefreshSkew)) {
		current, err = p.refreshAPI.refresh(ctx, current, siwcRefreshSkew, rejectedToken != "", rejectedToken)
		if err != nil {
			return "", err
		}
	}
	if !siwcReady(current) || !validSIWCTokens(current) {
		return "", ErrSIWCNotReady
	}
	if !readOnly {
		p.cache(ctx, current)
	}
	return current.GetCredential("access_token"), nil
}
