package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

type OpenAIOAuthClient interface {
	ExchangeCode(ctx context.Context, session *openai.OAuthSession, code, issuedClientID string) (*openai.TokenResponse, error)
	RefreshToken(ctx context.Context, clientID, refreshToken, proxyURL string) (*openai.TokenResponse, error)
	VerifyIDToken(ctx context.Context, idToken, issuedClientID, nonce, proxyURL string) (*openai.SIWCClaims, error)
	RevokeToken(ctx context.Context, clientID, token, hint, proxyURL string) error
}

var (
	errSIWCSession      = infraerrors.BadRequest("SIWC_INVALID_SESSION", "Invalid, expired or already used sign-in session")
	errSIWCIdentity     = infraerrors.BadRequest("SIWC_INVALID_IDENTITY", "The ChatGPT registration or identity did not match")
	errSIWCChanged      = infraerrors.New(http.StatusConflict, "SIWC_ACCOUNT_CHANGED", "Account changed during sign-in or refresh")
	errSIWCVerification = infraerrors.New(http.StatusServiceUnavailable, "SIWC_VERIFICATION_UNAVAILABLE", "ChatGPT identity verification is temporarily unavailable")
	errSIWCUpstream     = infraerrors.New(http.StatusBadGateway, "SIWC_OAUTH_FAILED", "OpenAI could not complete this authorization")
)

type OpenAIOAuthService struct {
	planHTTP             func(string) (*http.Client, error)
	sessionStore         *openai.SessionStore
	refresh              *OAuthRefreshAPI
	settings             *SettingService
	rateLimit            *RateLimitService
	config               config.OpenAISIWCConfig
	remoteBrowserEnabled bool
}

func (s *OpenAIOAuthService) SetRateLimitService(rl *RateLimitService) {
	s.rateLimit = rl
}

func ProvideOpenAIOAuthService(refresh *OAuthRefreshAPI, settings *SettingService, cfg *config.Config, store *openai.SessionStore) *OpenAIOAuthService {
	return &OpenAIOAuthService{planHTTP: codexPlanClient, sessionStore: store, refresh: refresh, settings: settings, config: cfg.OpenAI.SIWC, remoteBrowserEnabled: cfg.OpenAI.RemoteBrowser.Enabled}
}

func siwcSessionError(err error) error {
	if errors.Is(err, openai.ErrSessionUnavailable) {
		return infraerrors.ServiceUnavailable("SIWC_SESSION_UNAVAILABLE", "ChatGPT sign-in sessions are temporarily unavailable")
	}
	return errSIWCSession
}

type OpenAIAuthURLResult struct {
	RemoteBrowserEnabled bool   `json:"remote_browser_enabled"`
	AuthURL              string `json:"auth_url"`
	SessionID            string `json:"session_id"`
	LocalCallbackEnabled bool   `json:"local_callback_enabled"`
	RedirectURI          string `json:"redirect_uri"`
}

func siwcAccount(account *Account) bool {
	return account != nil && account.ID > 0 && account.IsOpenAIOAuth() && account.Status != StatusDisabled
}

func siwcClientID(id string) bool {
	return id != "" && id != openai.SIWCDynamicClient && id != openai.CodexClientID && len(id) <= 512 && !strings.ContainsAny(id, " \n\t\r")
}

func sameProxyID(a, b *int64) bool {
	return a == b || (a != nil && b != nil && *a == *b)
}

func (api *OAuthRefreshAPI) proxyURL(ctx context.Context, proxyID *int64) (string, error) {
	if proxyID == nil {
		return "", nil
	}
	proxy, err := api.proxyRepo.GetByID(ctx, *proxyID)
	if err != nil || proxy == nil || !proxy.IsActive() || proxy.IsExpired(time.Now()) {
		return "", infraerrors.BadRequest("SIWC_PROXY_UNAVAILABLE", "The selected proxy is unavailable")
	}
	return proxy.URL(), nil
}

