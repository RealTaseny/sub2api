package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/testutil/siwc"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func siwcRequest(handler gin.HandlerFunc, id, raw string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: id}}
	handler(c)
	return rec
}

func TestSIWCRejectsInjectedCredentialFieldsBeforeAccountWrites(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accounts := new(AccountHandler)
	oauth := new(OpenAIOAuthHandler)
	for _, key := range []string{"access_token", "id_token", "siwc_state", "subject", "scope", "nonce", "ext_agent_host_id", "_token_version", "expires_in", "client_id", "refresh_token", "email", "api_key"} {
		t.Run(key, func(t *testing.T) {
			field := fmt.Sprintf(`%q:"browser-secret"`, key)
			for _, handler := range []gin.HandlerFunc{accounts.Create, accounts.Update, accounts.BulkUpdate} {
				for _, body := range []string{
					"{" + field + "}", `{"credentials":{` + field + "}}", `{"extra":{` + field + "}}",
				} {
					rec := siwcRequest(handler, "42", body)
					require.Equal(t, http.StatusBadRequest, rec.Code)
					require.NotContains(t, rec.Body.String(), "browser-secret")
				}
			}
			for _, handler := range []gin.HandlerFunc{oauth.CreateAccountFromOAuth, oauth.ImportSIWCCredentials, oauth.CompleteReauth, oauth.GenerateAuthURL, oauth.SessionStatus, oauth.RefreshAccountToken, oauth.RevokeAccountTokens} {
				rec := siwcRequest(handler, "42", `{"credentials":{`+field+"}}")
				require.Equal(t, http.StatusBadRequest, rec.Code)
				require.NotContains(t, rec.Body.String(), "browser-secret")
			}
		})
	}
	for _, body := range []string{
		`{"model_mapping":{"alias":{"access_token":"browser-secret"}}}`,
		`{"session_id":"one"}{"access_token":"browser-secret"}`,
		`{"session_id":"one","id_token":"browser-secret"}`,
		`{"session_id":"one","concurrency":-1}`,
	} {
		rec := siwcRequest(oauth.CreateAccountFromOAuth, "", body)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.NotContains(t, rec.Body.String(), "browser-secret")
	}
}

type siwcAdminRecorder struct {
	service.AdminService
	created *service.CreateAccountInput
}

func (a *siwcAdminRecorder) ListProxies(context.Context, int, int, string, string, string, string, string) ([]service.Proxy, int64, error) {
	return nil, 0, nil
}

func (a *siwcAdminRecorder) CreateAccount(_ context.Context, input *service.CreateAccountInput) (*service.Account, error) {
	a.created = input
	return &service.Account{ID: 42, Name: input.Name, Credentials: input.Credentials, Platform: input.Platform, Type: input.Type}, nil
}

type siwcHandlerIssuer struct {
	service.OpenAIOAuthClient
	rotations     int
	expectedNonce string
}

func (s *siwcHandlerIssuer) RefreshToken(context.Context, string, string, string) (*openai.TokenResponse, error) {
	s.rotations++
	scope := openai.SIWCScopes
	return &openai.TokenResponse{AccessToken: "server-at", IDToken: "server-id", RefreshToken: "server-rt", ExpiresIn: 3600, Scope: &scope}, nil
}
func (s *siwcHandlerIssuer) VerifyIDToken(_ context.Context, raw, clientID, nonce, _ string) (*openai.SIWCClaims, error) {
	if raw != "server-id" || clientID != "issued" || nonce != s.expectedNonce {
		return nil, openai.ErrSIWCInvalidIdentity
	}
	return &openai.SIWCClaims{RegisteredClaims: jwt.RegisteredClaims{Subject: "verified-subject"}, Email: "person@example.invalid"}, nil
}

