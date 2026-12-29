package openai

import (
	"net/url"
	"slices"
	"strings"
)

const (
	SIWCIssuer        = "https://auth.openai.com"
	SIWCAPIBaseURL    = "https://api.openai.com/v1"
	SIWCDynamicClient = "dynamic_agent_client"
	SIWCDirectScope   = "chatgpt.tokens.use.direct"
	SIWCScopes        = "openid profile email offline_access resource.invoke " + SIWCDirectScope

	SIWCStateReady           = "ready"
	SIWCStateVerifying       = "verifying"
	SIWCStateConsentRequired = "consent_required"
	SIWCStateReauthRequired  = "reauth_required"
)

var SIWCTerminalRefreshErrors = map[string]bool{
	"invalid_grant":             true,
	"invalid_refresh_token":     true,
	"token_expired":             true,
	"refresh_token_expired":     true,
	"refresh_token_invalidated": true,
	"refresh_token_reused":      true,
}

func HasDirectScope(scope string) bool {
	return slices.Contains(strings.Fields(scope), SIWCDirectScope)
}

func (s *OAuthSession) AuthorizationURL(agentNameHint, loginHint string) string {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {s.ClientID},
		"ext_agent_host_id":     {s.ExtAgentHostID},
		"redirect_uri":          {s.RedirectURI},
		"scope":                 {SIWCScopes},
		"resource":              {SIWCAPIBaseURL},
		"state":                 {s.State},
		"nonce":                 {s.Nonce},
		"code_challenge":        {GenerateCodeChallenge(s.CodeVerifier)},
		"code_challenge_method": {"S256"},
	}
	if s.ClientID == SIWCDynamicClient {
		q.Set("agent_name_hint", agentNameHint)
	} else if loginHint != "" {
		// Keep the ID token server-side; only provide the saved email hint.
		q.Set("login_hint", loginHint)
	}
	if s.Consent {
		q.Set("prompt", "consent")
	}
	return SIWCIssuer + "/api/accounts/authorize?" + q.Encode()
}

type TokenResponse struct {
	AccessToken       string  `json:"access_token"`
	IDToken           string  `json:"id_token"`
	TokenType         string  `json:"token_type"`
	RefreshToken      string  `json:"refresh_token"`
	Scope             *string `json:"scope"`
	ExpiresIn         int64   `json:"expires_in"`
	ExpiresAt         int64   `json:"expires_at"`
	EarliestRefreshAt float64 `json:"earliest_refresh_at"`
}

// OAuthError only carries a normalized, non-secret error code. Never log a
// provider response body, which can include codes or credential fragments.
type OAuthError struct {
	Status int
	Code   string
}

func (e *OAuthError) Error() string { return "OpenAI OAuth: " + e.Code }