func (s *OpenAIOAuthService) GenerateAuthURL(ctx context.Context, proxyID *int64, accountID int64, consent bool) (*OpenAIAuthURLResult, error) {
	hostID, err := s.settings.GetOpenAISIWCHostID(ctx)
	if err != nil {
		return nil, err
	}
	session := &openai.OAuthSession{
		State: openai.GenerateState(), Nonce: openai.GenerateState(), CodeVerifier: openai.GenerateCodeVerifier(),
		ClientID: openai.SIWCDynamicClient, ExtAgentHostID: hostID, AccountID: accountID,
		RedirectURI: fmt.Sprintf("http://127.0.0.1:%d/auth/callback", s.config.LocalCallbackPort),
		ProxyID:     proxyID, Consent: consent, CreatedAt: time.Now(),
	}
	var loginHint string
	if accountID != 0 {
		account, err := s.refresh.accountRepo.GetByID(ctx, accountID)
		if err != nil {
			return nil, err
		}
		if !siwcAccount(account) || account.ID != accountID || (proxyID != nil && !sameProxyID(proxyID, account.ProxyID)) {
			return nil, errSIWCChanged
		}
		session.ProxyID = account.ProxyID
		session.ExpectedTokenVersion = account.GetCredentialAsInt64("_token_version")
		// A legacy OAuth account may carry an unrelated client ID. Only a
		// verified SIWC registration may be used for returning sign-in.
		if account.GetCredential("ext_agent_host_id") != "" {
			session.ExpectedClientID = account.GetCredential("client_id")
			session.ExpectedSubject = account.GetCredential("subject")
			if !siwcClientID(session.ExpectedClientID) || session.ExpectedSubject == "" {
				return nil, errSIWCIdentity
			}
			session.ClientID = session.ExpectedClientID
			loginHint = account.GetCredential("email")
		}
	}
	session.ProxyURL, err = s.refresh.proxyURL(ctx, session.ProxyID)
	if err != nil {
		return nil, err
	}
	session.AdminUserID = openai.SessionAdmin(ctx)
	session.AuthURL = session.AuthorizationURL(s.settings.GetOpenAISiwcAgentNameHint(ctx), loginHint)
	id, err := s.sessionStore.Create(ctx, session)
	if err != nil {
		return nil, siwcSessionError(err)
	}
	return &OpenAIAuthURLResult{
		AuthURL: session.AuthURL, RemoteBrowserEnabled: s.remoteBrowserEnabled,
		SessionID: id, LocalCallbackEnabled: s.config.LocalCallbackEnable, RedirectURI: session.RedirectURI,
	}, nil
}

type OpenAIExchangeCodeInput struct {
	SessionID string `json:"session_id"`
	Code      string `json:"code"`
	State     string `json:"state"`
	ClientID  string `json:"client_id"`
	Issuer    string `json:"iss"`
	Error     string `json:"error"`
}

// PeekPendingSession is for the remote browser coordinator only. It must never
// be serialized as a response to an administrator.
func (s *OpenAIOAuthService) PeekPendingSession(ctx context.Context, sessionID string) (*openai.OAuthSession, error) {
	session, err := s.sessionStore.PeekPending(ctx, sessionID)
	if err != nil {
		return nil, siwcSessionError(err)
	}
	if session.AuthURL == "" {
		return nil, errSIWCSession
	}
	return session, nil
}

func (s *OpenAIOAuthService) SessionStatus(ctx context.Context, sessionID string) (string, error) {
	status, err := s.sessionStore.Status(ctx, sessionID)
	if err != nil {
		return "", siwcSessionError(err)
	}
	return status, nil
}

// CompleteLoopback consumes only the state received by the isolated listener.
// The authenticated administrator subsequently claims the verified result by
// the separate session ID, never by a token returned to their browser.
func (s *OpenAIOAuthService) CompleteLoopback(ctx context.Context, input OpenAIExchangeCodeInput) error {
	id, session, err := s.sessionStore.ConsumeByState(ctx, input.State)
	if err != nil {
		return siwcSessionError(err)
	}
	creds, err := s.exchange(ctx, session, input)
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshCacheTimeout)
	defer cancel()
	if saveErr := s.sessionStore.FinishCallback(saveCtx, id, creds); saveErr != nil {
		return siwcSessionError(saveErr)
	}
	return err
}

// Check once before sending a one-time code and again inside the mutation
// lock. Neither an intervening rotation nor a proxy edit can rebind a login.
func validateSIWCReauthBinding(session *openai.OAuthSession, current *Account) error {
	if !siwcAccount(current) || current.ID != session.AccountID || current.GetCredentialAsInt64("_token_version") != session.ExpectedTokenVersion || !sameProxyID(current.ProxyID, session.ProxyID) {
		return errSIWCChanged
	}
	if session.ExpectedClientID != "" {
		if current.GetCredential("client_id") != session.ExpectedClientID || current.GetCredential("subject") != session.ExpectedSubject {
			return errSIWCIdentity
		}
	} else if current.GetCredential("ext_agent_host_id") != "" {
		return errSIWCChanged
	}
	return nil
}

