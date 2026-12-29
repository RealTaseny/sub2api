//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

func ptrString[T ~string](v T) *string {
	s := string(v)
	return &s
}

// groupRepoStubForAdmin 用于测试 AdminService 的 GroupRepository Stub
type groupRepoStubForAdmin struct {
	created  *Group // 记录 Create 调用的参数
	updated  *Group // 记录 Update 调用的参数
	getByID  *Group // GetByID 返回值
	getErr   error  // GetByID 返回的错误
	createID int64

	getByIDByID map[int64]*Group

	deleteAccountGroupsByGroupIDFn func(groupID int64) (int64, error)
	bindAccountsToGroupFn          func(groupID int64, accountIDs []int64) error
	getAccountIDsByGroupIDsFn      func(groupIDs []int64) ([]int64, error)

	listWithFiltersCalls       int
	listWithFiltersParams      pagination.PaginationParams
	listWithFiltersPlatform    string
	listWithFiltersStatus      string
	listWithFiltersSearch      string
	listWithFiltersIsExclusive *bool
	listWithFiltersGroups      []Group
	listWithFiltersResult      *pagination.PaginationResult
	listWithFiltersErr         error
}

func (s *groupRepoStubForAdmin) Create(_ context.Context, g *Group) error {
	if s.createID > 0 {
		g.ID = s.createID
	}
	s.created = g
	return nil
}

func (s *groupRepoStubForAdmin) Update(_ context.Context, g *Group) error {
	s.updated = g
	return nil
}

func (s *groupRepoStubForAdmin) GetByID(_ context.Context, id int64) (*Group, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	if s.getByIDByID != nil {
		if group, ok := s.getByIDByID[id]; ok {
			return group, nil
		}
		return nil, ErrGroupNotFound
	}
	return s.getByID, nil
}

func (s *groupRepoStubForAdmin) GetByIDLite(_ context.Context, id int64) (*Group, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	if s.getByIDByID != nil {
		if group, ok := s.getByIDByID[id]; ok {
			return group, nil
		}
		return nil, ErrGroupNotFound
	}
	return s.getByID, nil
}

func (s *groupRepoStubForAdmin) Delete(_ context.Context, _ int64) error {
	panic("unexpected Delete call")
}

func (s *groupRepoStubForAdmin) DeleteCascade(_ context.Context, _ int64) ([]int64, error) {
	panic("unexpected DeleteCascade call")
}

func (s *groupRepoStubForAdmin) DeleteCascadeIfEmpty(_ context.Context, _ int64) ([]int64, error) {
	panic("unexpected DeleteCascadeIfEmpty call")
}

func (s *groupRepoStubForAdmin) List(_ context.Context, _ pagination.PaginationParams) ([]Group, *pagination.PaginationResult, error) {
	panic("unexpected List call")
}

func (s *groupRepoStubForAdmin) ListWithFilters(_ context.Context, params pagination.PaginationParams, platform, status, search string, isExclusive *bool) ([]Group, *pagination.PaginationResult, error) {
	s.listWithFiltersCalls++
	s.listWithFiltersParams = params
	s.listWithFiltersPlatform = platform
	s.listWithFiltersStatus = status
	s.listWithFiltersSearch = search
	s.listWithFiltersIsExclusive = isExclusive

	if s.listWithFiltersErr != nil {
		return nil, nil, s.listWithFiltersErr
	}

	result := s.listWithFiltersResult
	if result == nil {
		result = &pagination.PaginationResult{
			Total:    int64(len(s.listWithFiltersGroups)),
			Page:     params.Page,
			PageSize: params.PageSize,
		}
	}

	return s.listWithFiltersGroups, result, nil
}

func (s *groupRepoStubForAdmin) ListBindableWithFilters(ctx context.Context, params pagination.PaginationParams, platform, status, search string, isExclusive *bool) ([]Group, *pagination.PaginationResult, error) {
	return s.ListWithFilters(ctx, params, platform, status, search, isExclusive)
}

func TestAdminServiceSimpleModeValidatesRequestedGroupIDsDirectly(t *testing.T) {
	groups := make(map[int64]*Group, 1002)
	for id := int64(1); id <= 1001; id++ {
		groups[id] = &Group{ID: id, Platform: PlatformOpenAI, Status: StatusActive}
	}
	groups[1002] = &Group{ID: 1002, Platform: "retired"}
	svc := &adminServiceImpl{cfg: &config.Config{RunMode: config.RunModeSimple}, groupRepo: &groupRepoStubForAdmin{getByIDByID: groups}}

	require.Error(t, svc.ValidateAccountGroupBindings(context.Background(), []int64{1, 1002}))
	require.ErrorIs(t, svc.ValidateAccountGroupBindings(context.Background(), []int64{1, 2000}), ErrGroupNotFound)
	require.NoError(t, svc.ValidateAccountGroupBindings(context.Background(), []int64{1, 1001}))
}

