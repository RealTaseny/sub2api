// Package admin provides HTTP handlers for administrative operations.
package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/config"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"golang.org/x/sync/errgroup"
)

type AccountHandler struct {
	cfg                   *config.Config
	adminService          service.AdminService
	openaiOAuthService    *service.OpenAIOAuthService
	refresh               *service.OAuthRefreshAPI
	rateLimitService      *service.RateLimitService
	accountUsageService   *service.AccountUsageService
	accountTestService    *service.AccountTestService
	concurrencyService    *service.ConcurrencyService
	tokenCacheInvalidator service.TokenCacheInvalidator
	assets                *service.FingerprintAssetService
}

func NewAccountHandler(admin service.AdminService, oauth *service.OpenAIOAuthService, refresh *service.OAuthRefreshAPI, rateLimits *service.RateLimitService, usage *service.AccountUsageService, tests *service.AccountTestService, concurrency *service.ConcurrencyService, invalidator service.TokenCacheInvalidator, assets *service.FingerprintAssetService, cfg *config.Config) *AccountHandler {
	if oauth != nil && rateLimits != nil {
		oauth.SetRateLimitService(rateLimits)
		rateLimits.SetCodexPlanRefresher(oauth)
	}
	return &AccountHandler{cfg: cfg, adminService: admin, openaiOAuthService: oauth, refresh: refresh, rateLimitService: rateLimits, accountUsageService: usage, accountTestService: tests, concurrencyService: concurrency, tokenCacheInvalidator: invalidator, assets: assets}
}
func (h *AccountHandler) buildAccountResponseWithRuntime(ctx context.Context, a *service.Account) AccountWithConcurrency {
	result := AccountWithConcurrency{simpleMode: h.isSimpleMode(), Account: dto.AccountFromService(a)}
	if h.concurrencyService != nil && a != nil {
		counts, _ := h.concurrencyService.GetAccountConcurrencyBatch(ctx, []int64{a.ID})
		result.CurrentConcurrency = counts[a.ID]
	}
	return result
}
func (h *AccountHandler) refreshSingleAccount(ctx context.Context, a *service.Account) (*service.Account, string, error) {
	updated, err := h.refresh.RefreshAccount(ctx, a)
	return updated, "", err
}
func (h *AccountHandler) respondAvailableModels(c *gin.Context, a *service.Account) {
	models := make([]openai.Model, 0)
	mapping := a.GetModelMapping()
	discover := len(mapping) == 0
	seen := make(map[string]bool)
	for key := range mapping {
		if strings.HasSuffix(key, "*") {
			discover = true
			continue
		}
		seen[key] = true
		models = append(models, openai.Model{ID: key, DisplayName: key, Object: "model", OwnedBy: "openai"})
	}
	if discover {
		upstream, err := h.accountTestService.FetchOpenAIAccountModels(c.Request.Context(), a)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		for _, m := range upstream {
			if m.ID != "" && !seen[m.ID] && a.IsModelSupported(m.ID) {
				models = append(models, m)
				seen[m.ID] = true
			}
		}
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	response.Success(c, models)
}

// CreateAccountRequest represents create account request
type CreateAccountRequest struct {
	Name               string         `json:"name" binding:"required"`
	Notes              *string        `json:"notes"`
	Platform           string         `json:"platform" binding:"required"`
	Type               string         `json:"type" binding:"required,oneof=oauth"`
	Credentials        map[string]any `json:"credentials"`
	Extra              map[string]any `json:"extra"`
	ProxyID            *int64         `json:"proxy_id"`
	Concurrency        int            `json:"concurrency"`
	Priority           int            `json:"priority"`
	RateMultiplier     *float64       `json:"rate_multiplier"`
	LoadFactor         *int           `json:"load_factor"`
	GroupIDs           []int64        `json:"group_ids"`
	ExpiresAt          *int64         `json:"expires_at"`
	AutoPauseOnExpired *bool          `json:"auto_pause_on_expired"`
}

// UpdateAccountRequest represents update account request
// 使用指针类型来区分"未提供"和"设置为0"
type UpdateAccountRequest struct {
	Name               string         `json:"name"`
	Notes              *string        `json:"notes"`
	Type               string         `json:"type" binding:"omitempty,oneof=oauth"`
	Credentials        map[string]any `json:"credentials"`
	Extra              map[string]any `json:"extra"`
	ProxyID            *int64         `json:"proxy_id"`
	Concurrency        *int           `json:"concurrency"`
	Priority           *int           `json:"priority"`
	RateMultiplier     *float64       `json:"rate_multiplier"`
	LoadFactor         *int           `json:"load_factor"`
	Status             string         `json:"status" binding:"omitempty,oneof=active inactive error"`
	GroupIDs           *[]int64       `json:"group_ids"`
	ExpiresAt          *int64         `json:"expires_at"`
	AutoPauseOnExpired *bool          `json:"auto_pause_on_expired"`
}

// BulkUpdateAccountsRequest represents the payload for bulk editing accounts
type BulkUpdateAccountsRequest struct {
	AccountIDs     []int64                   `json:"account_ids"`
	Filters        *BulkUpdateAccountFilters `json:"filters"`
	Name           string                    `json:"name"`
	ProxyID        *int64                    `json:"proxy_id"`
	Concurrency    *int                      `json:"concurrency"`
	Priority       *int                      `json:"priority"`
	RateMultiplier *float64                  `json:"rate_multiplier"`
	LoadFactor     *int                      `json:"load_factor"`
	Status         string                    `json:"status" binding:"omitempty,oneof=active inactive error"`
	Schedulable    *bool                     `json:"schedulable"`
	GroupIDs       *[]int64                  `json:"group_ids"`
	Credentials    map[string]any            `json:"credentials"`
	Extra          map[string]any            `json:"extra"`
}

type BulkUpdateAccountFilters struct {
	Platform string `json:"platform"`
	Type     string `json:"type"`
	Status   string `json:"status"`
	Group    string `json:"group"`
	Search   string `json:"search"`
}

// AccountWithConcurrency extends Account with real-time concurrency info
type AccountWithConcurrency struct {
	simpleMode bool `json:"-"`
	*dto.Account
	CurrentConcurrency int `json:"current_concurrency"`
}

// AccountListItemWithConcurrency is the compact account-list envelope used
// for lite=1. It embeds dto.AccountListItem instead of the full dto.Account,
// so groups/account_groups never appear in the list payload.
type AccountListItemWithConcurrency struct {
	*dto.AccountListItem
	CurrentConcurrency int `json:"current_concurrency"`
}

const accountListGroupUngroupedQueryValue = "ungrouped"

// List handles listing all accounts with pagination
// GET /api/v1/admin/accounts
func (h *AccountHandler) List(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	platform := c.Query("platform")
	accountType := c.Query("type")
	status := c.Query("status")
	search := c.Query("search")
	sortBy := c.DefaultQuery("sort_by", "name")
	sortOrder := c.DefaultQuery("sort_order", "asc")
	// 标准化和验证 search 参数
	search = strings.TrimSpace(search)
	if utf8.RuneCountInString(search) > 100 {
		search = string([]rune(search)[:100])
	}
	lite := parseBoolQueryWithDefault(c.Query("lite"), false)
	var groupID int64
	if groupIDStr := c.Query("group"); groupIDStr != "" {
		if groupIDStr == accountListGroupUngroupedQueryValue {
			groupID = service.AccountListGroupUngrouped
		} else {
			parsedGroupID, parseErr := strconv.ParseInt(groupIDStr, 10, 64)
			if parseErr != nil {
				response.ErrorFrom(c, infraerrors.BadRequest("INVALID_GROUP_FILTER", "invalid group filter"))
				return
			}
			if parsedGroupID < 0 {
				response.ErrorFrom(c, infraerrors.BadRequest("INVALID_GROUP_FILTER", "invalid group filter"))
				return
			}
			groupID = parsedGroupID
		}
	}

	accounts, total, err := h.adminService.ListAccounts(c.Request.Context(), page, pageSize, platform, accountType, status, search, groupID, sortBy, sortOrder)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	// Get current concurrency counts for all accounts
	accountIDs := make([]int64, len(accounts))
	for i, acc := range accounts {
		accountIDs[i] = acc.ID
	}

	concurrencyCounts := make(map[int64]int)
	if h.concurrencyService != nil {
		concurrencyCounts, _ = h.concurrencyService.GetAccountConcurrencyBatch(c.Request.Context(), accountIDs)
	}
	result := make([]AccountWithConcurrency, len(accounts))
	for i := range accounts {
		result[i] = AccountWithConcurrency{simpleMode: h.isSimpleMode(), Account: dto.AccountFromService(&accounts[i]), CurrentConcurrency: concurrencyCounts[accounts[i].ID]}
	}
	if lite {
		compact := make([]AccountListItemWithConcurrency, len(result))
		for i := range result {
			item := result[i]
			if item.simpleMode {
				item.GroupIDs = filterSimpleModeGroupIDs(item.GroupIDs, retiredGroupIDs(item.Account))
			}
			compact[i] = AccountListItemWithConcurrency{
				AccountListItem:    dto.AccountListItemFromAccount(item.Account),
				CurrentConcurrency: item.CurrentConcurrency,
			}
		}
		etag := buildAccountsListETag(compact, total, page, pageSize, platform, accountType, status, search, true)
		if etag != "" {
			c.Header("ETag", etag)
			c.Header("Vary", "If-None-Match")
			if ifNoneMatchMatched(c.GetHeader("If-None-Match"), etag) {
				c.Status(http.StatusNotModified)
				return
			}
		}
		response.Paginated(c, compact, total, page, pageSize)
		return
	}

	etag := buildAccountsListETag(result, total, page, pageSize, platform, accountType, status, search, false)
	if etag != "" {
		c.Header("ETag", etag)
		c.Header("Vary", "If-None-Match")
		if ifNoneMatchMatched(c.GetHeader("If-None-Match"), etag) {
			c.Status(http.StatusNotModified)
			return
		}
	}

	response.Paginated(c, result, total, page, pageSize)
}

func buildAccountsListETag[T any](
	items []T,
	total int64,
	page, pageSize int,
	platform, accountType, status, search string,
	lite bool,
) string {
	payload := struct {
		Total       int64  `json:"total"`
		Page        int    `json:"page"`
		PageSize    int    `json:"page_size"`
		Platform    string `json:"platform"`
		AccountType string `json:"type"`
		Status      string `json:"status"`
		Search      string `json:"search"`
		Lite        bool   `json:"lite"`
		Items       []T    `json:"items"`
	}{
		Total:       total,
		Page:        page,
		PageSize:    pageSize,
		Platform:    platform,
		AccountType: accountType,
		Status:      status,
		Search:      search,
		Lite:        lite,
		Items:       items,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return "\"" + hex.EncodeToString(sum[:]) + "\""
}

func ifNoneMatchMatched(ifNoneMatch, etag string) bool {
	if etag == "" || ifNoneMatch == "" {
		return false
	}
	for _, token := range strings.Split(ifNoneMatch, ",") {
		candidate := strings.TrimSpace(token)
		if candidate == "*" {
			return true
		}
		if candidate == etag {
			return true
		}
		if strings.HasPrefix(candidate, "W/") && strings.TrimPrefix(candidate, "W/") == etag {
			return true
		}
	}
	return false
}

// GetByID handles getting an account by ID
// GET /api/v1/admin/accounts/:id
func (h *AccountHandler) GetByID(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	account, err := h.adminService.GetAccount(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, h.buildAccountResponseWithRuntime(c.Request.Context(), account))
}

// Delete handles deleting an account
// DELETE /api/v1/admin/accounts/:id
func (h *AccountHandler) Delete(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	err = h.adminService.DeleteAccount(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, gin.H{"message": "Account deleted successfully"})
}

// RecoverState handles unified recovery of recoverable account runtime state.
// POST /api/v1/admin/accounts/:id/recover-state
func (h *AccountHandler) RecoverState(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	if h.rateLimitService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Rate limit service unavailable")
		return
	}

	if _, err := h.rateLimitService.RecoverAccountState(c.Request.Context(), accountID, service.AccountRecoveryOptions{
		InvalidateToken: true,
	}); err != nil {
		response.ErrorFrom(c, err)
		return
	}

	account, err := h.adminService.GetAccount(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, h.buildAccountResponseWithRuntime(c.Request.Context(), account))
}

// Refresh handles refreshing account credentials
// POST /api/v1/admin/accounts/:id/refresh
func (h *AccountHandler) Refresh(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	// Get account
	account, err := h.adminService.GetAccount(c.Request.Context(), accountID)
	if err != nil {
		response.NotFound(c, "Account not found")
		return
	}

	updatedAccount, _, err := h.refreshSingleAccount(c.Request.Context(), account)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, h.buildAccountResponseWithRuntime(c.Request.Context(), updatedAccount))
}

