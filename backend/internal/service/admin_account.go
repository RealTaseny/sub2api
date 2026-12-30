package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

// Account management implementations
func (s *adminServiceImpl) ListAccounts(ctx context.Context, page, pageSize int, platform, accountType, status, search string, groupID int64, sortBy, sortOrder string) ([]Account, int64, error) {
	if groupID > 0 {
		if err := s.ValidateAccountGroupBindings(ctx, []int64{groupID}); err != nil {
			return nil, 0, err
		}
	}
	params := pagination.PaginationParams{Page: page, PageSize: pageSize, SortBy: sortBy, SortOrder: sortOrder}
	accounts, result, err := s.accountRepo.ListWithFilters(ctx, params, platform, accountType, status, search, groupID)
	if err != nil {
		return nil, 0, err
	}
	return accounts, result.Total, nil
}

func (s *adminServiceImpl) GetAccount(ctx context.Context, id int64) (*Account, error) {
	return s.accountRepo.GetByID(ctx, id)
}

func (s *adminServiceImpl) GetAccountsByIDs(ctx context.Context, ids []int64) ([]*Account, error) {
	if len(ids) == 0 {
		return []*Account{}, nil
	}

	accounts, err := s.accountRepo.GetByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to get accounts by IDs: %w", err)
	}

	return accounts, nil
}

const maxAccountNameRunes = 100

// ValidateSIWCMetadata permits only the account's public model aliases. Neither
// a token nor a registration claim is accepted by generic account mutations.
func ValidateSIWCMetadata(credentials, extra map[string]any) error {
	if len(extra) > 0 {
		return infraerrors.BadRequest("MANAGED_ACCOUNT_FIELDS", "Account state is managed by the server")
	}
	for key, value := range credentials {
		if key != "model_mapping" {
			return infraerrors.BadRequest("MANAGED_CREDENTIAL", "Use Sign in with ChatGPT to manage credentials")
		}
		if value == nil {
			continue
		}
		mapping, ok := value.(map[string]any)
		if !ok {
			return infraerrors.BadRequest("INVALID_MAPPING", "model_mapping must be an object")
		}
		for alias, target := range mapping {
			model, ok := target.(string)
			if !ok || strings.TrimSpace(model) == "" || strings.TrimSpace(alias) == "" {
				return infraerrors.BadRequest("INVALID_MAPPING", "Model names must be non-empty strings")
			}
		}
	}
	return nil
}

func validateAccountLimits(concurrency, priority, load *int, rate *float64) error {
	if (concurrency != nil && *concurrency < 0) || (priority != nil && *priority < 0) || (rate != nil && *rate < 0) || (load != nil && (*load < 0 || *load > 10000)) {
		return infraerrors.BadRequest("INVALID_ACCOUNT_LIMIT", "Invalid concurrency, priority, load or rate multiplier")
	}
	return nil
}

// Migration 255 picks the first free numbered name only when the canonical
// name was already occupied. A custom or ambiguous group must be selected explicitly.
var numberedOpenAIDefault = regexp.MustCompile(`^openai-default-[1-9][0-9]*$`)

func defaultSIWCGroups(groups []Group) []int64 {
	var candidates []int64
	for i := range groups {
		group := &groups[i]
		if !isActiveOpenAIGroup(group) {
			continue
		}
		if group.Name == "openai-default" {
			return []int64{group.ID}
		}
		if numberedOpenAIDefault.MatchString(group.Name) {
			candidates = append(candidates, group.ID)
		}
	}
	if len(candidates) == 1 {
		return candidates
	}
	return nil
}