func TestAdminServiceSimpleModeRejectsDirectRetiredGroupAccess(t *testing.T) {
	repo := &groupRepoStubForAdmin{getByID: &Group{ID: 9, Platform: "retired"}}
	svc := &adminServiceImpl{cfg: &config.Config{RunMode: config.RunModeSimple}, groupRepo: repo, emptyGroupDeleteRepo: repo}

	_, err := svc.GetGroup(context.Background(), 9)
	require.Error(t, err)
	_, err = svc.UpdateGroup(context.Background(), 9, &UpdateGroupInput{})
	require.Error(t, err)
	require.Nil(t, repo.updated)
	require.Error(t, svc.DeleteGroupIfEmpty(context.Background(), 9))
}

func TestAdminServiceSimpleModeRejectsAccountListRetiredFilter(t *testing.T) {
	repo := &groupRepoStubForAdmin{getByID: &Group{ID: 9, Platform: "retired"}}
	svc := &adminServiceImpl{cfg: &config.Config{RunMode: config.RunModeSimple}, groupRepo: repo}
	_, _, err := svc.ListAccounts(context.Background(), 1, 20, "", "", "", "", 9, "", "")
	require.Error(t, err)
}

func TestAdminServiceSimpleModeRejectsAdvancedGroupOperationsDirectly(t *testing.T) {
	svc := &adminServiceImpl{cfg: &config.Config{RunMode: config.RunModeSimple}}
	tests := []struct {
		name string
		call func() error
	}{
		{"duplicate", func() error { _, err := svc.DuplicateGroup(context.Background(), 1, "admin:1", "key"); return err }},
		{"recover duplicate", func() error {
			_, err := svc.RecoverDuplicateGroup(context.Background(), 1, "admin:1", "key")
			return err
		}},
		{"get multipliers", func() error { _, err := svc.GetGroupRateMultipliers(context.Background(), 1); return err }},
		{"clear multipliers", func() error { return svc.ClearGroupRateMultipliers(context.Background(), 1) }},
		{"set multipliers", func() error { return svc.BatchSetGroupRateMultipliers(context.Background(), 1, nil) }},
		{"clear rpm overrides", func() error { return svc.ClearGroupRPMOverrides(context.Background(), 1) }},
		{"set rpm overrides", func() error { return svc.BatchSetGroupRPMOverrides(context.Background(), 1, nil) }},
		{"sort", func() error { return svc.UpdateGroupSortOrders(context.Background(), nil) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			require.Error(t, err)
			require.Equal(t, "SIMPLE_MODE_OPERATION_UNSUPPORTED", infraerrors.Reason(err))
		})
	}
}

func TestAdminServiceSimpleModeRejectsRetiredCreateAndConversionDirectly(t *testing.T) {
	svc := &adminServiceImpl{cfg: &config.Config{RunMode: config.RunModeSimple}}
	_, err := svc.CreateGroup(context.Background(), &CreateGroupInput{Platform: "retired", RateMultiplier: 1})
	require.Error(t, err)

	repo := &groupRepoStubForAdmin{getByID: &Group{ID: 1, Platform: PlatformOpenAI}}
	svc.groupRepo = repo
	_, err = svc.UpdateGroup(context.Background(), 1, &UpdateGroupInput{Platform: "retired"})
	require.Error(t, err)
	require.Nil(t, repo.updated)
}

func TestAdminServiceSimpleModeListUsesRepositoryFilteredTotal(t *testing.T) {
	repo := &groupRepoStubForAdmin{
		listWithFiltersGroups: []Group{{ID: 2, Platform: PlatformOpenAI}},
		listWithFiltersResult: &pagination.PaginationResult{Total: 11, Page: 2, PageSize: 1},
	}
	svc := &adminServiceImpl{cfg: &config.Config{RunMode: config.RunModeSimple}, groupRepo: repo}
	groups, total, err := svc.ListGroups(context.Background(), 2, 1, "", "", "", nil, "id", "asc")
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.EqualValues(t, 11, total)
}