// GetStats handles getting account statistics
// GET /api/v1/admin/accounts/:id/stats
func (h *AccountHandler) GetStats(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	// Parse days parameter (default 30)
	days := 30
	if daysStr := c.Query("days"); daysStr != "" {
		if d, err := strconv.Atoi(daysStr); err == nil && d > 0 && d <= 90 {
			days = d
		}
	}

	// Calculate time range
	now := timezone.Now()
	endTime := timezone.StartOfDay(now.AddDate(0, 0, 1))
	startTime := timezone.StartOfDay(now.AddDate(0, 0, -days+1))

	stats, err := h.accountUsageService.GetAccountUsageStats(c.Request.Context(), accountID, startTime, endTime)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, stats)
}

// ClearError handles clearing account error
// POST /api/v1/admin/accounts/:id/clear-error
func (h *AccountHandler) ClearError(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	account, err := h.adminService.ClearAccountError(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	// 清除错误后，同时清除 token 缓存，确保下次请求会获取最新的 token（触发刷新或从 DB 读取）
	// 这解决了管理员重置账号状态后，旧的失效 token 仍在缓存中导致立即再次 401 的问题
	if h.tokenCacheInvalidator != nil && account.IsOAuth() {
		if invalidateErr := h.tokenCacheInvalidator.InvalidateToken(c.Request.Context(), account); invalidateErr != nil {
			log.Printf("[WARN] Failed to invalidate token cache for account %d: %v", accountID, invalidateErr)
		}
	}

	response.Success(c, h.buildAccountResponseWithRuntime(c.Request.Context(), account))
}

// RevertProxyFallback handles reverting account proxy to original before fallback.
// POST /api/v1/admin/accounts/:id/revert-proxy-fallback
func (h *AccountHandler) RevertProxyFallback(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	if err := h.adminService.RevertAccountProxyFallback(c.Request.Context(), id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"message": "reverted"})
}