func (s *adminServiceImpl) CreateAccount(ctx context.Context, input *CreateAccountInput) (*Account, error) {
	if input == nil || input.Platform != PlatformOpenAI || input.Type != AccountTypeOAuth {
		return nil, infraerrors.BadRequest("INVALID_ACCOUNT", "Only OpenAI SIWC accounts are supported")
	}
	if err := validateAccountLimits(&input.Concurrency, &input.Priority, input.LoadFactor, input.RateMultiplier); err != nil {
		return nil, err
	}
	if len(input.GroupIDs) == 0 && !input.SkipDefaultGroupBind {
		groups, err := s.groupRepo.ListActiveByPlatform(ctx, PlatformOpenAI)
		if err != nil {
			return nil, err
		}
		input.GroupIDs = defaultSIWCGroups(groups)
	}
	if err := s.ValidateAccountGroupBindings(ctx, input.GroupIDs); err != nil {
		return nil, err
	}
	account := &Account{
		Name: strings.TrimSpace(input.Name), Notes: normalizeAccountNotes(input.Notes),
		Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: input.Credentials,
		Extra:   map[string]any{"admin_paused": input.Extra["admin_paused"] == true},
		ProxyID: input.ProxyID, Concurrency: input.Concurrency, Priority: input.Priority,
		AutoPauseOnExpired: input.AutoPauseOnExpired == nil || *input.AutoPauseOnExpired,
		RateMultiplier:     input.RateMultiplier, LoadFactor: input.LoadFactor,
	}
	if account.Name == "" || utf8.RuneCountInString(account.Name) > maxAccountNameRunes {
		return nil, infraerrors.BadRequest("INVALID_NAME", "Invalid account name")
	}
	if input.ExpiresAt != nil && *input.ExpiresAt > 0 {
		ts := time.Unix(*input.ExpiresAt, 0)
		account.ExpiresAt = &ts
	}
	if account.Credentials == nil {
		account.Credentials = make(map[string]any)
	}
	state := account.GetCredential("siwc_state")
	switch state {
	case "ready", "consent_required":
		account.Extra["siwc_migration_state"] = "enrolled"
	case "codex_only":
		if account.GetCredential("codex_state") != "ready" {
			return nil, ErrSIWCNotReady
		}
		account.Extra["siwc_migration_state"] = "codex_only"
	case "", "reauth_required":
		state = "reauth_required"
		account.Credentials["siwc_state"] = state
		account.Extra["siwc_migration_state"] = "unregistered"
	default:
		return nil, ErrSIWCNotReady
	}
	account.Status = StatusActive
	account.Schedulable = account.Extra["admin_paused"] != true
	if state != "ready" && state != "codex_only" {
		account.Schedulable = false
		account.Status = StatusError
		account.ErrorMessage = state
	}
	groups := make([]AccountGroup, 0, len(input.GroupIDs))
	for _, id := range input.GroupIDs {
		groups = append(groups, AccountGroup{GroupID: id, Priority: 1})
	}
	if err := s.accountCreationRepo.CreateWithAccountGroups(ctx, account, groups); err != nil {
		return nil, err
	}
	return account, nil
}

func (s *adminServiceImpl) UpdateAccount(ctx context.Context, id int64, input *UpdateAccountInput) (*Account, error) {
	if err := ValidateSIWCMetadata(input.Credentials, input.Extra); err != nil {
		return nil, err
	}
	if err := validateAccountLimits(input.Concurrency, input.Priority, input.LoadFactor, input.RateMultiplier); err != nil {
		return nil, err
	}
	a, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !a.IsOpenAIOAuth() || (input.Type != "" && input.Type != AccountTypeOAuth) {
		return nil, ErrSIWCNotReady
	}
	if input.GroupIDs != nil {
		if err := s.ValidateAccountGroupBindings(ctx, *input.GroupIDs); err != nil {
			return nil, err
		}
	}
	if input.Name != "" {
		input.Name = strings.TrimSpace(input.Name)
		if input.Name == "" || utf8.RuneCountInString(input.Name) > maxAccountNameRunes {
			return nil, infraerrors.BadRequest("INVALID_NAME", "Invalid account name")
		}
		a.Name = input.Name
	}
	if input.Notes != nil {
		a.Notes = normalizeAccountNotes(input.Notes)
	}
	if input.ProxyID != nil {
		a.ProxyID = input.ProxyID
		if *input.ProxyID == 0 {
			a.ProxyID = nil
		}
	}
	if input.Concurrency != nil {
		a.Concurrency = *input.Concurrency
	}
	if input.Priority != nil {
		a.Priority = *input.Priority
	}
	if input.LoadFactor != nil {
		a.LoadFactor = input.LoadFactor
		if *input.LoadFactor == 0 {
			a.LoadFactor = nil
		}
	}
	if input.Status != "" {
		a.Status = input.Status
	}
	if input.AutoPauseOnExpired != nil {
		a.AutoPauseOnExpired = *input.AutoPauseOnExpired
	}
	if input.ExpiresAt != nil {
		a.ExpiresAt = nil
		if *input.ExpiresAt > 0 {
			t := time.Unix(*input.ExpiresAt, 0)
			a.ExpiresAt = &t
		}
	}
	mapping, editMapping := input.Credentials["model_mapping"]
	if editMapping {
		a.Credentials = maps.Clone(a.Credentials)
		if a.Credentials == nil {
			a.Credentials = make(map[string]any)
		}
		a.Credentials["model_mapping"] = mapping
	}
	settings := AccountMetadataPatch{
		GroupIDs:              input.GroupIDs,
		RateMultiplier:        input.RateMultiplier,
		SetName:               input.Name != "",
		SetNotes:              input.Notes != nil,
		SetMapping:            editMapping,
		SetStatus:             input.Status != "",
		SetProxy:              input.ProxyID != nil,
		SetConcurrency:        input.Concurrency != nil,
		SetPriority:           input.Priority != nil,
		SetAutoPauseOnExpired: input.AutoPauseOnExpired != nil,
		SetLoadFactor:         input.LoadFactor != nil,
		SetExpiresAt:          input.ExpiresAt != nil,
	}
	if err := s.accountMetadataRepo.UpdateAccountMetadata(ctx, a, settings); err != nil {
		return nil, err
	}
	return s.accountRepo.GetByID(ctx, id)
}