func (s *groupRepoStubForAdmin) ListActive(_ context.Context) ([]Group, error) {
	panic("unexpected ListActive call")
}

func (s *groupRepoStubForAdmin) ListActiveByPlatform(_ context.Context, _ string) ([]Group, error) {
	panic("unexpected ListActiveByPlatform call")
}

func (s *groupRepoStubForAdmin) ExistsByName(_ context.Context, _ string) (bool, error) {
	panic("unexpected ExistsByName call")
}

func (s *groupRepoStubForAdmin) GetAccountCount(_ context.Context, _ int64) (int64, int64, error) {
	panic("unexpected GetAccountCount call")
}

func (s *groupRepoStubForAdmin) DeleteAccountGroupsByGroupID(_ context.Context, groupID int64) (int64, error) {
	if s.deleteAccountGroupsByGroupIDFn != nil {
		return s.deleteAccountGroupsByGroupIDFn(groupID)
	}
	panic("unexpected DeleteAccountGroupsByGroupID call")
}

func (s *groupRepoStubForAdmin) BindAccountsToGroup(_ context.Context, groupID int64, accountIDs []int64) error {
	if s.bindAccountsToGroupFn != nil {
		return s.bindAccountsToGroupFn(groupID, accountIDs)
	}
	panic("unexpected BindAccountsToGroup call")
}

func (s *groupRepoStubForAdmin) GetAccountIDsByGroupIDs(_ context.Context, groupIDs []int64) ([]int64, error) {
	if s.getAccountIDsByGroupIDsFn != nil {
		return s.getAccountIDsByGroupIDsFn(groupIDs)
	}
	panic("unexpected GetAccountIDsByGroupIDs call")
}

func (s *groupRepoStubForAdmin) UpdateSortOrders(_ context.Context, _ []GroupSortOrderUpdate) error {
	return nil
}

func TestAdminService_CreateGroup_RejectsTimePricing(t *testing.T) {
	repo := &groupRepoStubForAdmin{createID: 51}
	svc := &adminServiceImpl{groupRepo: repo}

	_, err := svc.CreateGroup(context.Background(), &CreateGroupInput{
		Name:           "time-pricing-group",
		Platform:       PlatformOpenAI,
		RateMultiplier: 1,
		ModelPricing: []ChannelModelPricing{{
			Platform:    PlatformOpenAI,
			Models:      []string{"gpt-5"},
			BillingMode: BillingModeToken,
			TimePricing: validTimePricingForTest(),
		}},
	})

	require.Error(t, err)
	appErr := infraerrors.FromError(err)
	require.Equal(t, int32(http.StatusBadRequest), appErr.Code)
	require.Equal(t, "GROUP_MODEL_TIME_PRICING_UNSUPPORTED", appErr.Reason)
	require.Nil(t, repo.created)
}

func TestAdminService_UpdateGroup_RejectsTimePricing(t *testing.T) {
	existing := &Group{ID: 1, Name: "existing", Platform: PlatformOpenAI, Status: StatusActive}
	repo := &groupRepoStubForAdmin{getByID: existing}
	svc := &adminServiceImpl{groupRepo: repo}
	pricing := []ChannelModelPricing{{
		Platform:    PlatformOpenAI,
		Models:      []string{"gpt-5"},
		BillingMode: BillingModeToken,
		TimePricing: validTimePricingForTest(),
	}}

	_, err := svc.UpdateGroup(context.Background(), existing.ID, &UpdateGroupInput{ModelPricing: &pricing})

	require.Error(t, err)
	appErr := infraerrors.FromError(err)
	require.Equal(t, int32(http.StatusBadRequest), appErr.Code)
	require.Equal(t, "GROUP_MODEL_TIME_PRICING_UNSUPPORTED", appErr.Reason)
	require.Nil(t, repo.updated)
}

func TestNormalizeGroupModelPricing_NormalizesEmptyTimePricing(t *testing.T) {
	pricing, err := normalizeGroupModelPricing(PlatformOpenAI, []ChannelModelPricing{{
		Models:      []string{"gpt-5"},
		BillingMode: BillingModeToken,
		TimePricing: &ChannelTimePricing{Timezone: "Asia/Shanghai"},
	}})

	require.NoError(t, err)
	require.Len(t, pricing, 1)
	require.Nil(t, pricing[0].TimePricing)
}

