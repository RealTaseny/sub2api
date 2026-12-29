//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Pick two distinct, explicitly priced OpenAI models for cost comparisons.
const (
	openAICheapFixtureModel  = "gpt-5.4-nano"
	openAIPriceyFixtureModel = "gpt-5.5"
)

// orderedResponseBillingModels 返回 (cheaper, pricier) 及各自成本，按当前价格表排序，
// 使断言不依赖两个具体模型的价格大小关系（价格表调整时测试仍然自洽）。
func orderedResponseBillingModels(t *testing.T, svc *BillingService, tokens UsageTokens, a, b string) (string, string, *CostBreakdown, *CostBreakdown) {
	t.Helper()
	costA, err := svc.CalculateCost(a, tokens, 1.1)
	require.NoError(t, err)
	costB, err := svc.CalculateCost(b, tokens, 1.1)
	require.NoError(t, err)
	require.NotEqual(t, costA.TotalCost, costB.TotalCost, "fixture prices for %s and %s must differ", a, b)
	require.True(t, svc.HasIdentifiedTokenPricing(a), "fixture model %s must be identifiable in the pricing table", a)
	require.True(t, svc.HasIdentifiedTokenPricing(b), "fixture model %s must be identifiable in the pricing table", b)
	if costA.TotalCost < costB.TotalCost {
		return a, b, costA, costB
	}
	return b, a, costB, costA
}

func TestOpenAIGatewayServiceRecordUsage_ResponseModelBillsCheaperResponseModel(t *testing.T) {
	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	userRepo := &openAIRecordUsageUserRepoStub{}
	svc := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{}, nil)
	tokens := UsageTokens{InputTokens: 20, OutputTokens: 10}
	cheaper, pricier, cheaperCost, _ := orderedResponseBillingModels(t, svc.billingService, tokens, openAICheapFixtureModel, openAIPriceyFixtureModel)

	err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{
			RequestID:             "openai_response_model_downgrade",
			Model:                 pricier,
			UpstreamModel:         pricier,
			UpstreamResponseModel: cheaper,
			Usage:                 OpenAIUsage{InputTokens: 20, OutputTokens: 10},
			Duration:              time.Second,
		},
		APIKey:  &APIKey{ID: 10},
		User:    &User{ID: 20},
		Account: &Account{ID: 30},
		ChannelUsageFields: ChannelUsageFields{
			ChannelID:          9,
			OriginalModel:      pricier,
			ChannelMappedModel: pricier,
			BillingModelSource: BillingModelSourceResponse,
		},
	})

	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)
	require.InDelta(t, cheaperCost.ActualCost, usageRepo.lastLog.ActualCost, 1e-12)
	require.InDelta(t, cheaperCost.ActualCost, userRepo.lastAmount, 1e-12)
	require.True(t, usageRepo.lastLog.ActualCost > 0, "cost must not be zero")
	// 审计链完整保留。
	require.Equal(t, pricier, usageRepo.lastLog.Model)
	require.NotNil(t, usageRepo.lastLog.UpstreamResponseModel)
	require.Equal(t, cheaper, *usageRepo.lastLog.UpstreamResponseModel)
	require.NotNil(t, usageRepo.lastLog.UpstreamModelMismatch)
	require.True(t, *usageRepo.lastLog.UpstreamModelMismatch)
}

func TestOpenAIGatewayServiceRecordUsage_ResponseModelRejectsPricierResponseModel(t *testing.T) {
	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	userRepo := &openAIRecordUsageUserRepoStub{}
	svc := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{}, nil)
	tokens := UsageTokens{InputTokens: 20, OutputTokens: 10}
	cheaper, pricier, cheaperCost, _ := orderedResponseBillingModels(t, svc.billingService, tokens, openAICheapFixtureModel, openAIPriceyFixtureModel)

	err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{
			RequestID:             "openai_response_model_forged_upgrade",
			Model:                 cheaper,
			UpstreamModel:         cheaper,
			UpstreamResponseModel: pricier,
			Usage:                 OpenAIUsage{InputTokens: 20, OutputTokens: 10},
			Duration:              time.Second,
		},
		APIKey:  &APIKey{ID: 10},
		User:    &User{ID: 20},
		Account: &Account{ID: 30},
		ChannelUsageFields: ChannelUsageFields{
			ChannelID:          9,
			OriginalModel:      cheaper,
			ChannelMappedModel: cheaper,
			BillingModelSource: BillingModelSourceResponse,
		},
	})

	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)
	require.InDelta(t, cheaperCost.ActualCost, usageRepo.lastLog.ActualCost, 1e-12)
	require.InDelta(t, cheaperCost.ActualCost, userRepo.lastAmount, 1e-12)
}

