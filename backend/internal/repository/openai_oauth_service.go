package repository

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httpclient"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type openaiOAuthService struct {
	oidc   openai.SIWCOIDC
	client func(string) (*http.Client, error)
}

func NewOpenAIOAuthClient() service.OpenAIOAuthClient {
	return &openaiOAuthService{client: func(proxyURL string) (*http.Client, error) {
		shared, err := httpclient.GetClient(httpclient.Options{ProxyURL: proxyURL, Timeout: 15 * time.Second})
		if err != nil {
			return nil, openai.ErrSIWCOIDCUnavailable
		}
		// A 307/308 redirect must never forward an authorization grant or token.
		client := *shared
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		return &client, nil
	}}
}

func (s *openaiOAuthService) ExchangeCode(ctx context.Context, session *openai.OAuthSession, code, issuedClientID string) (*openai.TokenResponse, error) {
	if session.Codex {
		if issuedClientID != openai.CodexClientID {
			return nil, openai.ErrSIWCInvalidIdentity
		}
		return s.token(ctx, session.ProxyURL, url.Values{"grant_type": {"authorization_code"}, "client_id": {issuedClientID}, "code": {code}, "code_verifier": {session.CodeVerifier}, "redirect_uri": {session.RedirectURI}})
	}
	return s.token(ctx, session.ProxyURL, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {issuedClientID}, "code": {code},
		"code_verifier": {session.CodeVerifier}, "redirect_uri": {session.RedirectURI},
		"resource": {openai.SIWCAPIBaseURL},
	})
}

func (s *openaiOAuthService) RefreshCodex(ctx context.Context, refreshToken, proxyURL string) (*openai.TokenResponse, error) {
	return s.token(ctx, proxyURL, url.Values{"grant_type": {"refresh_token"}, "client_id": {openai.CodexClientID}, "refresh_token": {refreshToken}})
}

func (s *openaiOAuthService) RefreshToken(ctx context.Context, clientID, refreshToken, proxyURL string) (*openai.TokenResponse, error) {
	// Omit scope on refresh; the authorization server retains the original grant.
	return s.token(ctx, proxyURL, url.Values{
		"grant_type": {"refresh_token"}, "client_id": {clientID}, "refresh_token": {refreshToken},
		"resource": {openai.SIWCAPIBaseURL},
	})
}

func (s *openaiOAuthService) token(ctx context.Context, proxyURL string, form url.Values) (*openai.TokenResponse, error) {
	client, err := s.client(proxyURL)
	if err != nil {
		return nil, err
	}
	endpoint := openai.SIWCIssuer + "/oauth/token"
	if form.Get("client_id") != openai.CodexClientID || form.Get("resource") != "" {
		meta, err := s.oidc.Discover(ctx, client)
		if err != nil {
			return nil, err
		}
		endpoint = meta.TokenEndpoint
	}
	raw, err := postOAuthForm(ctx, client, endpoint, form)
	if err != nil {
		return nil, err
	}
	var token openai.TokenResponse
	if json.Unmarshal(raw, &token) != nil {
		return nil, errors.New("invalid OpenAI token response")
	}
	return &token, nil
}

func (s *openaiOAuthService) VerifyIDToken(ctx context.Context, idToken, issuedClientID, nonce, proxyURL string) (*openai.SIWCClaims, error) {
	client, err := s.client(proxyURL)
	if err != nil {
		return nil, err
	}
	return s.oidc.Verify(ctx, client, idToken, issuedClientID, nonce)
}

func (s *openaiOAuthService) RevokeToken(ctx context.Context, clientID, token, hint, proxyURL string) error {
	client, err := s.client(proxyURL)
	if err != nil {
		return err
	}
	meta, err := s.oidc.Discover(ctx, client)
	if err != nil {
		return err
	}
	if meta.RevocationEndpoint == "" {
		return openai.ErrSIWCOIDCUnavailable
	}
	_, err = postOAuthForm(ctx, client, meta.RevocationEndpoint, url.Values{
		"client_id": {clientID}, "token": {token}, "token_type_hint": {hint},
	})
	return err
}

func postOAuthForm(ctx context.Context, client *http.Client, endpoint string, form url.Values) ([]byte, error) {
	if id := form.Get("client_id"); id == "" || id == openai.SIWCDynamicClient {
		return nil, errors.New("an issued OpenAI client ID is required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("OpenAI OAuth request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	const maxBody = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return nil, errors.New("invalid OpenAI OAuth response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &openai.OAuthError{Status: resp.StatusCode, Code: oauthFailureCode(body)}
	}
	return body, nil
}

func oauthFailureCode(raw []byte) string {
	// Accept both OAuth's {"error":"..."} and OpenAI's {"error":{"code":"..."}}.
	var response struct{ Error json.RawMessage }
	var code string
	if json.Unmarshal(raw, &response) == nil && json.Unmarshal(response.Error, &code) != nil {
		var nested struct{ Code string }
		if json.Unmarshal(response.Error, &nested) == nil {
			code = nested.Code
		}
	}
	if openai.SIWCTerminalRefreshErrors[code] || code == "invalid_client" || code == "access_denied" {
		return code
	}
	return "oauth_request_failed"
}
