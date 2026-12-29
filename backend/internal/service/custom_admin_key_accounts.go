package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

// ScopedAdminAccounts 只提供受限管理密钥需要的窄接口。
type ScopedAdminAccounts interface {
	ScopedAdminList(context.Context, pagination.PaginationParams, string, string, string, string, int64) ([]Account, int64, error)
	ScopedAdminWrite(context.Context, int64, string, map[string]json.RawMessage, func(context.Context, *Account) (*Account, error)) (*Account, error)
}

func scopedAccountResource(a *Account) adminaccess.Account {
	return adminaccess.Account{ID: a.ID, GroupIDs: a.GroupIDs, Type: a.Type, Platform: a.Platform}
}

func scopedAccountFieldPermissions(fields map[string]json.RawMessage) ([]string, error) {
	permissions := []string{}
	for key, raw := range fields {
		permission := ""
		switch key {
		case "name", "notes":
			permission = "accounts.update"
		case "status":
			var status string
			if json.Unmarshal(raw, &status) != nil || !slices.Contains([]string{StatusActive, "inactive", StatusError}, status) {
				return nil, infraerrors.BadRequest("SCOPED_ACCOUNT_STATUS", "账户状态无效")
			}
			permission = "accounts.status"
		case "schedulable":
			permission = "accounts.status"
		case "concurrency", "priority", "load_factor", "expires_at", "auto_pause_on_expired":
			permission = "accounts.schedule"
		case "proxy_id", "proxy_mode", "random_proxy":
			permission = "accounts.network"
		case "rate_multiplier":
			var rate float64
			if string(raw) == "null" || json.Unmarshal(raw, &rate) != nil || rate < 0 {
				return nil, infraerrors.BadRequest("SCOPED_ACCOUNT_RATE", "账户倍率无效")
			}
			permission = "accounts.rate.write"
		case "group_ids":
			permission = "accounts.groups"
		case "credentials":
			var credentials map[string]any
			if len(raw) > 65536 || json.Unmarshal(raw, &credentials) != nil || len(credentials) != 1 {
				return nil, infraerrors.BadRequest("SCOPED_ACCOUNT_CREDENTIALS", "仅允许更新模型映射")
			}
			if err := ValidateSIWCMetadata(credentials, nil); err != nil {
				return nil, err
			}
			permission = "accounts.models.write"
		default:
			return nil, infraerrors.BadRequest("SCOPED_ACCOUNT_FIELD", "请求包含不开放的账户字段")
		}
		permissions = append(permissions, permission)
	}
	return permissions, nil
}

func (s *adminServiceImpl) ScopedAdminList(ctx context.Context, p pagination.PaginationParams, platform, kind, status, search string, groupID int64) ([]Account, int64, error) {
	repo, ok := s.accountRepo.(interface {
		ScopedAdminList(context.Context, pagination.PaginationParams, string, string, string, string, int64) ([]Account, int64, error)
	})
	if !ok {
		return nil, 0, fmt.Errorf("受限账户查询不可用")
	}
	return repo.ScopedAdminList(ctx, p, platform, kind, status, search, groupID)
}