func TestOpenAIGatewayServiceRecordUsage_ResponseModelSafeFallbacks(t *testing.T) {
	tests := []struct {
		name          string
		responseModel func(cheaper string) string
		conflict      bool
		source        string
	}{
		{
			name:          "in_stream_conflict_falls_back_to_baseline",
			responseModel: func(cheaper string) string { return cheaper },
			conflict:      true,
			source:        BillingModelSourceResponse,
		},
		{
			name:          "empty_response_model_falls_back_to_baseline",
			responseModel: func(string) string { return "" },
			source:        BillingModelSourceResponse,
		},
		{
			name:          "unpriced_response_model_falls_back_to_baseline",
			responseModel: func(string) string { return "zz-unpriced-response-model" },
			source:        BillingModelSourceResponse,
		},
		{
			name:          "default_channel_mapped_mode_ignores_response_model",
			responseModel: func(cheaper string) string { return cheaper },
			source:        BillingModelSourceChannelMapped,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
			userRepo := &openAIRecordUsageUserRepoStub{}
			svc := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{}, nil)
			tokens := UsageTokens{InputTokens: 20, OutputTokens: 10}
			cheaper, pricier, _, pricierCost := orderedResponseBillingModels(t, svc.billingService, tokens, openAICheapFixtureModel, openAIPriceyFixtureModel)

			err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
				Result: &OpenAIForwardResult{
					RequestID:                     "openai_response_model_fallback_" + tt.name,
					Model:                         pricier,
					UpstreamModel:                 pricier,
					UpstreamResponseModel:         tt.responseModel(cheaper),
					UpstreamResponseModelConflict: tt.conflict,
					Usage:                         OpenAIUsage{InputTokens: 20, OutputTokens: 10},
					Duration:                      time.Second,
				},
				APIKey:  &APIKey{ID: 10},
				User:    &User{ID: 20},
				Account: &Account{ID: 30},
				ChannelUsageFields: ChannelUsageFields{
					ChannelID:          9,
					OriginalModel:      pricier,
					ChannelMappedModel: pricier,
					BillingModelSource: tt.source,
				},
			})

			require.NoError(t, err)
			require.NotNil(t, usageRepo.lastLog)
			require.InDelta(t, pricierCost.ActualCost, usageRepo.lastLog.ActualCost, 1e-12)
			require.InDelta(t, pricierCost.ActualCost, userRepo.lastAmount, 1e-12)
		})
	}
}

func TestResponseModelBillingDeclaration(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		source     string
		model      string
		conflict   bool
		perRequest bool
		want       string
	}{
		{name: "opted_in_and_clean", source: BillingModelSourceResponse, model: " gpt-5.4 ", want: "gpt-5.4"},
		{name: "other_source_never_looks_at_response", source: BillingModelSourceChannelMapped, model: "gpt-5.4"},
		{name: "empty_source_never_looks_at_response", source: "", model: "gpt-5.4"},
		{name: "upstream_source_never_looks_at_response", source: BillingModelSourceUpstream, model: "gpt-5.4"},
		{name: "in_stream_conflict_rejected", source: BillingModelSourceResponse, model: "gpt-5.4", conflict: true},
		{name: "per_request_price_preserved", source: BillingModelSourceResponse, model: "gpt-5.4", perRequest: true},
		{name: "blank_declaration_rejected", source: BillingModelSourceResponse, model: "   "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, responseModelBillingDeclaration(tt.source, tt.model, tt.conflict, tt.perRequest))
		})
	}
}