func TestAdminService_ListGroups_PassesSortParams(t *testing.T) {
	repo := &groupRepoStubForAdmin{
		listWithFiltersGroups: []Group{{ID: 1, Name: "g1"}},
	}
	svc := &adminServiceImpl{groupRepo: repo}

	_, _, err := svc.ListGroups(context.Background(), 3, 25, PlatformOpenAI, StatusActive, "needle", nil, "account_count", "ASC")
	require.NoError(t, err)
	require.Equal(t, pagination.PaginationParams{
		Page:      3,
		PageSize:  25,
		SortBy:    "account_count",
		SortOrder: "ASC",
	}, repo.listWithFiltersParams)
}

func TestAdminService_UpdateGroup_LimitFieldsPartialUpdate(t *testing.T) {
	daily, weekly, monthly := 10.0, 20.0, 30.0
	existingGroup := &Group{
		ID:              1,
		Name:            "existing-group",
		Platform:        PlatformOpenAI,
		Status:          StatusActive,
		DailyLimitUSD:   &daily,
		WeeklyLimitUSD:  &weekly,
		MonthlyLimitUSD: &monthly,
	}
	repo := &groupRepoStubForAdmin{getByID: existingGroup}
	svc := &adminServiceImpl{groupRepo: repo}

	t.Run("non-quota update preserves all limits", func(t *testing.T) {
		description := "updated"
		group, err := svc.UpdateGroup(context.Background(), existingGroup.ID, &UpdateGroupInput{Description: &description})
		require.NoError(t, err)
		require.Equal(t, 10.0, *group.DailyLimitUSD)
		require.Equal(t, 20.0, *group.WeeklyLimitUSD)
		require.Equal(t, 30.0, *group.MonthlyLimitUSD)
	})

	t.Run("explicit changes and unlimited clear only touched limits", func(t *testing.T) {
		newDaily, unlimited := 15.0, -1.0
		group, err := svc.UpdateGroup(context.Background(), existingGroup.ID, &UpdateGroupInput{
			DailyLimitUSD:  &newDaily,
			WeeklyLimitUSD: &unlimited,
		})
		require.NoError(t, err)
		require.Equal(t, 15.0, *group.DailyLimitUSD)
		require.Nil(t, group.WeeklyLimitUSD)
		require.Equal(t, 30.0, *group.MonthlyLimitUSD)
	})
}

func TestAdminService_UpdateGroup_ClearsDescriptionWhenEmptyString(t *testing.T) {
	existingGroup := &Group{
		ID:          1,
		Name:        "existing-group",
		Description: "Auto-created default group",
		Platform:    PlatformOpenAI,
		Status:      StatusActive,
	}
	repo := &groupRepoStubForAdmin{getByID: existingGroup}
	svc := &adminServiceImpl{groupRepo: repo}

	empty := ""
	_, err := svc.UpdateGroup(context.Background(), 1, &UpdateGroupInput{
		Description: &empty,
	})
	require.NoError(t, err)
	require.NotNil(t, repo.updated)
	require.Equal(t, "", repo.updated.Description, "empty string should clear description")
}

func TestAdminService_UpdateGroup_PreservesDescriptionWhenNil(t *testing.T) {
	existingGroup := &Group{
		ID:          1,
		Name:        "existing-group",
		Description: "keep me",
		Platform:    PlatformOpenAI,
		Status:      StatusActive,
	}
	repo := &groupRepoStubForAdmin{getByID: existingGroup}
	svc := &adminServiceImpl{groupRepo: repo}

	_, err := svc.UpdateGroup(context.Background(), 1, &UpdateGroupInput{
		Description: nil,
	})
	require.NoError(t, err)
	require.NotNil(t, repo.updated)
	require.Equal(t, "keep me", repo.updated.Description, "nil should preserve existing description")
}

func TestAdminService_UpdateGroup_InvalidatesAuthCacheOnRPMLimitChange(t *testing.T) {
	existingGroup := &Group{
		ID:       1,
		Name:     "existing-group",
		Platform: PlatformOpenAI,
		Status:   StatusActive,
		RPMLimit: 10,
	}
	repo := &groupRepoStubForAdmin{getByID: existingGroup}
	invalidator := &authCacheInvalidatorStub{}
	svc := &adminServiceImpl{
		groupRepo:            repo,
		authCacheInvalidator: invalidator,
	}

	rpmLimit := 60
	group, err := svc.UpdateGroup(context.Background(), 1, &UpdateGroupInput{
		RPMLimit: &rpmLimit,
	})
	require.NoError(t, err)
	require.NotNil(t, group)
	require.Equal(t, 60, repo.updated.RPMLimit)
	require.Equal(t, []int64{1}, invalidator.groupIDs, "分组 RPMLimit 写入 auth snapshot，变更后必须失效 API Key 认证缓存")
}

