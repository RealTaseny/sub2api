package admin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type OpenAIOAuthHandler struct {
	oauth    *service.OpenAIOAuthService
	admin    service.AdminService
	refresh  *service.OAuthRefreshAPI
	browsers *service.RemoteBrowserService
}

func NewOpenAIOAuthHandler(oauth *service.OpenAIOAuthService, admin service.AdminService, refresh *service.OAuthRefreshAPI, browsers *service.RemoteBrowserService) *OpenAIOAuthHandler {
	return &OpenAIOAuthHandler{oauth: oauth, admin: admin, refresh: refresh, browsers: browsers}
}

// SIWC endpoints accept only explicitly declared inputs. In particular, an
// OAuth callback must not be supplemented with browser-provided credentials.
func bindSIWC(c *gin.Context, result any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(result); err != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		response.BadRequest(c, "Invalid Sign in with ChatGPT request")
		return false
	}
	return true
}

func siwcAccountID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return 0, false
	}
	return id, true
}

func (h *OpenAIOAuthHandler) GenerateAuthURL(c *gin.Context) {
	var input struct {
		ProxyID   *int64 `json:"proxy_id"`
		AccountID int64  `json:"account_id"`
		Consent   bool   `json:"consent"`
		Codex     bool   `json:"codex"`
	}
	if c.Request.ContentLength != 0 && !bindSIWC(c, &input) {
		return
	}
	if input.AccountID < 0 || (input.ProxyID != nil && *input.ProxyID <= 0) {
		response.BadRequest(c, "Invalid account or proxy ID")
		return
	}
	if input.Codex && input.AccountID != 0 {
		response.BadRequest(c, "Use codex/start to link Codex to an existing account")
		return
	}
	var (
		result *service.OpenAIAuthURLResult
		err    error
	)
	if input.Codex {
		result, err = h.oauth.GenerateCodexAuthURL(c.Request.Context(), input.ProxyID)
	} else {
		result, err = h.oauth.GenerateAuthURL(c.Request.Context(), input.ProxyID, input.AccountID, input.Consent)
	}
	if !response.ErrorFrom(c, err) {
		c.Header("Cache-Control", "no-store")
		response.Success(c, result)
	}
}

func (h *OpenAIOAuthHandler) SessionStatus(c *gin.Context) {
	var input struct {
		SessionID string `json:"session_id"`
	}
	if !bindSIWC(c, &input) {
		return
	}
	c.Header("Cache-Control", "no-store")
	status, err := h.oauth.SessionStatus(c.Request.Context(), input.SessionID)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"status": status})
	}
}

type siwcAccountMetadata struct {
	Name               string         `json:"name"`
	Notes              *string        `json:"notes"`
	ProxyID            *int64         `json:"proxy_id"`
	GroupIDs           []int64        `json:"group_ids"`
	Concurrency        int            `json:"concurrency"`
	Priority           int            `json:"priority"`
	RateMultiplier     *float64       `json:"rate_multiplier"`
	LoadFactor         *int           `json:"load_factor"`
	ExpiresAt          *int64         `json:"expires_at"`
	AutoPauseOnExpired *bool          `json:"auto_pause_on_expired"`
	ModelMapping       map[string]any `json:"model_mapping"`
}

func (h *OpenAIOAuthHandler) validateMetadata(c *gin.Context, input *siwcAccountMetadata) bool {
	// Validate before consuming a one-time grant, especially on import where
	// the remote server can immediately rotate the supplied refresh token.
	if utf8.RuneCountInString(input.Name) > 100 || input.Concurrency < 0 || input.Priority < 0 ||
		(input.ProxyID != nil && *input.ProxyID <= 0) || (input.RateMultiplier != nil && *input.RateMultiplier < 0) ||
		(input.LoadFactor != nil && (*input.LoadFactor < 0 || *input.LoadFactor > 10000)) {
		response.BadRequest(c, "Invalid account metadata")
		return false
	}
	if input.ModelMapping != nil && response.ErrorFrom(c, service.ValidateSIWCMetadata(map[string]any{"model_mapping": input.ModelMapping}, nil)) {
		return false
	}
	return len(input.GroupIDs) == 0 || !response.ErrorFrom(c, h.admin.ValidateAccountGroupBindings(c.Request.Context(), input.GroupIDs))
}