func TestOpenAIGatewayServiceRecordUsage_ResponseModelRejectsUnidentifiedFamilyName(t *testing.T) {
	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	userRepo := &openAIRecordUsageUserRepoStub{}
	svc := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{}, nil)
	tokens := UsageTokens{InputTokens: 20, OutputTokens: 10}
	const forged = "fake-gpt-5.5-no-such-suffix"

	baselineCost, err := svc.billingService.CalculateCost(openAIPriceyFixtureModel, tokens, 1.1)
	require.NoError(t, err)
	_, err = svc.billingService.CalculateCost(forged, tokens, 1.1)
	require.Error(t, err)

	err = svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{
			RequestID:             "openai_response_model_forged_family_name",
			Model:                 openAIPriceyFixtureModel,
			UpstreamModel:         openAIPriceyFixtureModel,
			UpstreamResponseModel: forged,
			Usage:                 OpenAIUsage{InputTokens: 20, OutputTokens: 10},
			Duration:              time.Second,
		},
		APIKey:  &APIKey{ID: 10},
		User:    &User{ID: 20},
		Account: &Account{ID: 30},
		ChannelUsageFields: ChannelUsageFields{
			ChannelID:          9,
			OriginalModel:      openAIPriceyFixtureModel,
			ChannelMappedModel: openAIPriceyFixtureModel,
			BillingModelSource: BillingModelSourceResponse,
		},
	})

	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)
	require.InDelta(t, baselineCost.ActualCost, usageRepo.lastLog.ActualCost, 1e-12)
	require.InDelta(t, baselineCost.ActualCost, userRepo.lastAmount, 1e-12)
}

func TestResponseModelBillingAdoptable(t *testing.T) {
	t.Parallel()
	cost := func(total float64) *CostBreakdown {
		return &CostBreakdown{TotalCost: total, ActualCost: total}
	}
	tests := []struct {
		name                  string
		baseline              *CostBreakdown
		response              *CostBreakdown
		baselineChannelPriced bool
		responseChannelPriced bool
		want                  bool
	}{
		// 1. 不得更贵
		{name: "cheaper_adopted", baseline: cost(1), response: cost(0.5), want: true},
		{name: "equal_adopted", baseline: cost(1), response: cost(1), want: true},
		{name: "float_noise_within_epsilon_adopted", baseline: cost(1), response: cost(1 + 1e-13), want: true},
		{name: "pricier_rejected", baseline: cost(1), response: cost(1.0001)},

		// 2. 不得把一笔本应计费的请求归零（价格表里有显式写 0 的条目，能通过确定性识别）
		{name: "zeroing_a_billable_request_rejected", baseline: cost(1), response: cost(0)},
		{name: "negative_cost_rejected_as_zeroing", baseline: cost(1), response: cost(-1)},
		{name: "already_zero_baseline_unaffected", baseline: cost(0), response: cost(0), want: true},

		// 3. 不得从渠道定价跨到全局价格表（否则渠道加价被带日期的自报模型名绕过）
		{name: "channel_priced_baseline_to_global_rejected", baseline: cost(1), response: cost(0.5), baselineChannelPriced: true},
		{name: "channel_priced_on_both_sides_adopted", baseline: cost(1), response: cost(0.5), baselineChannelPriced: true, responseChannelPriced: true, want: true},
		{name: "global_baseline_to_channel_priced_adopted", baseline: cost(1), response: cost(0.5), responseChannelPriced: true, want: true},

		{name: "nil_baseline_rejected", response: cost(0.5)},
		{name: "nil_response_rejected", baseline: cost(1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, responseModelBillingAdoptable(
				tt.baseline, tt.response, tt.baselineChannelPriced, tt.responseChannelPriced,
			))
		})
	}
}

func TestToUsageFields_ResponseModelSourcePassesThrough(t *testing.T) {
	r := ChannelMappingResult{
		MappedModel:        "gpt-5.5",
		ChannelID:          4,
		Mapped:             false,
		BillingModelSource: BillingModelSourceResponse,
	}
	fields := r.ToUsageFields("gpt-5.5", "gpt-5.5")
	require.Equal(t, int64(4), fields.ChannelID)
	require.Equal(t, BillingModelSourceResponse, fields.BillingModelSource)
}