func TestAdminService_UpdateGroup_ReasoningEffortMappingsTriState(t *testing.T) {
	tests := []struct {
		name  string
		input *UpdateGroupInput
		want  []ReasoningEffortMapping
	}{
		{
			name:  "nil preserves existing mappings",
			input: &UpdateGroupInput{},
			want:  []ReasoningEffortMapping{{From: "max", To: "xhigh"}},
		},
		{
			name: "empty array clears mappings",
			input: func() *UpdateGroupInput {
				empty := []ReasoningEffortMapping{}
				return &UpdateGroupInput{ReasoningEffortMappings: &empty}
			}(),
			want: []ReasoningEffortMapping{},
		},
		{
			name: "non empty array replaces and canonicalizes mappings",
			input: func() *UpdateGroupInput {
				replacement := []ReasoningEffortMapping{{From: " X-HIGH ", To: " high "}}
				return &UpdateGroupInput{ReasoningEffortMappings: &replacement}
			}(),
			want: []ReasoningEffortMapping{{From: "xhigh", To: "high"}},
		},
		{
			name: "model scoped mappings are canonicalized independently",
			input: func() *UpdateGroupInput {
				replacement := []ReasoningEffortMapping{
					{From: " MAX ", To: " low ", MatchType: "PREFIX", Model: " gpt "},
					{From: "max", To: "medium", Model: "gpt-5.4"},
				}
				return &UpdateGroupInput{ReasoningEffortMappings: &replacement}
			}(),
			want: []ReasoningEffortMapping{
				{From: "max", To: "low", MatchType: "prefix", Model: "gpt"},
				{From: "max", To: "medium", MatchType: "exact", Model: "gpt-5.4"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			existing := &Group{
				ID:                      1,
				Name:                    "openai-group",
				Platform:                PlatformOpenAI,
				Status:                  StatusActive,
				ReasoningEffortMappings: []ReasoningEffortMapping{{From: "max", To: "xhigh"}},
			}
			repo := &groupRepoStubForAdmin{getByID: existing}
			svc := &adminServiceImpl{groupRepo: repo}

			_, err := svc.UpdateGroup(context.Background(), existing.ID, tt.input)

			require.NoError(t, err)
			require.Equal(t, tt.want, repo.updated.ReasoningEffortMappings)
		})
	}
}

func TestAdminService_UpdateGroup_RejectsInvalidReasoningEffortMappings(t *testing.T) {
	existing := &Group{
		ID:               1,
		Name:             "openai",
		Platform:         PlatformOpenAI,
		SubscriptionType: SubscriptionTypeStandard,
		RateMultiplier:   1,
		Status:           StatusActive,
	}
	repo := &groupRepoStubForAdmin{getByIDByID: map[int64]*Group{existing.ID: existing}}
	svc := &adminServiceImpl{groupRepo: repo}
	invalid := []ReasoningEffortMapping{
		{From: "max", To: "xhigh"},
		{From: " MAX ", To: "high"},
	}

	_, err := svc.UpdateGroup(context.Background(), existing.ID, &UpdateGroupInput{
		ReasoningEffortMappings: &invalid,
	})

	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate reasoning effort mapping source")
	require.Nil(t, repo.updated)
}

func TestAdminService_CreateGroup_InvalidPeakRateReturnsBadRequest(t *testing.T) {
	repo := &groupRepoStubForAdmin{}
	svc := &adminServiceImpl{groupRepo: repo}

	_, err := svc.CreateGroup(context.Background(), &CreateGroupInput{
		Name:             "subscription-group",
		RateMultiplier:   1,
		Platform:         PlatformOpenAI,
		SubscriptionType: SubscriptionTypeSubscription,
		PeakRateEnabled:  true,
		PeakStart:        "20:00",
		PeakEnd:          "08:30",
	})

	require.ErrorContains(t, err, "peak_end")
	require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
	require.Equal(t, "INVALID_PEAK_RATE_CONFIG", infraerrors.Reason(err))
	require.Nil(t, repo.created)
}

func TestAdminService_UpdateGroup_PeakRateValidation(t *testing.T) {
	tests := []struct {
		name    string
		input   UpdateGroupInput
		wantErr bool
	}{
		{"cross-day window", UpdateGroupInput{PeakStart: ptrString("20:00"), PeakEnd: ptrString("08:30")}, true},
		{"partial update invalidates window", UpdateGroupInput{PeakEnd: ptrString("08:30")}, true},
		{"partial update keeps valid window", UpdateGroupInput{PeakEnd: ptrString("19:00")}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &groupRepoStubForAdmin{getByID: &Group{
				ID:                 1,
				Name:               "subscription-group",
				Platform:           PlatformOpenAI,
				Status:             StatusActive,
				SubscriptionType:   SubscriptionTypeSubscription,
				PeakRateEnabled:    true,
				PeakStart:          "14:00",
				PeakEnd:            "18:00",
				PeakRateMultiplier: 3,
			}}
			svc := &adminServiceImpl{groupRepo: repo}

			_, err := svc.UpdateGroup(context.Background(), 1, &tt.input)

			if tt.wantErr {
				require.ErrorContains(t, err, "peak_end")
				require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
				require.Equal(t, "INVALID_PEAK_RATE_CONFIG", infraerrors.Reason(err))
				require.Nil(t, repo.updated)
			} else {
				require.NoError(t, err)
				require.NotNil(t, repo.updated)
				require.Equal(t, "19:00", repo.updated.PeakEnd)
			}
		})
	}
}

