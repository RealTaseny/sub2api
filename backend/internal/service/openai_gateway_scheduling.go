package service

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func explicitOpenAISessionID(c *gin.Context, body []byte) string {
	if c != nil {
		if id := strings.TrimSpace(c.GetHeader("Session-Id")); id != "" {
			return id
		}
	}
	return strings.TrimSpace(gjson.GetBytes(body, "prompt_cache_key").String())
}

func openAIRequestPayloadView(body []byte) gjson.Result { return gjson.ParseBytes(body) }

// SIWCInference is prepared once per downstream request and never modified by
// retries. Model aliases may resolve differently on each selected account.
type SIWCInference struct {
	*openai.SIWCRequest
	RequestedReasoningEffort      *string
	ForceFast, ForceUltrafast     bool
	Model, MappedModel, SessionID string
	Mapping                       ChannelMappingResult
	Chat                          bool
	CodexImage                    bool
	ImageEvent                    string
	stickyKey                     string
	preferred                     map[int64]bool
}

func (s *OpenAIGatewayService) PrepareSIWCRequest(ctx context.Context, key *APIKey, body []byte, chat bool, suppliedSession string) (*SIWCInference, error) {
	strict := s.settingService != nil && s.settingService.GetOpenAISiwcStrict(ctx)
	normalize := openai.NormalizeSIWCResponses
	if chat {
		normalize = apicompat.ChatCompletionsToResponses
	}
	normalized, err := normalize(body, strict)
	if err != nil {
		return nil, err
	}
	model, _ := normalized.Body["model"].(string)
	if strings.TrimSpace(model) == "" {
		return nil, openai.InvalidSIWCParam("model", "A model is required.")
	}
	if key == nil || key.Group == nil || key.GroupID == nil || key.Group.ID != *key.GroupID || key.Group.Platform != PlatformOpenAI || !key.Group.IsActive() {
		return nil, openai.NewSIWCError(403, "group_not_available", "An active OpenAI group is required.")
	}
	if key.Group.ModelAllowlistEnabled() && !key.Group.ModelAllowlist.Allows(model) {
		return nil, openai.NewSIWCError(403, "model_not_allowed", "This model is not allowed in the selected group.")
	}
	effort, err := applySIWCEffort(normalized.Body, key.Group, model)
	if err != nil {
		return nil, openai.InvalidSIWCParam("reasoning.effort", err.Error())
	}
	in := s.SIWCModelSelection(ctx, key.Group, model)
	in.SIWCRequest = normalized
	in.RequestedReasoningEffort = effort
	in.ForceFast = key.Group.ForceOpenAIFast
	in.ForceUltrafast = key.Group.ForceOpenAIUltrafast
	in.Chat = chat
	imageToolEnabled := !chat && hasImageTool(normalized.Body)
	in.CodexImage = imageToolEnabled || (!chat && hasImageGenerationHistory(normalized.Body))
	if imageToolEnabled {
		// A tool request can name a second, independently restricted model.
		tools, _ := normalized.Body["tools"].([]any)
		for _, raw := range tools {
			tool, _ := raw.(map[string]any)
			if tool["type"] != "image_generation" {
				continue
			}
			imageModel, _ := tool["model"].(string)
			if imageModel != "" && (key.Group.ModelAllowlistEnabled() && !key.Group.ModelAllowlist.Allows(imageModel) || s.IsModelRestricted(ctx, key.Group.ID, imageModel)) {
				return nil, openai.NewSIWCError(403, "model_not_allowed", "The image model is not allowed in this group.")
			}
		}
	}
	// Separate downstream identities in the scheduler even when callers
	// explicitly supply the same upstream cache session.
	mac := hmac.New(sha256.New, s.sessionSecret[:])
	_, _ = fmt.Fprintf(mac, "key:%d", key.ID)
	session := openai.SIWCSessionID(normalized.Body, mac.Sum(nil), strings.TrimSpace(suppliedSession))
	_, _ = mac.Write([]byte("\x00" + session))
	in.SessionID = session
	in.stickyKey = hex.EncodeToString(mac.Sum(nil))
	if in.CodexImage {
		// An image follow-up can reference an item in the original Codex workspace.
		// Keep its account binding separate from the same session's SIWC turns.
		in.stickyKey = "codex-image:" + in.stickyKey
	}
	return in, nil
}

