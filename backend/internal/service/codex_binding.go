package service

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

var (
	errCodexIdentity    = infraerrors.BadRequest("CODEX_IDENTITY_MISMATCH", "Choose the same verified ChatGPT account and workspace.")
	errCodexLogin       = infraerrors.BadRequest("CODEX_LOGIN_REQUIRED", "Connect Codex to this account again.")
	errCodexUnavailable = infraerrors.New(502, "CODEX_UNAVAILABLE", "Could not reach or verify Codex.")
)

type codexRepository interface {
	UpdateCodexBinding(context.Context, *Account, map[string]any, bool) (bool, error)
	SaveCodexPlan(context.Context, int64, int64, map[string]any) (bool, error)
}
type codexRefresher interface {
	RefreshCodex(context.Context, string, string) (*openai.TokenResponse, error)
}

func preserveCodex(a *Account, creds map[string]any) {
	for _, k := range []string{"codex_oauth", "codex_state", "codex_version"} {
		if v, ok := a.Credentials[k]; ok {
			creds[k] = v
		}
	}
}

func (a *Account) codexGrant() *Account {
	grant, _ := a.Credentials["codex_oauth"].(map[string]any)
	return &Account{Credentials: grant}
}

func (a *Account) QuotaSnapshot() map[string]any {
	if a.GetCredential("codex_state") == "" {
		return a.Extra
	}
	plan, _ := a.Extra["codex_plan"].(map[string]any)
	return plan
}

// GenerateCodexAuthURL starts a standalone Codex OAuth login session for
// creating an account without Sign in with ChatGPT (e.g. team workspaces that
// disallow SIWC).
func (s *OpenAIOAuthService) GenerateCodexAuthURL(ctx context.Context, proxyID *int64) (*OpenAIAuthURLResult, error) {
	proxy, err := s.refresh.proxyURL(ctx, proxyID)
	if err != nil {
		return nil, err
	}
	session := &openai.OAuthSession{
		Codex: true, State: "codex." + openai.GenerateState(), Nonce: openai.GenerateState(), CodeVerifier: openai.GenerateCodeVerifier(),
		ClientID: openai.CodexClientID, ProxyID: proxyID, ProxyURL: proxy, CreatedAt: time.Now(), RedirectURI: "http://localhost:1455/auth/callback",
	}
	q := url.Values{"client_id": {session.ClientID}, "response_type": {"code"}, "scope": {"openid profile email offline_access"},
		"state": {session.State}, "nonce": {session.Nonce}, "redirect_uri": {session.RedirectURI},
		"code_challenge": {openai.GenerateCodeChallenge(session.CodeVerifier)}, "code_challenge_method": {"S256"},
		"id_token_add_organizations": {"true"}, "codex_cli_simplified_flow": {"true"}}
	session.AdminUserID = openai.SessionAdmin(ctx)
	session.AuthURL = openai.SIWCIssuer + "/oauth/authorize?" + q.Encode()
	sid, err := s.sessionStore.Create(ctx, session)
	if err != nil {
		return nil, siwcSessionError(err)
	}
	return &OpenAIAuthURLResult{AuthURL: session.AuthURL, RemoteBrowserEnabled: s.remoteBrowserEnabled, SessionID: sid, RedirectURI: session.RedirectURI,
		LocalCallbackEnabled: s.config.LocalCallbackEnable && s.config.LocalCallbackPort == 1455}, nil
}

func codexBindable(a *Account) bool {
	return siwcReady(a) || (siwcAccount(a) && a.Status == StatusActive && a.GetCredential("siwc_state") == "codex_only")
}

func (s *OpenAIOAuthService) StartCodex(ctx context.Context, id int64) (*OpenAIAuthURLResult, error) {
	a, err := s.refresh.accountRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !codexBindable(a) || a.ID != id {
		return nil, errSIWCChanged
	}
	proxy, err := s.refresh.proxyURL(ctx, a.ProxyID)
	if err != nil {
		return nil, err
	}
	session := &openai.OAuthSession{
		Codex: true, State: "codex." + openai.GenerateState(), Nonce: openai.GenerateState(), CodeVerifier: openai.GenerateCodeVerifier(),
		AccountID: id, ExpectedSubject: a.GetCredential("subject"), ExpectedClientID: a.GetCredential("client_id"),
		ExpectedTokenVersion: a.GetCredentialAsInt64("_token_version"), ExpectedCodexVersion: a.GetCredentialAsInt64("codex_version"),
		ClientID: openai.CodexClientID, ProxyID: a.ProxyID, ProxyURL: proxy, CreatedAt: time.Now(), RedirectURI: "http://localhost:1455/auth/callback",
	}
	q := url.Values{"client_id": {session.ClientID}, "response_type": {"code"}, "scope": {"openid profile email offline_access"},
		"state": {session.State}, "nonce": {session.Nonce}, "redirect_uri": {session.RedirectURI},
		"code_challenge": {openai.GenerateCodeChallenge(session.CodeVerifier)}, "code_challenge_method": {"S256"},
		"id_token_add_organizations": {"true"}, "codex_cli_simplified_flow": {"true"}}
	session.AdminUserID = openai.SessionAdmin(ctx)
	session.AuthURL = openai.SIWCIssuer + "/oauth/authorize?" + q.Encode()
	sid, err := s.sessionStore.Create(ctx, session)
	if err != nil {
		return nil, siwcSessionError(err)
	}
	return &OpenAIAuthURLResult{AuthURL: session.AuthURL, RemoteBrowserEnabled: s.remoteBrowserEnabled, SessionID: sid, RedirectURI: session.RedirectURI,
		LocalCallbackEnabled: s.config.LocalCallbackEnable && s.config.LocalCallbackPort == 1455}, nil
}