func (s *adminServiceImpl) UpdateAccountExtra(ctx context.Context, id int64, updates map[string]any) error {
	return s.accountRepo.UpdateExtra(ctx, id, updates)
}

func (s *adminServiceImpl) DeleteAccount(ctx context.Context, id int64) error {
	a, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.revokeBeforeDelete(ctx, a); err != nil {
		return err
	}
	return s.accountRepo.Delete(ctx, id)
}

func (s *adminServiceImpl) revokeBeforeDelete(ctx context.Context, a *Account) error {
	if a.IsOpenAIOAuth() && s.openaiOAuthService != nil && a.GetCredential("ext_agent_host_id") != "" {
		if err := s.openaiOAuthService.RevokeAccountTokens(ctx, a, true); err != nil {
			// Account removal still clears local credentials if the issuer or
			// its credential lock is unavailable. Never swallow a failed scope check.
			if errors.Is(err, ErrAccountNotFound) {
				return err
			}
			s.openaiOAuthService.refresh.invalidate(ctx, a)
			slog.Warn("upstream SIWC revocation failed during account deletion", "account_id", a.ID)
		}
	}
	return nil
}

func (s *adminServiceImpl) SetAccountSchedulable(ctx context.Context, id int64, enabled bool) (*Account, error) {
	if err := s.accountRepo.SetSchedulable(ctx, id, enabled); err != nil {
		return nil, err
	}
	return s.accountRepo.GetByID(ctx, id)
}

func (s *adminServiceImpl) SetAccountError(ctx context.Context, id int64, message string) error {
	return s.accountRepo.SetError(ctx, id, message)
}

func (s *adminServiceImpl) resolveBulkUpdateTargetIDs(ctx context.Context, filters *BulkUpdateAccountFilters) ([]int64, error) {
	if filters == nil {
		return nil, nil
	}

	groupID := int64(0)
	switch strings.TrimSpace(filters.Group) {
	case "":
	case "ungrouped":
		groupID = AccountListGroupUngrouped
	default:
		parsedGroupID, err := strconv.ParseInt(strings.TrimSpace(filters.Group), 10, 64)
		if err != nil || parsedGroupID <= 0 {
			return nil, infraerrors.BadRequest("INVALID_GROUP_FILTER", "Invalid group filter")
		}
		groupID = parsedGroupID
	}

	const pageSize = 500
	page := 1
	accountIDs := make([]int64, 0, pageSize)

	for {
		accounts, total, err := s.ListAccounts(
			ctx,
			page,
			pageSize,
			filters.Platform,
			filters.Type,
			filters.Status,
			filters.Search,
			groupID,
			"",
			"",
		)
		if err != nil {
			return nil, err
		}
		for _, account := range accounts {
			accountIDs = append(accountIDs, account.ID)
		}
		if int64(len(accountIDs)) >= total || len(accounts) == 0 {
			return accountIDs, nil
		}
		page++
	}
}

func (s *adminServiceImpl) RevertAccountProxyFallback(ctx context.Context, id int64) error {
	return s.accountRepo.RevertProxyFallback(ctx, id)
}