// SIWCModelSelection gives model retrieval the same account-specific routing
// as generation. An unrestricted catalog request has no specific target.
func (s *OpenAIGatewayService) SIWCModelSelection(ctx context.Context, g *Group, model string) *SIWCInference {
	if model == "" {
		return nil
	}
	mapping := s.ResolveChannelMapping(ctx, g.ID, model)
	in := &SIWCInference{Model: model, MappedModel: model, Mapping: mapping}
	if mapping.Mapped && mapping.MappedModel != "" {
		in.MappedModel = mapping.MappedModel
	}
	if ids := g.GetRoutingAccountIDs(model); len(ids) > 0 {
		in.preferred = make(map[int64]bool, len(ids))
		for _, id := range ids {
			in.preferred[id] = true
		}
	}
	return in
}

func (s *OpenAIGatewayService) BlockAccountScheduling(account *Account, until time.Time, reason string) {
	if account == nil || account.ID <= 0 {
		return
	}
	// Concurrent 429 responses may finish out of order. An older, shorter
	// reset must not overwrite a longer active cooldown.
	for {
		old, loaded := s.runtimeBlocks.LoadOrStore(account.ID, until)
		if !loaded {
			return
		}
		deadline, ok := old.(time.Time)
		if !ok || deadline.IsZero() || !until.IsZero() && !until.After(deadline) {
			return
		}
		if s.runtimeBlocks.CompareAndSwap(account.ID, old, until) {
			return
		}
	}
}

func (s *OpenAIGatewayService) ClearAccountSchedulingBlock(accountID int64) {
	s.runtimeBlocks.Delete(accountID)
}

func (s *OpenAIGatewayService) siwcEligible(a *Account) bool {
	if a == nil || !a.IsSchedulable() || !a.CanScheduleOpenAI() {
		return false
	}
	for {
		value, ok := s.runtimeBlocks.Load(a.ID)
		if !ok {
			return true
		}
		deadline, ok := value.(time.Time)
		if !ok || deadline.IsZero() || time.Now().Before(deadline) {
			return false
		}
		if s.runtimeBlocks.CompareAndDelete(a.ID, value) {
			return true
		}
	}
}

func (s *OpenAIGatewayService) siwcModelAllowed(ctx context.Context, groupID int64, a *Account, model, mapped string, mapping ChannelMappingResult) bool {
	if !a.IsModelSupported(mapped) {
		return false
	}
	billingModel := mapped
	switch mapping.BillingModelSource {
	case BillingModelSourceRequested:
		billingModel = model
	case BillingModelSourceUpstream:
		billingModel = a.GetMappedModel(mapped)
	}
	return !s.IsModelRestricted(ctx, groupID, billingModel)
}