func TestAdminService_UpdateGroup_ClearsPeakRateWhenChangingToStandard(t *testing.T) {
	existingGroup := &Group{
		ID:                 1,
		Name:               "existing-group",
		Platform:           PlatformOpenAI,
		Status:             StatusActive,
		SubscriptionType:   SubscriptionTypeSubscription,
		PeakRateEnabled:    true,
		PeakStart:          "14:00",
		PeakEnd:            "18:00",
		PeakRateMultiplier: 3,
	}
	repo := &groupRepoStubForAdmin{getByID: existingGroup}
	svc := &adminServiceImpl{groupRepo: repo}

	group, err := svc.UpdateGroup(context.Background(), 1, &UpdateGroupInput{
		SubscriptionType: SubscriptionTypeStandard,
	})
	require.NoError(t, err)
	require.NotNil(t, group)
	require.NotNil(t, repo.updated)
	require.Equal(t, SubscriptionTypeStandard, repo.updated.SubscriptionType)
	require.False(t, repo.updated.PeakRateEnabled)
	require.Equal(t, "", repo.updated.PeakStart)
	require.Equal(t, "", repo.updated.PeakEnd)
	require.Equal(t, 1.0, repo.updated.PeakRateMultiplier)
}

func TestAdminService_UpdateGroup_ForceOpenAIFastInvalidatesAuthCache(t *testing.T) {
	existingGroup := &Group{
		ID: 1, Name: "existing-fast", Platform: PlatformOpenAI, Status: StatusActive,
	}
	repo := &groupRepoStubForAdmin{getByID: existingGroup}
	invalidator := &authCacheInvalidatorStub{}
	svc := &adminServiceImpl{groupRepo: repo, authCacheInvalidator: invalidator}
	enabled := true

	group, err := svc.UpdateGroup(context.Background(), existingGroup.ID, &UpdateGroupInput{
		ForceOpenAIFast: &enabled,
		FreeOpenAIFast:  &enabled,
	})

	require.NoError(t, err)
	require.NotNil(t, group)
	require.True(t, repo.updated.ForceOpenAIFast)
	require.True(t, repo.updated.FreeOpenAIFast)
	require.Equal(t, []int64{existingGroup.ID}, invalidator.groupIDs)
}