// ValidateAccountGroupBindings is the shared fail-closed policy boundary for
// every account path that accepts explicit group bindings.
func (s *adminServiceImpl) ValidateAccountGroupBindings(ctx context.Context, groupIDs []int64) error {
	if len(groupIDs) == 0 {
		return nil
	}
	if s.groupRepo == nil {
		return errors.New("group repository not configured")
	}
	seen := make(map[int64]struct{}, len(groupIDs))
	for _, groupID := range groupIDs {
		if groupID <= 0 {
			return fmt.Errorf("get group: %w", ErrGroupNotFound)
		}
		if _, ok := seen[groupID]; ok {
			return infraerrors.BadRequest("DUPLICATE_ACCOUNT_GROUP", "Duplicate account group")
		}
		seen[groupID] = struct{}{}
		group, err := s.groupRepo.GetByIDLite(ctx, groupID)
		if err != nil {
			return fmt.Errorf("get group: %w", err)
		}
		if !isActiveOpenAIGroup(group) {
			return infraerrors.BadRequest("INVALID_ACCOUNT_GROUP", "Account groups must be active OpenAI groups")
		}
	}
	return nil
}
func (s *adminServiceImpl) ClearAccountError(ctx context.Context, id int64) (*Account, error) {
	current, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !current.CanScheduleOpenAI() || current.ErrorMessage == "chatgpt_client_rejected" {
		return nil, ErrSIWCNotReady
	}
	if err := s.accountRepo.ClearError(ctx, id); err != nil {
		return nil, err
	}
	if err := s.accountRepo.ClearRateLimit(ctx, id); err != nil {
		return nil, err
	}
	if err := s.accountRepo.ClearModelRateLimits(ctx, id); err != nil {
		return nil, err
	}
	if err := s.accountRepo.ClearTempUnschedulable(ctx, id); err != nil {
		return nil, err
	}
	account, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	AfterAccountCommit(ctx, func(context.Context) {
		if s.runtimeBlocker != nil {
			s.runtimeBlocker.ClearAccountSchedulingBlock(id)
		}

	})
	return account, nil
}

// BulkUpdateAccounts updates multiple accounts in one request.
// Only model aliases can be changed in the credential map.
func (s *adminServiceImpl) BulkUpdateAccounts(ctx context.Context, input *BulkUpdateAccountsInput) (*BulkUpdateAccountsResult, error) {
	if err := ValidateSIWCMetadata(input.Credentials, input.Extra); err != nil {
		return nil, err
	}
	if err := validateAccountLimits(input.Concurrency, input.Priority, input.LoadFactor, input.RateMultiplier); err != nil {
		return nil, err
	}
	if input.Name != "" {
		input.Name = strings.TrimSpace(input.Name)
		if input.Name == "" || utf8.RuneCountInString(input.Name) > maxAccountNameRunes {
			return nil, infraerrors.BadRequest("INVALID_NAME", "Invalid account name")
		}
	}
	if len(input.AccountIDs) == 0 && input.Filters != nil {
		accountIDs, err := s.resolveBulkUpdateTargetIDs(ctx, input.Filters)
		if err != nil {
			return nil, err
		}
		input.AccountIDs = accountIDs
	}

	result := &BulkUpdateAccountsResult{
		SuccessIDs: make([]int64, 0, len(input.AccountIDs)),
		FailedIDs:  make([]int64, 0, len(input.AccountIDs)),
		Results:    make([]BulkUpdateAccountResult, 0, len(input.AccountIDs)),
	}

	if len(input.AccountIDs) == 0 {
		return result, nil
	}
	if input.GroupIDs != nil {
		if err := s.ValidateAccountGroupBindings(ctx, *input.GroupIDs); err != nil {
			return nil, err
		}
	}
	targets, err := s.accountRepo.GetByIDs(ctx, input.AccountIDs)
	if err != nil {
		return nil, err
	}
	if len(targets) != len(input.AccountIDs) {
		return nil, ErrAccountNotFound
	}
	for _, a := range targets {
		siwcState := a.GetCredential("siwc_state")
		if !a.IsOpenAIOAuth() ||
			(input.Schedulable != nil && *input.Schedulable && !a.CanScheduleOpenAI()) ||
			(input.Status == StatusActive && siwcState != "ready" && siwcState != "codex_only") {
			return nil, ErrSIWCNotReady
		}
	}
	updates := AccountBulkUpdate{ProxyID: input.ProxyID, Concurrency: input.Concurrency, Priority: input.Priority, RateMultiplier: input.RateMultiplier, LoadFactor: input.LoadFactor, Schedulable: input.Schedulable, Credentials: input.Credentials}
	if input.Name != "" {
		updates.Name = &input.Name
	}
	if input.Status != "" {
		updates.Status = &input.Status
	}
	if _, err := s.accountRepo.BulkUpdate(ctx, input.AccountIDs, updates); err != nil {
		return nil, err
	}
	// Handle group bindings per account (requires individual operations).
	for _, accountID := range input.AccountIDs {
		entry := BulkUpdateAccountResult{AccountID: accountID}

		if input.GroupIDs != nil {
			if err := s.accountRepo.BindGroups(ctx, accountID, *input.GroupIDs); err != nil {
				entry.Success = false
				entry.Error = err.Error()
				result.Failed++
				result.FailedIDs = append(result.FailedIDs, accountID)
				result.Results = append(result.Results, entry)
				continue
			}
		}

		entry.Success = true
		result.Success++
		result.SuccessIDs = append(result.SuccessIDs, accountID)
		result.Results = append(result.Results, entry)
	}

	return result, nil
}