func (s *OpenAIOAuthService) exchange(ctx context.Context, session *openai.OAuthSession, input OpenAIExchangeCodeInput) (map[string]any, error) {
	if input.Error != "" || strings.TrimSpace(input.Code) == "" || session.Nonce == "" || (input.Issuer != "" && input.Issuer != openai.SIWCIssuer) {
		return nil, errSIWCSession
	}
	if session.Codex {
		return s.exchangeCodex(ctx, session, input)
	}
	issuedID := input.ClientID
	if session.ExpectedClientID != "" {
		if issuedID != "" && issuedID != session.ExpectedClientID {
			return nil, errSIWCIdentity
		}
		issuedID = session.ExpectedClientID
	}
	if !siwcClientID(issuedID) {
		return nil, errSIWCIdentity
	}
	if session.AccountID != 0 {
		current, err := s.refresh.accountRepo.GetByID(ctx, session.AccountID)
		if err != nil {
			return nil, err
		}
		if err := validateSIWCReauthBinding(session, current); err != nil {
			return nil, err
		}
	}
	// Interactive consent can take minutes. Never exchange a code through
	// a disabled proxy or a different endpoint under the same proxy ID.
	proxyURL, err := s.refresh.proxyURL(ctx, session.ProxyID)
	if err != nil {
		return nil, err
	}
	if session.ProxyURL != proxyURL {
		return nil, errSIWCChanged
	}
	token, err := s.refresh.client.ExchangeCode(ctx, session, input.Code, issuedID)
	if err != nil {
		return nil, errSIWCUpstream
	}
	return s.verifyEnrollment(ctx, token, session, issuedID, "")
}

func (s *OpenAIOAuthService) verifyEnrollment(ctx context.Context, token *openai.TokenResponse, session *openai.OAuthSession, issuedID, oldRefreshToken string) (map[string]any, error) {
	if token == nil || token.IDToken == "" {
		return nil, errSIWCIdentity
	}
	claims, err := s.refresh.client.VerifyIDToken(ctx, token.IDToken, issuedID, session.Nonce, session.ProxyURL)
	if errors.Is(err, openai.ErrSIWCOIDCUnavailable) {
		return nil, errSIWCVerification
	}
	if err != nil || claims == nil || claims.Subject == "" || (session.ExpectedSubject != "" && claims.Subject != session.ExpectedSubject) {
		return nil, errSIWCIdentity
	}
	creds := map[string]any{
		"client_id": issuedID, "ext_agent_host_id": session.ExtAgentHostID, "refresh_token": oldRefreshToken,
		"_token_version": session.ExpectedTokenVersion + 1,
	}
	applySIWCTokens(creds, token)
	if !validSIWCTokens(&Account{Credentials: creds}) {
		return nil, errSIWCUpstream
	}
	applySIWCClaims(creds, claims)
	return creds, nil
}

func (s *OpenAIOAuthService) consume(ctx context.Context, input OpenAIExchangeCodeInput, accountID int64, proxyID *int64) (*openai.OAuthSession, map[string]any, error) {
	if input.SessionID == "" {
		return nil, nil, errSIWCSession
	}
	if input.Code == "" && input.State == "" && input.ClientID == "" && input.Error == "" && input.Issuer == "" {
		session, creds, err := s.sessionStore.ClaimCallback(ctx, input.SessionID, accountID)
		if err != nil {
			return nil, nil, siwcSessionError(err)
		}
		if proxyID != nil && !sameProxyID(proxyID, session.ProxyID) {
			return nil, nil, errSIWCSession
		}
		return session, creds, nil
	}
	session, err := s.sessionStore.ConsumeByID(ctx, input.SessionID, input.State, accountID)
	if err != nil {
		return nil, nil, siwcSessionError(err)
	}
	if proxyID != nil && !sameProxyID(proxyID, session.ProxyID) {
		return nil, nil, errSIWCSession
	}
	creds, err := s.exchange(ctx, session, input)
	return session, creds, err
}