func TestAdminService_ListGroups_WithSearch(t *testing.T) {
	// 测试：
	// 1. search 参数正常传递到 repository 层
	// 2. search 为空字符串时的行为
	// 3. search 与其他过滤条件组合使用

	t.Run("search 参数正常传递到 repository 层", func(t *testing.T) {
		repo := &groupRepoStubForAdmin{
			listWithFiltersGroups: []Group{{ID: 1, Name: "alpha"}},
			listWithFiltersResult: &pagination.PaginationResult{Total: 1},
		}
		svc := &adminServiceImpl{groupRepo: repo}

		groups, total, err := svc.ListGroups(context.Background(), 1, 20, "", "", "alpha", nil, "", "")
		require.NoError(t, err)
		require.Equal(t, int64(1), total)
		require.Equal(t, []Group{{ID: 1, Name: "alpha"}}, groups)

		require.Equal(t, 1, repo.listWithFiltersCalls)
		require.Equal(t, pagination.PaginationParams{Page: 1, PageSize: 20}, repo.listWithFiltersParams)
		require.Equal(t, "alpha", repo.listWithFiltersSearch)
		require.Nil(t, repo.listWithFiltersIsExclusive)
	})

	t.Run("search 为空字符串时传递空字符串", func(t *testing.T) {
		repo := &groupRepoStubForAdmin{
			listWithFiltersGroups: []Group{},
			listWithFiltersResult: &pagination.PaginationResult{Total: 0},
		}
		svc := &adminServiceImpl{groupRepo: repo}

		groups, total, err := svc.ListGroups(context.Background(), 2, 10, "", "", "", nil, "", "")
		require.NoError(t, err)
		require.Empty(t, groups)
		require.Equal(t, int64(0), total)

		require.Equal(t, 1, repo.listWithFiltersCalls)
		require.Equal(t, pagination.PaginationParams{Page: 2, PageSize: 10}, repo.listWithFiltersParams)
		require.Equal(t, "", repo.listWithFiltersSearch)
		require.Nil(t, repo.listWithFiltersIsExclusive)
	})

	t.Run("search 与其他过滤条件组合使用", func(t *testing.T) {
		isExclusive := true
		repo := &groupRepoStubForAdmin{
			listWithFiltersGroups: []Group{{ID: 2, Name: "beta"}},
			listWithFiltersResult: &pagination.PaginationResult{Total: 42},
		}
		svc := &adminServiceImpl{groupRepo: repo}

		groups, total, err := svc.ListGroups(context.Background(), 3, 50, "retired", StatusActive, "beta", &isExclusive, "", "")
		require.NoError(t, err)
		require.Equal(t, int64(42), total)
		require.Equal(t, []Group{{ID: 2, Name: "beta"}}, groups)

		require.Equal(t, 1, repo.listWithFiltersCalls)
		require.Equal(t, pagination.PaginationParams{Page: 3, PageSize: 50}, repo.listWithFiltersParams)
		require.Equal(t, "retired", repo.listWithFiltersPlatform)
		require.Equal(t, StatusActive, repo.listWithFiltersStatus)
		require.Equal(t, "beta", repo.listWithFiltersSearch)
		require.NotNil(t, repo.listWithFiltersIsExclusive)
		require.True(t, *repo.listWithFiltersIsExclusive)
	})
}

// 两个开关相互独立：同时开启表示"支持的模型走 Ultra Fast，其余走 Fast"。
func TestAdminService_CreateGroup_AllowsForcingFastAndUltrafastTogether(t *testing.T) {
	repo := &groupRepoStubForAdmin{}
	svc := &adminServiceImpl{groupRepo: repo}

	group, err := svc.CreateGroup(context.Background(), &CreateGroupInput{
		Name: "both", Platform: PlatformOpenAI, RateMultiplier: 1, ForceOpenAIFast: true, ForceOpenAIUltrafast: true,
	})

	require.NoError(t, err)
	require.NotNil(t, group)
	require.True(t, repo.created.ForceOpenAIFast)
	require.True(t, repo.created.ForceOpenAIUltrafast)
}