func validateCodexBinding(session *openai.OAuthSession, a *Account) error {
	if !session.Codex || !codexBindable(a) || session.ExpectedCodexVersion != a.GetCredentialAsInt64("codex_version") {
		return errSIWCChanged
	}
	return validateSIWCReauthBinding(session, a)
}

func (s *OpenAIOAuthService) exchangeCodex(ctx context.Context, session *openai.OAuthSession, input OpenAIExchangeCodeInput) (map[string]any, error) {
	if session.ClientID != openai.CodexClientID || input.ClientID != "" && input.ClientID != session.ClientID {
		return nil, errSIWCSession
	}
	if session.AccountID == 0 {
		proxy, err := s.refresh.proxyURL(ctx, session.ProxyID)
		if err != nil || proxy != session.ProxyURL {
			return nil, errSIWCChanged
		}
		tok, err := s.refresh.client.ExchangeCode(ctx, session, input.Code, session.ClientID)
		if err != nil || tok == nil {
			return nil, errCodexUnavailable
		}
		c, err := s.refresh.client.VerifyIDToken(ctx, tok.IDToken, session.ClientID, session.Nonce, proxy)
		if err != nil || c == nil || c.Subject == "" || c.Auth.AccountID == "" {
			return nil, errCodexIdentity
		}
		grant, err := codexCredentials(tok, c.Subject, c.Auth.AccountID, "")
		if err != nil {
			return nil, err
		}
		creds := map[string]any{
			"client_id":      openai.CodexClientID,
			"subject":        c.Subject,
			"email":          c.Email,
			"email_verified": c.EmailVerified,
			"name":           c.Name,
			"siwc_workspace": c.Auth.AccountID,
			"siwc_state":     "codex_only",
			"codex_state":    "ready",
			"codex_oauth":    grant,
			"codex_version":  int64(1),
		}
		return creds, nil
	}
	a, err := s.refresh.accountRepo.GetByID(ctx, session.AccountID)
	if err != nil {
		return nil, err
	}
	if err := validateCodexBinding(session, a); err != nil {
		return nil, err
	}
	proxy, err := s.refresh.proxyURL(ctx, a.ProxyID)
	if err != nil || proxy != session.ProxyURL {
		return nil, errSIWCChanged
	}
	tok, err := s.refresh.client.ExchangeCode(ctx, session, input.Code, session.ClientID)
	if err != nil || tok == nil {
		return nil, errCodexUnavailable
	}
	c, err := s.refresh.client.VerifyIDToken(ctx, tok.IDToken, session.ClientID, session.Nonce, proxy)
	if err != nil || c == nil || c.Subject == "" || c.Auth.AccountID == "" {
		return nil, errCodexIdentity
	}
	// OAuth clients can receive pairwise subjects. For that case require a
	// verified email from both signed ID tokens, including pre-upgrade rows.
	if c.Email != "" && a.GetCredential("email") != "" && !strings.EqualFold(c.Email, a.GetCredential("email")) {
		return nil, errCodexIdentity
	}
	if c.Subject != a.GetCredential("subject") {
		verified := a.Credentials["email_verified"] == true
		if _, known := a.Credentials["email_verified"]; !known {
			primary, err := s.refresh.client.VerifyIDToken(ctx, a.GetCredential("id_token"), session.ExpectedClientID, "", proxy)
			verified = err == nil && primary != nil && primary.Subject == session.ExpectedSubject && primary.EmailVerified && primary.Email == a.GetCredential("email")
		}
		if !verified || !c.EmailVerified || c.Email == "" || !strings.EqualFold(c.Email, a.GetCredential("email")) {
			return nil, errCodexIdentity
		}
	}
	old := a.codexGrant()
	if old.GetCredential("subject") != "" && old.GetCredential("subject") != c.Subject {
		return nil, errCodexIdentity
	}
	for _, workspace := range []string{a.GetCredential("siwc_workspace"), old.GetCredential("workspace")} {
		if workspace != "" && workspace != c.Auth.AccountID {
			return nil, errCodexIdentity
		}
	}
	return codexCredentials(tok, c.Subject, c.Auth.AccountID, "")
}