// CompleteNewAccount is only for a new registration. Callers must persist the
// returned credentials directly without exposing them in an API response.
func (s *OpenAIOAuthService) CompleteNewAccount(ctx context.Context, input OpenAIExchangeCodeInput, proxyID *int64) (map[string]any, *int64, error) {
	session, credentials, err := s.consume(ctx, input, 0, proxyID)
	if err != nil {
		return nil, nil, err
	}
	return credentials, session.ProxyID, nil
}

func (s *OpenAIOAuthService) CompleteReauth(ctx context.Context, accountID int64, input OpenAIExchangeCodeInput) (*Account, error) {
	if accountID <= 0 {
		return nil, errSIWCSession
	}
	session, credentials, err := s.consume(ctx, input, accountID, nil)
	if err != nil {
		return nil, err
	}
	if session.Codex {
		return nil, errSIWCSession
	}
	return s.refresh.withAccountLock(ctx, accountID, "", func(ctx context.Context, current *Account) (*Account, error) {
		if err := validateSIWCReauthBinding(session, current); err != nil {
			return nil, err
		}
		preserveCodex(current, credentials)
		return s.refresh.apply(ctx, current, credentials, map[string]any{"siwc_migration_state": "enrolled"})
	})
}

// ImportSIWCCredentials accepts only the two inputs required to refresh. All
// identity, permission, and expiration fields come from the live response.
func (s *OpenAIOAuthService) ImportSIWCCredentials(ctx context.Context, clientID, refreshToken string, proxyID *int64) (map[string]any, error) {
	if !siwcClientID(clientID) || strings.TrimSpace(refreshToken) == "" {
		return nil, infraerrors.BadRequest("SIWC_IMPORT_INVALID", "An issued client_id and refresh_token are required")
	}
	proxyURL, err := s.refresh.proxyURL(ctx, proxyID)
	if err != nil {
		return nil, err
	}
	hostID, err := s.settings.GetOpenAISIWCHostID(ctx)
	if err != nil {
		return nil, err
	}
	var credentials map[string]any
	err = s.refresh.withLock(ctx, "openai:import:"+clientID, func(ctx context.Context) error {
		token, err := s.refresh.client.RefreshToken(ctx, clientID, refreshToken, proxyURL)
		if err != nil {
			return errSIWCUpstream
		}
		session := &openai.OAuthSession{ExtAgentHostID: hostID, ProxyURL: proxyURL}
		credentials, err = s.verifyEnrollment(ctx, token, session, clientID, refreshToken)
		return err
	})
	return credentials, err
}

func (s *OpenAIOAuthService) RevokeAccountTokens(ctx context.Context, account *Account, forget bool) error {
	if account == nil || account.ID <= 0 {
		return ErrAccountNotFound
	}
	permission := ""
	if forget {
		permission = "accounts.delete"
	}
	_, err := s.refresh.withAccountLock(ctx, account.ID, permission, func(ctx context.Context, current *Account) (*Account, error) {
		if current.Platform != PlatformOpenAI || current.Type != AccountTypeOAuth || current.GetCredential("ext_agent_host_id") == "" {
			return nil, ErrSIWCNotReady
		}
		var extra map[string]any
		if forget {
			extra = map[string]any{"siwc_migration_state": "unregistered"}
		}
		// Stop routing and invalidate the token cache even when remote
		// revocation times out or the original proxy is unavailable.
		updated, err := s.refresh.apply(ctx, current, clearedSIWCCredentials(current, forget), extra)
		if err != nil {
			return nil, err
		}
		token, hint := current.GetCredential("refresh_token"), "refresh_token"
		if token == "" {
			token, hint = current.GetCredential("access_token"), "access_token"
		}
		if token == "" {
			return updated, nil
		}
		proxyURL, err := s.refresh.proxyURL(ctx, current.ProxyID)
		if err == nil {
			for attempt := range 4 {
				if attempt > 0 && waitOAuthRetry(ctx, 500*time.Millisecond<<(attempt-1)) != nil {
					break
				}
				err = s.refresh.client.RevokeToken(ctx, current.GetCredential("client_id"), token, hint, proxyURL)
				if err == nil {
					return updated, nil
				}
				var oauthErr *openai.OAuthError
				if errors.As(err, &oauthErr) && oauthErr.Status < 500 {
					break
				}
			}
		}
		return updated, infraerrors.New(http.StatusBadGateway, "SIWC_REVOCATION_UNCONFIRMED", "Signed out locally. Remote revocation could not be confirmed in ChatGPT.")
	})
	return err
}