// BatchDelete handles deleting multiple accounts with bounded concurrency.
// POST /api/v1/admin/accounts/batch-delete
func (h *AccountHandler) BatchDelete(c *gin.Context) {
	var req struct {
		AccountIDs []int64 `json:"account_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}

	accountIDs := normalizeInt64IDList(req.AccountIDs)
	if len(accountIDs) == 0 {
		response.BadRequest(c, "account_ids is required")
		return
	}

	type deleteError struct {
		AccountID int64  `json:"account_id"`
		Error     string `json:"error"`
	}

	failedIDs := make([]int64, 0)
	errorsByAccount := make([]deleteError, 0)
	const maxConcurrency = 5
	g, gctx := errgroup.WithContext(c.Request.Context())
	g.SetLimit(maxConcurrency)

	var mu sync.Mutex
	successIDs := make([]int64, 0, len(accountIDs))

	// Every worker returns nil so one account failure does not cancel the remaining deletions.
	for _, id := range accountIDs {
		accountID := id
		g.Go(func() error {
			err := h.adminService.DeleteAccount(gctx, accountID)

			mu.Lock()
			defer mu.Unlock()
			affectedIDs := []int64{accountID}
			if err != nil {
				for _, affectedID := range affectedIDs {
					failedIDs = append(failedIDs, affectedID)
					errorsByAccount = append(errorsByAccount, deleteError{
						AccountID: affectedID,
						Error:     err.Error(),
					})
				}
				return nil
			}
			successIDs = append(successIDs, affectedIDs...)
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		response.ErrorFrom(c, err)
		return
	}

	sort.Slice(successIDs, func(i, j int) bool { return successIDs[i] < successIDs[j] })
	sort.Slice(failedIDs, func(i, j int) bool { return failedIDs[i] < failedIDs[j] })
	sort.Slice(errorsByAccount, func(i, j int) bool {
		return errorsByAccount[i].AccountID < errorsByAccount[j].AccountID
	})

	response.Success(c, gin.H{
		"total":       len(accountIDs),
		"success":     len(successIDs),
		"failed":      len(failedIDs),
		"success_ids": successIDs,
		"failed_ids":  failedIDs,
		"errors":      errorsByAccount,
	})
}

// BatchClearError handles batch clearing account errors
// POST /api/v1/admin/accounts/batch-clear-error
func (h *AccountHandler) BatchClearError(c *gin.Context) {
	var req struct {
		AccountIDs []int64 `json:"account_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if len(req.AccountIDs) == 0 {
		response.BadRequest(c, "account_ids is required")
		return
	}

	ctx := c.Request.Context()

	const maxConcurrency = 10
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(maxConcurrency)

	var mu sync.Mutex
	var successCount, failedCount int
	var errors []gin.H

	// 注意：所有 goroutine 必须 return nil，避免 errgroup cancel 其他并发任务
	for _, id := range req.AccountIDs {
		accountID := id // 闭包捕获
		g.Go(func() error {
			account, err := h.adminService.ClearAccountError(gctx, accountID)
			if err != nil {
				mu.Lock()
				failedCount++
				errors = append(errors, gin.H{
					"account_id": accountID,
					"error":      err.Error(),
				})
				mu.Unlock()
				return nil
			}

			// 清除错误后，同时清除 token 缓存
			if h.tokenCacheInvalidator != nil && account.IsOAuth() {
				if invalidateErr := h.tokenCacheInvalidator.InvalidateToken(gctx, account); invalidateErr != nil {
					log.Printf("[WARN] Failed to invalidate token cache for account %d: %v", accountID, invalidateErr)
				}
			}

			mu.Lock()
			successCount++
			mu.Unlock()
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, gin.H{
		"total":   len(req.AccountIDs),
		"success": successCount,
		"failed":  failedCount,
		"errors":  errors,
	})
}

// BatchRefresh handles batch refreshing account credentials
// POST /api/v1/admin/accounts/batch-refresh
func (h *AccountHandler) BatchRefresh(c *gin.Context) {
	var req struct {
		AccountIDs []int64 `json:"account_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if len(req.AccountIDs) == 0 {
		response.BadRequest(c, "account_ids is required")
		return
	}

	ctx := c.Request.Context()

	accounts, err := h.adminService.GetAccountsByIDs(ctx, req.AccountIDs)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	// 建立已获取账号的 ID 集合，检测缺失的 ID
	foundIDs := make(map[int64]bool, len(accounts))
	for _, acc := range accounts {
		if acc != nil {
			foundIDs[acc.ID] = true
		}
	}

	const maxConcurrency = 10
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(maxConcurrency)

	var mu sync.Mutex
	var successCount, failedCount int
	var errors []gin.H
	var warnings []gin.H

	// 将不存在的账号 ID 标记为失败
	for _, id := range req.AccountIDs {
		if !foundIDs[id] {
			failedCount++
			errors = append(errors, gin.H{
				"account_id": id,
				"error":      "account not found",
			})
		}
	}

	// 注意：所有 goroutine 必须 return nil，避免 errgroup cancel 其他并发任务
	for _, account := range accounts {
		acc := account // 闭包捕获
		if acc == nil {
			continue
		}
		g.Go(func() error {
			_, warning, err := h.refreshSingleAccount(gctx, acc)
			mu.Lock()
			if err != nil {
				failedCount++
				errors = append(errors, gin.H{
					"account_id": acc.ID,
					"error":      err.Error(),
				})
			} else {
				successCount++
				if warning != "" {
					warnings = append(warnings, gin.H{
						"account_id": acc.ID,
						"warning":    warning,
					})
				}
			}
			mu.Unlock()
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, gin.H{
		"total":    len(req.AccountIDs),
		"success":  successCount,
		"failed":   failedCount,
		"errors":   errors,
		"warnings": warnings,
	})
}

func toServiceBulkUpdateAccountFilters(filters *BulkUpdateAccountFilters) *service.BulkUpdateAccountFilters {
	if filters == nil {
		return nil
	}
	return &service.BulkUpdateAccountFilters{
		Platform: filters.Platform,
		Type:     filters.Type,
		Status:   filters.Status,
		Group:    filters.Group,
		Search:   filters.Search,
	}
}

// ========== OAuth Handlers ==========

// GetUsage handles getting account usage information
// GET /api/v1/admin/accounts/:id/usage?source=passive|active&force=true
func (h *AccountHandler) GetUsage(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	usage, err := h.accountUsageService.GetPassiveUsage(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, usage)
}

// ClearRateLimit handles clearing account rate limit status
// POST /api/v1/admin/accounts/:id/clear-rate-limit
func (h *AccountHandler) ClearRateLimit(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	err = h.rateLimitService.ClearRateLimit(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	account, err := h.adminService.GetAccount(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, h.buildAccountResponseWithRuntime(c.Request.Context(), account))
}

// GetTempUnschedulable handles getting temporary unschedulable status
// GET /api/v1/admin/accounts/:id/temp-unschedulable
func (h *AccountHandler) GetTempUnschedulable(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	state, err := h.rateLimitService.GetTempUnschedStatus(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	if state == nil || state.UntilUnix <= time.Now().Unix() {
		response.Success(c, gin.H{"active": false})
		return
	}

	response.Success(c, gin.H{
		"active": true,
		"state":  state,
	})
}

// ClearTempUnschedulable handles clearing temporary unschedulable status
// DELETE /api/v1/admin/accounts/:id/temp-unschedulable
func (h *AccountHandler) ClearTempUnschedulable(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	if err := h.rateLimitService.ClearTempUnschedulable(c.Request.Context(), accountID); err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, gin.H{"message": "Temp unschedulable cleared successfully"})
}

// GetTodayStats handles getting account today statistics
// GET /api/v1/admin/accounts/:id/today-stats
func (h *AccountHandler) GetTodayStats(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	stats, err := h.accountUsageService.GetTodayStats(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, stats)
}

// BatchTodayStatsRequest 批量今日统计请求体。
type BatchTodayStatsRequest struct {
	IncludeRolling bool    `json:"include_rolling"`
	AccountIDs     []int64 `json:"account_ids" binding:"required"`
}

type BatchUsageRequest struct {
	AccountIDs []int64 `json:"account_ids" binding:"required"`
	Force      bool    `json:"force"`
}

// GetBatchTodayStats 批量获取多个账号的今日统计。
// POST /api/v1/admin/accounts/today-stats/batch
func (h *AccountHandler) GetBatchTodayStats(c *gin.Context) {
	var req BatchTodayStatsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}

	accountIDs := normalizeInt64IDList(req.AccountIDs)
	if len(accountIDs) == 0 {
		response.Success(c, gin.H{"stats": map[string]any{}})
		return
	}

	cacheKey := buildAccountTodayStatsBatchCacheKey(accountIDs)
	if req.IncludeRolling {
		cacheKey = "rolling:" + cacheKey
	}
	if cached, ok := accountTodayStatsBatchCache.Get(cacheKey); ok {
		if cached.ETag != "" {
			c.Header("ETag", cached.ETag)
			c.Header("Vary", "If-None-Match")
			if ifNoneMatchMatched(c.GetHeader("If-None-Match"), cached.ETag) {
				c.Status(http.StatusNotModified)
				return
			}
		}
		c.Header("X-Snapshot-Cache", "hit")
		response.Success(c, cached.Payload)
		return
	}

	stats, err := h.accountUsageService.GetTodayStatsBatch(c.Request.Context(), accountIDs)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	payload := gin.H{"stats": stats}
	if req.IncludeRolling {
		rolling, err := h.accountUsageService.GetLocalRollingUsage(c.Request.Context(), accountIDs)
		if err != nil {
			// Preserve today’s statistics without caching an unavailable fallback.
			response.Success(c, payload)
			return
		}
		payload["local_usage"] = rolling
	}
	cached := accountTodayStatsBatchCache.Set(cacheKey, payload)
	if cached.ETag != "" {
		c.Header("ETag", cached.ETag)
		c.Header("Vary", "If-None-Match")
	}
	c.Header("X-Snapshot-Cache", "miss")
	response.Success(c, payload)
}

// GetBatchUsage 批量获取多个账号的 current usage。
// POST /api/v1/admin/accounts/usage/batch
func (h *AccountHandler) GetBatchUsage(c *gin.Context) {
	var req BatchUsageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}

	accountIDs := normalizeInt64IDList(req.AccountIDs)
	if len(accountIDs) == 0 {
		response.Success(c, gin.H{
			"usage":  map[string]any{},
			"errors": map[string]string{},
		})
		return
	}

	usageByAccount, errorsByAccount, err := h.accountUsageService.GetUsageBatch(c.Request.Context(), accountIDs)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, gin.H{
		"usage":  usageByAccount,
		"errors": errorsByAccount,
	})
}

// SetSchedulableRequest represents the request body for setting schedulable status
type SetSchedulableRequest struct {
	Schedulable *bool `json:"schedulable" binding:"required"`
}

// SetSchedulable handles toggling account schedulable status
// POST /api/v1/admin/accounts/:id/schedulable
func (h *AccountHandler) SetSchedulable(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	var req SetSchedulableRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}

	account, err := h.adminService.SetAccountSchedulable(c.Request.Context(), accountID, *req.Schedulable)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, h.buildAccountResponseWithRuntime(c.Request.Context(), account))
}

// GetAvailableModels handles getting available models for an account
// GET /api/v1/admin/accounts/:id/models
func (h *AccountHandler) GetAvailableModels(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	account, err := h.adminService.GetAccount(c.Request.Context(), accountID)
	if err != nil {
		response.NotFound(c, "Account not found")
		return
	}

	h.respondAvailableModels(c, account)
}

func bindAccountMetadata(c *gin.Context, input any, credentials, extra *map[string]any) bool {
	if !bindSIWC(c, input) {
		return false
	}
	if err := service.ValidateSIWCMetadata(*credentials, *extra); err != nil {
		response.ErrorFrom(c, err)
		return false
	}
	return true
}

func (h *AccountHandler) Create(c *gin.Context) {
	var req CreateAccountRequest
	if !bindAccountMetadata(c, &req, &req.Credentials, &req.Extra) {
		return
	}
	if req.Platform != service.PlatformOpenAI || req.Type != service.AccountTypeOAuth {
		response.BadRequest(c, "Only OpenAI OAuth accounts are supported")
		return
	}
	executeAdminIdempotentJSON(c, "admin.accounts.create", req, service.DefaultWriteIdempotencyTTL(), func(ctx context.Context) (any, error) {
		account, err := h.adminService.CreateAccount(ctx, &service.CreateAccountInput{
			Name: req.Name, Notes: req.Notes, Platform: req.Platform, Type: req.Type, Credentials: req.Credentials, ProxyID: req.ProxyID, Concurrency: req.Concurrency, Priority: req.Priority, RateMultiplier: req.RateMultiplier, LoadFactor: req.LoadFactor, GroupIDs: req.GroupIDs, ExpiresAt: req.ExpiresAt, AutoPauseOnExpired: req.AutoPauseOnExpired,
		})
		if err != nil {
			return nil, err
		}
		return h.buildAccountResponseWithRuntime(ctx, account), nil
	})
}

func (h *AccountHandler) Update(c *gin.Context) {
	id, ok := siwcAccountID(c)
	if !ok {
		return
	}
	var req UpdateAccountRequest
	if !bindAccountMetadata(c, &req, &req.Credentials, &req.Extra) {
		return
	}
	if req.Status != "" && req.Status != "active" && req.Status != "inactive" && req.Status != "error" {
		response.BadRequest(c, "Invalid status")
		return
	}
	account, err := h.adminService.UpdateAccount(c.Request.Context(), id, &service.UpdateAccountInput{
		Name: req.Name, Notes: req.Notes, Type: req.Type, Credentials: req.Credentials, ProxyID: req.ProxyID, Concurrency: req.Concurrency, Priority: req.Priority, RateMultiplier: req.RateMultiplier, LoadFactor: req.LoadFactor, GroupIDs: req.GroupIDs, ExpiresAt: req.ExpiresAt, AutoPauseOnExpired: req.AutoPauseOnExpired, Status: req.Status,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, h.buildAccountResponseWithRuntime(c.Request.Context(), account))
}

func (h *AccountHandler) BulkUpdate(c *gin.Context) {
	var req BulkUpdateAccountsRequest
	if !bindAccountMetadata(c, &req, &req.Credentials, &req.Extra) {
		return
	}
	if slices.ContainsFunc(req.AccountIDs, func(id int64) bool { return id <= 0 }) {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	if len(req.AccountIDs) == 0 && req.Filters == nil {
		response.BadRequest(c, "account_ids or filters is required")
		return
	}
	if req.Status != "" && req.Status != "active" && req.Status != "inactive" && req.Status != "error" {
		response.BadRequest(c, "Invalid status")
		return
	}
	result, err := h.adminService.BulkUpdateAccounts(c.Request.Context(), &service.BulkUpdateAccountsInput{
		AccountIDs: normalizeInt64IDList(req.AccountIDs), Filters: toServiceBulkUpdateAccountFilters(req.Filters), Name: req.Name, ProxyID: req.ProxyID, Concurrency: req.Concurrency, Priority: req.Priority, RateMultiplier: req.RateMultiplier, LoadFactor: req.LoadFactor, Status: req.Status, Schedulable: req.Schedulable, GroupIDs: req.GroupIDs, Credentials: req.Credentials,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *AccountHandler) Test(c *gin.Context) {
	id, ok := siwcAccountID(c)
	if !ok {
		return
	}
	var input struct {
		Model  string `json:"model_id"`
		Prompt string `json:"prompt"`
	}
	if !bindSIWC(c, &input) {
		return
	}
	result, err := h.accountTestService.Fingerprint(c.Request.Context(), id, input.Model, input.Prompt)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *AccountHandler) SaveFingerprintResult(c *gin.Context) {
	id, ok := siwcAccountID(c)
	if !ok {
		return
	}
	var input struct {
		Model    string  `json:"model"`
		TopModel string  `json:"top_model"`
		Score    float64 `json:"score"`
		Result   string  `json:"result"`
	}
	if !bindSIWC(c, &input) {
		return
	}
	if input.Model == "" || len(input.Model) > 256 || len(input.TopModel) > 256 || input.Score < 0 || input.Score > 100 || !slices.Contains([]string{"match", "close", "drift", "invalid"}, input.Result) {
		response.BadRequest(c, "Invalid fingerprint result")
		return
	}
	result := map[string]any{"model": input.Model, "top_model": input.TopModel, "score": input.Score, "result": input.Result, "checked_at": time.Now().UTC().Format(time.RFC3339)}
	if err := h.adminService.UpdateAccountExtra(c.Request.Context(), id, map[string]any{"fingerprint_last_check": result}); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *AccountHandler) FingerprintAsset(c *gin.Context) {
	h.serveFingerprintAsset(c, c.Param("name"), false)
}
func (h *AccountHandler) RefreshFingerprintAssets(c *gin.Context) {
	h.serveFingerprintAsset(c, "manifest.json", true)
}
func (h *AccountHandler) serveFingerprintAsset(c *gin.Context, name string, refresh bool) {
	if !slices.Contains([]string{"manifest.json", "bank_index.json", "shared_detector.bin.gz"}, name) {
		response.NotFound(c, "Unknown fingerprint asset")
		return
	}
	data, err := h.assets.Asset(c.Request.Context(), name, refresh)
	if err != nil {
		response.Error(c, http.StatusBadGateway, "Fingerprint reference data unavailable")
		return
	}
	c.Header("Cache-Control", "private, no-cache")
	contentType := "application/json"
	if name == "shared_detector.bin.gz" {
		contentType = "application/gzip"
	}
	c.Data(http.StatusOK, contentType, data)
}

type simpleModeGroupReference struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Status   string `json:"status"`
}

type simpleModeAccountGroupReference struct {
	AccountID int64                     `json:"account_id"`
	GroupID   int64                     `json:"group_id"`
	Priority  int                       `json:"priority"`
	CreatedAt time.Time                 `json:"created_at"`
	Group     *simpleModeGroupReference `json:"group,omitempty"`
}

func simpleModeGroupReferenceFromDTO(group *dto.Group) *simpleModeGroupReference {
	if group == nil {
		return nil
	}
	return &simpleModeGroupReference{ID: group.ID, Name: group.Name, Platform: group.Platform, Status: group.Status}
}

func retiredGroupIDs(account *dto.Account) map[int64]struct{} {
	hidden := make(map[int64]struct{})
	if account == nil {
		return hidden
	}
	for _, group := range account.Groups {
		if group != nil && group.Platform != service.PlatformOpenAI {
			hidden[group.ID] = struct{}{}
		}
	}
	for _, accountGroup := range account.AccountGroups {
		if accountGroup.Group != nil && accountGroup.Group.Platform != service.PlatformOpenAI {
			hidden[accountGroup.GroupID] = struct{}{}
		}
	}
	return hidden
}

func filterSimpleModeGroupIDs(groupIDs []int64, hidden map[int64]struct{}) []int64 {
	visible := make([]int64, 0, len(groupIDs))
	for _, groupID := range groupIDs {
		if _, ok := hidden[groupID]; !ok {
			visible = append(visible, groupID)
		}
	}
	return visible
}

func (a AccountWithConcurrency) MarshalJSON() ([]byte, error) {
	type alias AccountWithConcurrency
	if !a.simpleMode || a.Account == nil {
		return json.Marshal(alias(a))
	}
	groups := make([]simpleModeGroupReference, 0, len(a.Groups))
	retiredIDs := retiredGroupIDs(a.Account)
	for _, group := range a.Groups {
		if group != nil && group.Platform != service.PlatformOpenAI {
			continue
		}
		if ref := simpleModeGroupReferenceFromDTO(group); ref != nil {
			groups = append(groups, *ref)
		}
	}
	accountGroups := make([]simpleModeAccountGroupReference, 0, len(a.AccountGroups))
	for _, accountGroup := range a.AccountGroups {
		if accountGroup.Group != nil && accountGroup.Group.Platform != service.PlatformOpenAI {
			continue
		}
		if _, hidden := retiredIDs[accountGroup.GroupID]; hidden {
			continue
		}
		accountGroups = append(accountGroups, simpleModeAccountGroupReference{
			AccountID: accountGroup.AccountID, GroupID: accountGroup.GroupID, Priority: accountGroup.Priority,
			CreatedAt: accountGroup.CreatedAt, Group: simpleModeGroupReferenceFromDTO(accountGroup.Group),
		})
	}
	return json.Marshal(struct {
		alias
		GroupIDs      []int64                           `json:"group_ids,omitempty"`
		Groups        []simpleModeGroupReference        `json:"groups"`
		AccountGroups []simpleModeAccountGroupReference `json:"account_groups"`
	}{alias: alias(a), GroupIDs: filterSimpleModeGroupIDs(a.GroupIDs, retiredIDs), Groups: groups, AccountGroups: accountGroups})
}
func (h *AccountHandler) isSimpleMode() bool {
	return h != nil && h.cfg != nil && h.cfg.RunMode == config.RunModeSimple
}