func codexCredentials(token *openai.TokenResponse, subject, workspace, previous string) (map[string]any, error) {
	grant := map[string]any{"subject": subject, "workspace": workspace, "refresh_token": previous}
	applySIWCTokens(grant, token)
	delete(grant, "id_token")
	if !validSIWCTokens(&Account{Credentials: grant}) || workspace == "" || subject == "" {
		return nil, errCodexUnavailable
	}
	return grant, nil
}

func (api *OAuthRefreshAPI) saveCodex(ctx context.Context, a *Account, state string, grant map[string]any, clear bool) (*Account, error) {
	repo, ok := api.accountRepo.(codexRepository)
	if !ok {
		return nil, errCodexUnavailable
	}
	patch := map[string]any{}
	if state != "" {
		patch["codex_state"] = state
		patch["codex_oauth"] = grant
	}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshPersistTimeout)
	defer cancel()
	applied, err := repo.UpdateCodexBinding(save, a, patch, clear)
	if err != nil {
		return nil, err
	}
	if !applied {
		return nil, errSIWCChanged
	}
	return api.accountRepo.GetByID(save, a.ID)
}

func (s *OpenAIOAuthService) CompleteCodex(ctx context.Context, id int64, input OpenAIExchangeCodeInput) (*Account, error) {
	if id <= 0 {
		return nil, errSIWCSession
	}
	session, grant, err := s.consume(ctx, input, id, nil)
	if err != nil {
		return nil, err
	}
	return s.refresh.withAccountLock(ctx, id, "", func(ctx context.Context, a *Account) (*Account, error) {
		if err := validateCodexBinding(session, a); err != nil {
			return nil, err
		}
		return s.refresh.saveCodex(ctx, a, "ready", grant, true)
	})
}

// Disconnect deletes only the local secondary grant. The primary registration,
// access token, status, and the administrator's pause state remain untouched.
func (s *OpenAIOAuthService) DisconnectCodex(ctx context.Context, id int64) (*Account, error) {
	return s.refresh.withAccountLock(ctx, id, "", func(ctx context.Context, a *Account) (*Account, error) {
		return s.refresh.saveCodex(ctx, a, "", nil, true)
	})
}

func (api *OAuthRefreshAPI) codexAccess(ctx context.Context, id int64, rejected string) (*Account, error) {
	return api.codexAccessWithOptions(ctx, id, rejected, false)
}

func (api *OAuthRefreshAPI) codexAccessWithOptions(ctx context.Context, id int64, rejected string, force bool) (*Account, error) {
	a, err := api.accountRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !usableCodex(a, id) {
		return nil, errCodexLogin
	}
	if grant := a.codexGrant(); !force && grant.GetCredential("access_token") != rejected && !siwcRefreshDue(grant, siwcRefreshSkew) {
		return a, nil
	}
	return api.withAccountLock(ctx, id, "", func(ctx context.Context, a *Account) (*Account, error) {
		if !usableCodex(a, id) {
			return nil, errCodexLogin
		}
		grant := a.codexGrant()
		if !force && grant.GetCredential("access_token") != rejected && !siwcRefreshDue(grant, siwcRefreshSkew) {
			return a, nil
		}
		proxy, err := api.proxyURL(ctx, a.ProxyID)
		if err != nil {
			return nil, err
		}
		client, ok := api.client.(codexRefresher)
		if !ok {
			return nil, errCodexUnavailable
		}
		old := grant.GetCredential("refresh_token")
		token, err := client.RefreshCodex(ctx, old, proxy)
		subject, workspace := grant.GetCredential("subject"), grant.GetCredential("workspace")
		invalidate := func() (*Account, error) {
			_, saveErr := api.saveCodex(ctx, a, "reauth_required", map[string]any{"subject": subject, "workspace": workspace}, false)
			if saveErr != nil {
				return nil, saveErr
			}
			return nil, errCodexLogin
		}
		if err != nil || token == nil {
			var oauth *openai.OAuthError
			if errors.As(err, &oauth) && (openai.SIWCTerminalRefreshErrors[oauth.Code] || oauth.Code == "invalid_client") {
				return invalidate()
			}
			return nil, errCodexUnavailable
		}
		if token.IDToken != "" {
			verify, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			c, err := api.client.VerifyIDToken(verify, token.IDToken, openai.CodexClientID, "", proxy)
			if err != nil || c == nil || c.Subject != subject || c.Auth.AccountID != workspace {
				return invalidate()
			}
		}
		updated, err := codexCredentials(token, subject, workspace, old)
		if err != nil {
			return invalidate()
		}
		return api.saveCodex(ctx, a, "ready", updated, false)
	})
}

func usableCodex(a *Account, id int64) bool {
	if a == nil || a.ID != id || a.GetCredential("codex_state") != "ready" || !codexBindable(a) {
		return false
	}
	g := a.codexGrant()
	return g.GetCredential("subject") != "" && g.GetCredential("workspace") != "" && g.GetCredential("refresh_token") != "" &&
		(a.GetCredential("siwc_workspace") == "" || a.GetCredential("siwc_workspace") == g.GetCredential("workspace"))
}