func TestAdminService_UpdateGroup_ForceOpenAIUltrafast(t *testing.T) {
	truth, falsity := true, false

	t.Run("enables ultrafast and invalidates auth cache", func(t *testing.T) {
		existing := &Group{ID: 1, Name: "g", Platform: PlatformOpenAI, Status: StatusActive}
		repo := &groupRepoStubForAdmin{getByID: existing}
		invalidator := &authCacheInvalidatorStub{}
		svc := &adminServiceImpl{groupRepo: repo, authCacheInvalidator: invalidator}

		_, err := svc.UpdateGroup(context.Background(), existing.ID, &UpdateGroupInput{ForceOpenAIUltrafast: &truth})

		require.NoError(t, err)
		require.True(t, repo.updated.ForceOpenAIUltrafast)
		require.False(t, repo.updated.ForceOpenAIFast)
		require.Equal(t, []int64{existing.ID}, invalidator.groupIDs)
	})

	t.Run("switching fast to ultrafast in one request", func(t *testing.T) {
		existing := &Group{ID: 1, Name: "g", Platform: PlatformOpenAI, Status: StatusActive, ForceOpenAIFast: true}
		repo := &groupRepoStubForAdmin{getByID: existing}
		svc := &adminServiceImpl{groupRepo: repo}

		_, err := svc.UpdateGroup(context.Background(), existing.ID, &UpdateGroupInput{
			ForceOpenAIFast: &falsity, ForceOpenAIUltrafast: &truth,
		})

		require.NoError(t, err)
		require.False(t, repo.updated.ForceOpenAIFast)
		require.True(t, repo.updated.ForceOpenAIUltrafast)
	})

	t.Run("enabling ultrafast leaves fast untouched", func(t *testing.T) {
		existing := &Group{ID: 1, Name: "g", Platform: PlatformOpenAI, Status: StatusActive, ForceOpenAIFast: true}
		repo := &groupRepoStubForAdmin{getByID: existing}
		svc := &adminServiceImpl{groupRepo: repo}

		_, err := svc.UpdateGroup(context.Background(), existing.ID, &UpdateGroupInput{ForceOpenAIUltrafast: &truth})

		require.NoError(t, err)
		require.True(t, repo.updated.ForceOpenAIFast)
		require.True(t, repo.updated.ForceOpenAIUltrafast)
	})

	t.Run("enabling fast leaves ultrafast untouched", func(t *testing.T) {
		existing := &Group{ID: 1, Name: "g", Platform: PlatformOpenAI, Status: StatusActive, ForceOpenAIUltrafast: true}
		repo := &groupRepoStubForAdmin{getByID: existing}
		svc := &adminServiceImpl{groupRepo: repo}

		_, err := svc.UpdateGroup(context.Background(), existing.ID, &UpdateGroupInput{ForceOpenAIFast: &truth})

		require.NoError(t, err)
		require.True(t, repo.updated.ForceOpenAIFast)
		require.True(t, repo.updated.ForceOpenAIUltrafast)
	})

	t.Run("retired platform change rejected", func(t *testing.T) {
		existing := &Group{ID: 1, Platform: PlatformOpenAI, Status: StatusActive, ForceOpenAIFast: true, ForceOpenAIUltrafast: true}
		repo := &groupRepoStubForAdmin{getByID: existing}
		svc := &adminServiceImpl{groupRepo: repo}
		_, err := svc.UpdateGroup(context.Background(), existing.ID, &UpdateGroupInput{Platform: "retired"})
		require.Error(t, err)
		require.Nil(t, repo.updated)
	})

	t.Run("unrelated update preserves ultrafast", func(t *testing.T) {
		description := "renamed"
		existing := &Group{ID: 1, Name: "g", Platform: PlatformOpenAI, Status: StatusActive, ForceOpenAIUltrafast: true}
		repo := &groupRepoStubForAdmin{getByID: existing}
		svc := &adminServiceImpl{groupRepo: repo}

		_, err := svc.UpdateGroup(context.Background(), existing.ID, &UpdateGroupInput{Description: &description})

		require.NoError(t, err)
		require.True(t, repo.updated.ForceOpenAIUltrafast)
	})
}
func TestGroupRoutingSurvivesCreationAndAPIKeyCache(t *testing.T) {
	ctx := t.Context()
	repo := &groupRepoStubForAdmin{createID: 15}
	admin := &adminServiceImpl{groupRepo: repo}
	group, err := admin.CreateGroup(ctx, &CreateGroupInput{
		Name: "route", Platform: PlatformOpenAI, RateMultiplier: 1,
		ModelRoutingEnabled: true, ModelRouting: map[string][]int64{"gpt-5.4": {99, 35}},
	})
	require.NoError(t, err)
	require.True(t, group.ModelRoutingEnabled)
	key := &APIKey{ID: 84, UserID: 40, GroupID: &group.ID, Key: "route-test", Status: StatusActive,
		User: &User{ID: 40, Status: StatusActive}, Group: group}
	svc := &APIKeyService{}
	snapshot := svc.snapshotFromAPIKey(ctx, key)
	group.ModelRouting["gpt-5.4"][0] = 101
	payload, err := json.Marshal(&APIKeyAuthCacheEntry{Snapshot: snapshot})
	require.NoError(t, err)
	var cached APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(payload, &cached))
	got, used, err := svc.applyAuthCacheEntry(key.Key, &cached)
	require.NoError(t, err)
	require.True(t, used)
	require.Equal(t, []int64{99, 35}, got.Group.GetRoutingAccountIDs("gpt-5.4"))
	got.Group.ModelRouting["gpt-5.4"][0] = 1
	require.Equal(t, int64(99), cached.Snapshot.Group.ModelRouting["gpt-5.4"][0])
}