func TestSIWCImportAndSettingsRoundTrip(t *testing.T) {
	host := uuid.New().URN()
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{service.SettingKeyOpenAISIWCHostID: host})
	ctx := t.Context()
	require.False(t, h.settingService.GetOpenAISiwcStrict(ctx))
	rec := doUpdateSettings(t, h, map[string]any{"openai_siwc_strict": true, "openai_siwc_agent_name_hint": "  Project  "}, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "true", repo.lastUpdates[service.SettingKeyOpenAISiwcStrict])
	require.Equal(t, "Project", repo.lastUpdates[service.SettingKeyOpenAISiwcAgentNameHint])
	require.True(t, h.settingService.GetOpenAISiwcStrict(ctx))
	require.Equal(t, "Project", h.settingService.GetOpenAISiwcAgentNameHint(ctx))
	require.NotContains(t, rec.Body.String(), host)
	for _, w := range []*httptest.ResponseRecorder{rec, siwcRequest(h.GetSettings, "", "")} {
		var result struct {
			Data map[string]any `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		require.Equal(t, true, result.Data["openai_siwc_strict"])
		require.Equal(t, "Project", result.Data["openai_siwc_agent_name_hint"])
		require.NotContains(t, result.Data, service.SettingKeyOpenAISIWCHostID)
	}
	rec = doUpdateSettings(t, h, map[string]any{"site_name": "Renamed"}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.True(t, h.settingService.GetOpenAISiwcStrict(ctx))
	require.Equal(t, "Project", h.settingService.GetOpenAISiwcAgentNameHint(ctx))
	cfg := new(config.Config)
	cfg.OpenAI.SIWC.LocalCallbackPort = 1455
	issuer := new(siwcHandlerIssuer)
	refresh := service.NewOAuthRefreshAPI(nil, nil, nil, issuer, cfg)
	oauth := service.ProvideOpenAIOAuthService(refresh, h.settingService, cfg, siwc.NewSessionStore(t))
	admin := new(siwcAdminRecorder)
	handler := NewOpenAIOAuthHandler(oauth, admin, refresh, nil)
	rec = siwcRequest(handler.GenerateAuthURL, "", "{}")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	var session struct {
		Data service.OpenAIAuthURLResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &session))
	login, err := url.Parse(session.Data.AuthURL)
	require.NoError(t, err)
	require.Equal(t, "Project", login.Query().Get("agent_name_hint"))
	require.Equal(t, host, login.Query().Get("ext_agent_host_id"))

	rec = siwcRequest(handler.ImportSIWCCredentials, "", `{"client_id":"issued","refresh_token":"source-rt","model_mapping":{"alias":"gpt-5.4"},"name":"Registered","concurrency":2}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, 1, issuer.rotations)
	require.NotNil(t, admin.created)
	require.Equal(t, 2, admin.created.Concurrency)
	require.Equal(t, "verified-subject", admin.created.Credentials["subject"])
	require.Equal(t, host, admin.created.Credentials["ext_agent_host_id"])
	require.Equal(t, "server-rt", admin.created.Credentials["refresh_token"])
	require.Equal(t, "ready", admin.created.Credentials["siwc_state"])
	require.Greater(t, admin.created.Credentials["expires_at"], time.Now().Unix())
	require.Contains(t, rec.Body.String(), "gpt-5.4")
	for _, secret := range []string{"server-at", "server-rt", "server-id", "source-rt", "verified-subject", host} {
		require.NotContains(t, rec.Body.String(), secret)
	}

	backup := DataAccount{
		Name: "backup", Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{
			"client_id": "issued", "refresh_token": "source-rt", "access_token": "forged-access", "id_token": "old-id",
			"subject": "source-subject", "email": "invalid@example.invalid", "scope": "forged-scope", "siwc_state": "verifying",
			"ext_agent_host_id": "source-host", "_token_version": 99, "model_mapping": map[string]any{"alias": "gpt-5.4"},
		},
	}
	accountHandler := &AccountHandler{adminService: admin, openaiOAuthService: oauth}
	admin.created = nil
	imported, err := accountHandler.importData(ctx, DataImportRequest{Data: DataPayload{Accounts: []DataAccount{backup}}})
	require.NoError(t, err)
	require.Equal(t, 1, imported.AccountCreated)
	require.Empty(t, imported.Errors)
	require.Equal(t, 2, issuer.rotations)
	require.NotNil(t, admin.created)
	for key, want := range map[string]any{
		"client_id": "issued", "access_token": "server-at", "id_token": "server-id", "refresh_token": "server-rt",
		"ext_agent_host_id": host, "subject": "verified-subject", "email": "person@example.invalid",
		"scope": openai.SIWCScopes, "siwc_state": "ready", "_token_version": int64(1), "model_mapping": backup.Credentials["model_mapping"],
	} {
		require.Equal(t, want, admin.created.Credentials[key], key)
	}
}