func (h *OpenAIOAuthHandler) create(c *gin.Context, metadata siwcAccountMetadata, credentials map[string]any, oauthID string) {
	name := strings.TrimSpace(metadata.Name)
	if name == "" {
		for _, key := range []string{"email", "name", "subject"} {
			value, _ := credentials[key].(string)
			if name = strings.TrimSpace(value); name != "" {
				runes := []rune(name)
				name = string(runes[:min(len(runes), 100)])
				break
			}
		}
	}
	if metadata.ModelMapping != nil {
		credentials["model_mapping"] = metadata.ModelMapping
	}
	account, err := h.admin.CreateAccount(c.Request.Context(), &service.CreateAccountInput{
		Name: name, Notes: metadata.Notes, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Credentials: credentials, ProxyID: metadata.ProxyID, GroupIDs: metadata.GroupIDs, Concurrency: metadata.Concurrency,
		Priority: metadata.Priority, RateMultiplier: metadata.RateMultiplier, LoadFactor: metadata.LoadFactor,
		ExpiresAt: metadata.ExpiresAt, AutoPauseOnExpired: metadata.AutoPauseOnExpired,
	})
	if !response.ErrorFrom(c, err) {
		if oauthID != "" && h.browsers != nil {
			ctx := c.Request.Context()
			h.browsers.BindCreatedAccount(ctx, openai.SessionAdmin(ctx), oauthID, account.ID)
		}
		response.Success(c, dto.AccountFromService(account))
	}
}

func (h *OpenAIOAuthHandler) CreateAccountFromOAuth(c *gin.Context) {
	var input struct {
		service.OpenAIExchangeCodeInput
		siwcAccountMetadata
	}
	if !bindSIWC(c, &input) || !h.validateMetadata(c, &input.siwcAccountMetadata) {
		return
	}
	creds, proxyID, err := h.oauth.CompleteNewAccount(c.Request.Context(), input.OpenAIExchangeCodeInput, input.ProxyID)
	if response.ErrorFrom(c, err) {
		return
	}
	input.ProxyID = proxyID
	h.create(c, input.siwcAccountMetadata, creds, input.SessionID)
}

func (h *OpenAIOAuthHandler) ImportSIWCCredentials(c *gin.Context) {
	var input struct {
		siwcAccountMetadata
		ClientID     string `json:"client_id"`
		RefreshToken string `json:"refresh_token"`
	}
	if !bindSIWC(c, &input) || !h.validateMetadata(c, &input.siwcAccountMetadata) {
		return
	}
	creds, err := h.oauth.ImportSIWCCredentials(c.Request.Context(), input.ClientID, input.RefreshToken, input.ProxyID)
	if !response.ErrorFrom(c, err) {
		h.create(c, input.siwcAccountMetadata, creds, "")
	}
}

func (h *OpenAIOAuthHandler) CompleteReauth(c *gin.Context) {
	id, ok := siwcAccountID(c)
	var input service.OpenAIExchangeCodeInput
	if !ok || !bindSIWC(c, &input) {
		return
	}
	account, err := h.oauth.CompleteReauth(c.Request.Context(), id, input)
	if !response.ErrorFrom(c, err) {
		response.Success(c, dto.AccountFromService(account))
	}
}

func (h *OpenAIOAuthHandler) RefreshAccountToken(c *gin.Context) {
	id, ok := siwcAccountID(c)
	if !ok || (c.Request.ContentLength != 0 && !bindSIWC(c, &struct{}{})) {
		return
	}
	ctx := c.Request.Context()
	account, err := h.admin.GetAccount(ctx, id)
	if response.ErrorFrom(c, err) {
		return
	}
	refreshed, err := h.refresh.RefreshAccount(ctx, account)
	if !response.ErrorFrom(c, err) {
		response.Success(c, dto.AccountFromService(refreshed))
	}
}

func (h *OpenAIOAuthHandler) RevokeAccountTokens(c *gin.Context) {
	id, ok := siwcAccountID(c)
	var input struct {
		Forget bool `json:"forget"`
	}
	if !ok || !bindSIWC(c, &input) {
		return
	}
	ctx := c.Request.Context()
	account, err := h.admin.GetAccount(ctx, id)
	if response.ErrorFrom(c, err) || response.ErrorFrom(c, h.oauth.RevokeAccountTokens(ctx, account, input.Forget)) {
		return
	}
	updated, err := h.admin.GetAccount(ctx, id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, dto.AccountFromService(updated))
	}
}

func (h *OpenAIOAuthHandler) StartCodex(c *gin.Context) {
	id, ok := siwcAccountID(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "no-store")
	result, err := h.oauth.StartCodex(c.Request.Context(), id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *OpenAIOAuthHandler) CompleteCodex(c *gin.Context) {
	id, ok := siwcAccountID(c)
	var input service.OpenAIExchangeCodeInput
	if !ok || !bindSIWC(c, &input) {
		return
	}
	c.Header("Cache-Control", "no-store")
	account, err := h.oauth.CompleteCodex(c.Request.Context(), id, input)
	if !response.ErrorFrom(c, err) {
		response.Success(c, dto.AccountFromService(account))
	}
}

func (h *OpenAIOAuthHandler) DisconnectCodex(c *gin.Context) {
	id, ok := siwcAccountID(c)
	if !ok {
		return
	}
	account, err := h.oauth.DisconnectCodex(c.Request.Context(), id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, dto.AccountFromService(account))
	}
}

func (h *OpenAIOAuthHandler) RefreshCodexPlan(c *gin.Context) {
	id, ok := siwcAccountID(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "no-store")
	account, err := h.oauth.RefreshCodexPlan(c.Request.Context(), id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, dto.AccountFromService(account))
	}
}