func (s *adminServiceImpl) ScopedAdminWrite(ctx context.Context, id int64, action string, fields map[string]json.RawMessage, run func(context.Context, *Account) (*Account, error)) (*Account, error) {
	principal := adminaccess.FromContext(ctx)
	if principal == nil {
		return nil, infraerrors.Forbidden("SCOPED_ACCOUNT_FORBIDDEN", "缺少受限身份")
	}
	permissions, err := scopedAccountFieldPermissions(fields)
	if err != nil {
		return nil, err
	}
	if id != 0 && action == "" && len(permissions) == 0 {
		return nil, infraerrors.BadRequest("SCOPED_ACCOUNT_INPUT", "缺少实际授权操作")
	}
	if id == 0 {
		return nil, infraerrors.BadRequest("SIWC_REQUIRED", "Use Sign in with ChatGPT to add accounts")
	}
	// A refresh or logout may rotate credentials and persist a detached CAS.
	// Never hold the account row lock while invoking the issuer.
	remote := action == "accounts.refresh" || action == "accounts.delete"
	result, err := s.scopedAdminTransaction(ctx, id, false, func(txctx context.Context) (*Account, error) {
		a, e := s.accountRepo.GetByID(txctx, id)
		if e != nil {
			return nil, infraerrors.NotFound("SCOPED_ACCOUNT_NOT_FOUND", "账户不存在")
		}
		if a == nil {
			return nil, infraerrors.NotFound("SCOPED_ACCOUNT_NOT_FOUND", "账户不存在")
		}
		resource := scopedAccountResource(a)
		// 先隐藏授权范围外的账户，再区分范围内缺少具体字段权限的情况。
		inScope := false
		for _, rule := range principal.Policy.Rules {
			if slices.ContainsFunc(rule.Permissions, func(permission string) bool { return strings.HasPrefix(permission, "accounts.") }) && rule.Matches(resource) {
				inScope = true
				break
			}
		}
		if !inScope {
			return nil, infraerrors.NotFound("SCOPED_ACCOUNT_NOT_FOUND", "账户不存在")
		}
		if action != "" && !principal.Policy.AllowsAccount(action, resource) {
			return nil, infraerrors.NotFound("SCOPED_ACCOUNT_NOT_FOUND", "账户不存在")
		}
		for _, p := range permissions {
			if !principal.Policy.AllowsAccount(p, resource) {
				return nil, infraerrors.Forbidden("SCOPED_ACCOUNT_FORBIDDEN", "账户字段未授权")
			}
		}
		if remote {
			return a, nil
		}
		if run != nil {
			return run(txctx, a)
		}
		if action == "accounts.recover" {
			return s.ClearAccountError(txctx, id)
		}
		var input struct {
			ProxyID        *int64         `json:"proxy_id"`
			ProxyMode      string         `json:"proxy_mode"`
			RandomProxy    bool           `json:"random_proxy"`
			Name           string         `json:"name"`
			Notes          *string        `json:"notes"`
			Credentials    map[string]any `json:"credentials"`
			RateMultiplier *float64       `json:"rate_multiplier"`
			Concurrency    *int           `json:"concurrency"`
			Priority       *int           `json:"priority"`
			LoadFactor     *int           `json:"load_factor"`
			Status         string         `json:"status"`
			GroupIDs       *[]int64       `json:"group_ids"`
			ExpiresAt      *int64         `json:"expires_at"`
			AutoPause      *bool          `json:"auto_pause_on_expired"`
			Schedulable    *bool          `json:"schedulable"`
		}
		body, _ := json.Marshal(fields)
		if e = json.Unmarshal(body, &input); e != nil {
			return nil, infraerrors.BadRequest("SCOPED_ACCOUNT_INPUT", "请求格式无效")
		}
		if input.GroupIDs != nil {
			groups, err := scopedAdminMergeGroups(principal.Policy, resource, a.GroupIDs, *input.GroupIDs)
			if err != nil {
				return nil, err
			}
			input.GroupIDs = &groups
		}
		proxyMode, e := NormalizeAccountProxyMode(input.ProxyMode, input.ProxyID, input.RandomProxy)
		if e != nil {
			return nil, e
		}
		input.ProxyID, e = s.scopedAccountProxySelection(txctx, proxyMode, input.ProxyID)
		if e != nil {
			return nil, e
		}
		// 受限更新按已授权字段补丁合并，避免上游完整编辑语义删除未授予的连接配置。
		updated, e := s.UpdateAccount(txctx, id, &UpdateAccountInput{ProxyID: input.ProxyID, Name: input.Name, Notes: input.Notes, Credentials: input.Credentials, RateMultiplier: input.RateMultiplier, Concurrency: input.Concurrency, Priority: input.Priority, LoadFactor: input.LoadFactor, Status: input.Status, GroupIDs: input.GroupIDs, ExpiresAt: input.ExpiresAt, AutoPauseOnExpired: input.AutoPause})
		if e != nil {
			return nil, e
		}
		if input.Schedulable != nil {
			return s.SetAccountSchedulable(txctx, id, *input.Schedulable)
		}
		return updated, nil
	})
	if err != nil || !remote {
		return result, err
	}
	if action == "accounts.refresh" {
		if run == nil {
			return nil, infraerrors.BadRequest("INVALID_ACTION", "Refresh action is required")
		}
		return run(ctx, result)
	}
	if err = s.revokeBeforeDelete(ctx, result); err != nil {
		return nil, err
	}
	return s.scopedAdminTransaction(ctx, id, true, func(txctx context.Context) (*Account, error) {
		current, err := s.accountRepo.GetByID(txctx, id)
		if err != nil || current == nil || !principal.Policy.AllowsAccount(action, scopedAccountResource(current)) {
			return nil, infraerrors.NotFound("SCOPED_ACCOUNT_NOT_FOUND", "账户不存在")
		}
		return current, s.accountRepo.Delete(txctx, id)
	})
}

// scopedAdminTransaction 锁住账户行，分组更改和外部操作均须在重新验权之后执行。
func (s *adminServiceImpl) scopedAdminTransaction(ctx context.Context, id int64, deleted bool, run func(context.Context) (*Account, error)) (*Account, error) {
	if s.entClient == nil {
		return nil, fmt.Errorf("受限写入需要数据库事务")
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	txctx := dbent.NewTxContext(ctx, tx)
	if err = lockScopedAdminAccount(txctx, tx, id); err != nil {
		return nil, err
	}
	if _, err = tx.Client().ExecContext(txctx, "SELECT id FROM accounts WHERE id = $1 AND deleted_at IS NULL FOR UPDATE", id); err != nil {
		return nil, err
	}
	if _, err = tx.Client().ExecContext(txctx, "SELECT account_id FROM account_groups WHERE account_id = $1 FOR UPDATE", id); err != nil {
		return nil, err
	}
	result, err := run(txctx)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if repo, ok := s.accountRepo.(interface {
		ScopedAdminCommitted(context.Context, int64, bool)
	}); ok {
		repo.ScopedAdminCommitted(ctx, id, deleted)
	}
	return result, nil
}

// scopedAdminMergeGroups 只替换授权关联，保留调用者不可操作的既有分组。
func scopedAdminMergeGroups(policy adminaccess.Policy, resource adminaccess.Account, existing, requested []int64) ([]int64, error) {
	groups := []int64{}
	for _, id := range existing {
		if !policy.AllowsGroup("accounts.groups", resource, id) {
			groups = append(groups, id)
		}
	}
	for _, id := range requested {
		if !policy.AllowsGroup("accounts.groups", resource, id) {
			return nil, infraerrors.Forbidden("SCOPED_ACCOUNT_GROUP", "目标分组未授权")
		}
		if !slices.Contains(groups, id) {
			groups = append(groups, id)
		}
	}
	return groups, nil
}