// SelectSIWCAccount scopes both discovery and inference to the authenticated
// group. A nil inference requests discovery and carries no sticky binding.
func (s *OpenAIGatewayService) SelectSIWCAccount(ctx context.Context, groupID int64, in *SIWCInference, excluded map[int64]bool) (*AccountSelectionResult, error) {
	if groupID <= 0 {
		return nil, ErrNoAvailableAccounts
	}
	var accounts []Account
	var err error
	if s.schedulerSnapshot != nil {
		accounts, _, err = s.schedulerSnapshot.ListSchedulableAccounts(ctx, &groupID, PlatformOpenAI, false)
	} else {
		accounts, err = s.accountRepo.ListSchedulableByGroupIDAndPlatform(ctx, groupID, PlatformOpenAI)
	}
	if err != nil {
		return nil, err
	}
	modelFiltered := false
	candidates := make([]*Account, 0, len(accounts))
	slots := make([]AccountWithConcurrency, 0, len(accounts))
	for i := range accounts {
		a := &accounts[i]
		if excluded[a.ID] || !s.siwcEligible(a) || !s.cfg.UsesSharedSimpleModePool() && !a.matchesSchedulingGroup(&groupID) {
			continue
		}
		if in != nil && in.CodexImage && !a.HasCodexReady() {
			continue
		}
		if in != nil && !s.siwcModelAllowed(ctx, groupID, a, in.Model, in.MappedModel, in.Mapping) {
			modelFiltered = true
			continue
		}
		candidates = append(candidates, a)
		slots = append(slots, AccountWithConcurrency{ID: a.ID, MaxConcurrency: a.EffectiveLoadFactor()})
	}
	if len(candidates) == 0 {
		if modelFiltered {
			return nil, siwcMissingModelError()
		}
		if in != nil && in.CodexImage {
			return nil, openai.NewSIWCError(503, "codex_login_required", "No available account has Codex authorization for images.")
		}
		return nil, ErrNoAvailableAccounts
	}
	var sticky int64
	if s.cache != nil && in != nil && in.stickyKey != "" {
		sticky, _ = s.cache.GetSessionAccountID(ctx, groupID, in.stickyKey)
	}
	var loads map[int64]*AccountLoadInfo
	if s.concurrencyService != nil && len(candidates) > 1 {
		loads, _ = s.concurrencyService.GetAccountsLoadBatch(ctx, slots)
	}
	score := func(a *Account) int {
		if load := loads[a.ID]; load != nil {
			return load.LoadRate
		}
		return 0
	}
	groupPriority := func(a *Account) int {
		for _, binding := range a.AccountGroups {
			if binding.GroupID == groupID {
				return binding.Priority
			}
		}
		return 0
	}
	// Prefer the configured model route, then full SIWC accounts before
	// codex_only fallbacks, and then a usable sticky account. Slot acquisition is
	// authoritative; if busy, try other accounts before waiting.
	slices.SortStableFunc(candidates, func(a, b *Account) int {
		if in != nil && in.preferred[a.ID] != in.preferred[b.ID] {
			if in.preferred[a.ID] {
				return -1
			}
			return 1
		}
		if (in == nil || !in.CodexImage) && a.IsCodexOnly() != b.IsCodexOnly() {
			if !a.IsCodexOnly() {
				return -1
			}
			return 1
		}
		if a.ID == sticky && b.ID != sticky {
			return -1
		}
		if b.ID == sticky && a.ID != sticky {
			return 1
		}
		if v := cmp.Compare(groupPriority(a), groupPriority(b)); v != 0 {
			return v
		}
		if v := cmp.Compare(a.Priority, b.Priority); v != 0 {
			return v
		}
		if v := cmp.Compare(score(a), score(b)); v != 0 {
			return v
		}
		if a.LastUsedAt == nil && b.LastUsedAt != nil {
			return -1
		}
		if b.LastUsedAt == nil && a.LastUsedAt != nil {
			return 1
		}
		if a.LastUsedAt != nil {
			return a.LastUsedAt.Compare(*b.LastUsedAt)
		}
		return 0
	})
	var waiting *Account
	for _, a := range candidates {
		if s.schedulerSnapshot != nil {
			current, err := s.schedulerSnapshot.hydrateSelectedAccount(ctx, &groupID, a)
			if err != nil || !s.siwcEligible(current) || current.ID != a.ID {
				continue
			}
			if in != nil && in.CodexImage && !current.HasCodexReady() {
				continue
			}
			if in != nil && !s.siwcModelAllowed(ctx, groupID, current, in.Model, in.MappedModel, in.Mapping) {
				continue
			}
			a = current
		}
		if !s.cfg.UsesSharedSimpleModePool() && !a.matchesSchedulingGroup(&groupID) {
			continue
		}
		if waiting == nil {
			waiting = a
		}
		if s.concurrencyService == nil {
			break
		}
		result, err := s.concurrencyService.AcquireAccountSlot(ctx, a.ID, a.Concurrency)
		if err != nil {
			return nil, err
		}
		if result.Acquired {
			return &AccountSelectionResult{Account: a, Acquired: true, ReleaseFunc: result.ReleaseFunc}, nil
		}
	}
	if waiting == nil {
		return nil, ErrNoAvailableAccounts
	}
	return &AccountSelectionResult{Account: waiting}, nil
}

func (s *OpenAIGatewayService) BindSIWCSession(ctx context.Context, groupID int64, in *SIWCInference, accountID int64) {
	if s.cache != nil && in != nil && in.stickyKey != "" {
		_ = s.cache.SetSessionAccountID(ctx, groupID, in.stickyKey, accountID, stickySessionTTL)
	}
}
