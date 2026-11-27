//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestPricingVariantRootCandidates(t *testing.T) {
	t.Parallel()

	tests := []struct {
		model string
		want  []string
	}{
		{model: "gemini-3.8-flash-high", want: []string{"gemini-3.8-flash"}},
		{model: "gemini-3.8-flash-low", want: []string{"gemini-3.8-flash"}},
		{model: "gemini-3.8-flash-medium", want: []string{"gemini-3.8-flash"}},
		{model: "gemini-3.8-flash-minimal", want: []string{"gemini-3.8-flash"}},
		{model: "gemini-3.8-flash-tiered", want: []string{"gemini-3.8-flash"}},
		{model: "gemini-3.8-flash-thinking", want: []string{"gemini-3.8-flash"}},
		{model: "gemini-4-argon-high", want: []string{"gemini-4-argon"}},
		{model: "gemini-4-carbon-high", want: []string{"gemini-4-carbon"}},
		{model: "gemini-4-argon-cyber-permissive-high", want: []string{"gemini-4-argon-cyber-permissive"}},
		{model: "gemini-3.5-flash-lite-high", want: []string{"gemini-3.5-flash-lite"}},
		{model: "gemini-3.8-flash-thinking-lite", want: nil},
		{model: "models/gemini-4-argon-high", want: []string{"gemini-4-argon-high", "gemini-4-argon"}},
		{model: "publishers/google/models/gemini-3.8-flash-high", want: []string{"gemini-3.8-flash-high", "gemini-3.8-flash"}},
		{model: "claude-opus-5-5-high", want: []string{"claude-opus-5-5"}},
		{model: "claude-opus-5-5-max", want: []string{"claude-opus-5-5"}},
		{model: "claude-opus-5-5-xhigh", want: []string{"claude-opus-5-5"}},
		{model: "claude-opus-5-5-thinking-high", want: []string{"claude-opus-5-5-thinking", "claude-opus-5-5"}},
		{model: "claude-haiku-5-5-high", want: []string{"claude-haiku-5-5"}},
		{model: "claude-opus-4-6-thinking", want: []string{"claude-opus-4-6"}},
		{model: "gpt-5.6-luna-high", want: []string{"gpt-5.6-luna"}},
		{model: "gpt-5.6-luna-2026-08-01", want: []string{"gpt-5.6-luna"}},
		{model: "gpt-6-sol-max", want: []string{"gpt-6-sol"}},
		{model: "gpt-5.4-mini-high", want: []string{"gpt-5.4-mini"}},
		{model: "gpt-5.1-codex-max", want: []string{"gpt-5.3-codex"}},
		{model: "qwen3-max", want: nil},
		{model: "kimi-k3[1m]", want: nil},
		{model: "claude-sonnet-4-6[1m]", want: []string{"claude-sonnet-4-6"}},
		{model: "claude-sonnet-4-6:thinking", want: []string{"claude-sonnet-4-6"}},
		{model: "claude-opus-4-6-20260205", want: []string{"claude-opus-4-6"}},
		{model: "us.anthropic.claude-opus-4-5-20251101-v1:0", want: []string{
			"claude-opus-4-5-20251101-v1:0",
			"claude-opus-4-5-20251101",
			"claude-opus-4-5",
		}},
		{model: "gemini-3.1-pro-preview-customtools", want: []string{"gemini-3.1-pro-preview", "gemini-3.1-pro"}},
		{model: "gemini-2.5-pro-preview-06-05", want: []string{"gemini-2.5-pro-preview", "gemini-2.5-pro"}},
		{model: "claude-opus-4-6-latest", want: []string{"claude-opus-4-6"}},
		{model: "grok-latest", want: nil},
		{model: "jev-latest", want: nil},
		{model: "gemini-high", want: nil},
		{model: "gemini-4-argon", want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.model, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, pricingVariantRootCandidates(tt.model))
		})
	}
}

func TestModelPricingResolver_GroupPricingVariantInheritsRootModel(t *testing.T) {
	t.Parallel()

	bs := NewBillingService(&config.Config{}, nil)
	resolver := NewModelPricingResolver(nil, bs)

	group := &Group{
		ID:       42,
		Platform: PlatformGemini,
		ModelPricing: []ChannelModelPricing{
			{
				Platform:        PlatformGemini,
				Models:          []string{"gemini-3.8-flash"},
				BillingMode:     BillingModePerRequest,
				PerRequestPrice: testPtrFloat64(0.015),
			},
			{
				Platform:    PlatformGemini,
				Models:      []string{"gemini-4-argon"},
				BillingMode: BillingModeToken,
				InputPrice:  testPtrFloat64(0.5e-6),
				OutputPrice: testPtrFloat64(2.5e-6),
			},
			{
				Platform:    PlatformGemini,
				Models:      []string{"gemini-4-argon-low"},
				BillingMode: BillingModeToken,
				InputPrice:  testPtrFloat64(0.25e-6),
				OutputPrice: testPtrFloat64(1.25e-6),
			},
		},
	}

	// Per-request root pricing inherited by variant.
	for _, model := range []string{"gemini-3.8-flash-high", "gemini-3.8-flash-medium", "gemini-3.8-flash-tiered", "models/gemini-3.8-flash-high"} {
		resolved := resolver.Resolve(context.Background(), PricingInput{Model: model, Group: group})
		require.Equal(t, PricingSourceGroup, resolved.Source, model)
		require.Equal(t, BillingModePerRequest, resolved.Mode, model)
		require.InDelta(t, 0.015, resolved.DefaultPerRequestPrice, 1e-12, model)
	}

	// Token root pricing inherited by variant.
	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "gemini-4-argon-high", Group: group})
	require.Equal(t, PricingSourceGroup, resolved.Source)
	require.Equal(t, BillingModeToken, resolved.Mode)
	require.InDelta(t, 0.5e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
	require.InDelta(t, 2.5e-6, resolved.BasePricing.OutputPricePerToken, 1e-12)

	// Explicit variant pricing still wins over root model pricing.
	explicit := resolver.Resolve(context.Background(), PricingInput{Model: "gemini-4-argon-low", Group: group})
	require.Equal(t, PricingSourceGroup, explicit.Source)
	require.InDelta(t, 0.25e-6, explicit.BasePricing.InputPricePerToken, 1e-12)

	// Distinct model family must NOT inherit gemini-4-argon pricing.
	cyber := resolver.Resolve(context.Background(), PricingInput{Model: "gemini-4-argon-cyber-permissive-high", Group: group})
	require.Equal(t, PricingSourceLiteLLM, cyber.Source)
	require.InDelta(t, 4e-6, cyber.BasePricing.InputPricePerToken, 1e-12)
}

func TestModelPricingResolver_ChannelPricingVariantInheritsRootModel(t *testing.T) {
	t.Parallel()

	const groupID = int64(200)
	ch := Channel{
		ID:       1,
		Name:     "gemini-web-channel",
		Status:   StatusActive,
		GroupIDs: []int64{groupID},
		ModelPricing: []ChannelModelPricing{
			{
				Platform:        PlatformGemini,
				Models:          []string{"gemini-3.8-flash"},
				BillingMode:     BillingModePerRequest,
				PerRequestPrice: testPtrFloat64(0.02),
			},
			{
				Platform:    PlatformGemini,
				Models:      []string{"gemini-4-argon"},
				BillingMode: BillingModeToken,
				InputPrice:  testPtrFloat64(0.4e-6),
				OutputPrice: testPtrFloat64(2.0e-6),
			},
			{
				Platform:    PlatformGemini,
				Models:      []string{"gemini-4-argon-low"},
				BillingMode: BillingModeToken,
				InputPrice:  testPtrFloat64(0.1e-6),
				OutputPrice: testPtrFloat64(0.5e-6),
			},
		},
	}
	cs := &ChannelService{}
	cs.cache.Store(populateChannelCache([]Channel{ch}, map[int64]string{groupID: PlatformGemini}))

	bs := NewBillingService(&config.Config{}, nil)
	resolver := NewModelPricingResolver(cs, bs)

	gid := groupID
	for _, variant := range []string{"gemini-3.8-flash-high", "gemini-3.8-flash-low", "gemini-3.8-flash-medium", "gemini-3.8-flash-tiered"} {
		resolved := resolver.Resolve(context.Background(), PricingInput{Model: variant, GroupID: &gid})
		require.Equal(t, PricingSourceChannel, resolved.Source, variant)
		require.Equal(t, BillingModePerRequest, resolved.Mode, variant)
		require.InDelta(t, 0.02, resolved.DefaultPerRequestPrice, 1e-12, variant)
	}

	argonHigh := resolver.Resolve(context.Background(), PricingInput{Model: "gemini-4-argon-high", GroupID: &gid})
	require.Equal(t, PricingSourceChannel, argonHigh.Source)
	require.InDelta(t, 0.4e-6, argonHigh.BasePricing.InputPricePerToken, 1e-12)
	require.InDelta(t, 2.0e-6, argonHigh.BasePricing.OutputPricePerToken, 1e-12)

	argonLow := resolver.Resolve(context.Background(), PricingInput{Model: "gemini-4-argon-low", GroupID: &gid})
	require.Equal(t, PricingSourceChannel, argonLow.Source)
	require.InDelta(t, 0.1e-6, argonLow.BasePricing.InputPricePerToken, 1e-12)
}

func TestGatewayServiceRecordUsage_GeminiVariantsUseRootGroupAndChannelPricing(t *testing.T) {
	t.Parallel()

	const groupID = int64(300)
	ch := Channel{
		ID:       1,
		Name:     "gemini-web-llm-ch",
		Status:   StatusActive,
		GroupIDs: []int64{groupID},
		ModelPricing: []ChannelModelPricing{
			{
				Platform:        PlatformGemini,
				Models:          []string{"gemini-3.8-flash"},
				BillingMode:     BillingModePerRequest,
				PerRequestPrice: testPtrFloat64(0.01),
			},
			{
				Platform:    PlatformGemini,
				Models:      []string{"gemini-4-argon"},
				BillingMode: BillingModeToken,
				InputPrice:  testPtrFloat64(0.5e-6),
				OutputPrice: testPtrFloat64(2.5e-6),
			},
		},
	}
	cs := &ChannelService{}
	cs.cache.Store(populateChannelCache([]Channel{ch}, map[int64]string{groupID: PlatformGemini}))

	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	userRepo := &openAIRecordUsageUserRepoStub{}
	svc := newGatewayRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{})
	svc.channelService = cs
	svc.resolver = NewModelPricingResolver(cs, svc.billingService)

	gid := groupID
	group := &Group{ID: gid, Platform: PlatformGemini, RateMultiplier: 1}
	apiKey := &APIKey{ID: 1, GroupID: &gid, Group: group}
	account := &Account{ID: 2, Platform: PlatformGemini}

	// gemini-3.8-flash-high inherits root per-request pricing even with 0 tokens.
	err := svc.RecordUsage(context.Background(), &RecordUsageInput{
		Result: &ForwardResult{
			RequestID: "req_flash_high_variant",
			Model:     "gemini-3.8-flash-high",
			Duration:  300 * time.Millisecond,
		},
		APIKey:  apiKey,
		User:    &User{ID: 10},
		Account: account,
	})
	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)
	require.NotNil(t, usageRepo.lastLog.BillingMode)
	require.Equal(t, string(BillingModePerRequest), *usageRepo.lastLog.BillingMode)
	require.InDelta(t, 0.01, usageRepo.lastLog.ActualCost, 1e-12)

	// gemini-4-argon-high inherits root channel token pricing instead of official $2/$10.
	err = svc.RecordUsage(context.Background(), &RecordUsageInput{
		Result: &ForwardResult{
			RequestID: "req_argon_high_variant",
			Model:     "gemini-4-argon-high",
			Usage:     ClaudeUsage{InputTokens: 2000, OutputTokens: 1000},
			Duration:  time.Second,
		},
		APIKey:  apiKey,
		User:    &User{ID: 10},
		Account: account,
	})
	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)
	// 2000 * 0.5e-6 + 1000 * 2.5e-6 = 0.001 + 0.0025 = 0.0035
	require.InDelta(t, 0.0035, usageRepo.lastLog.TotalCost, 1e-12)
	require.InDelta(t, 0.0035, usageRepo.lastLog.ActualCost, 1e-12)
}

func TestAccountStatsPricing_VariantInheritsRootModelRule(t *testing.T) {
	t.Parallel()

	rules := []ChannelModelPricing{
		{ID: 1, Platform: PlatformGemini, Models: []string{"gemini-4-argon"}, InputPrice: testPtrFloat64(0.3e-6)},
		{ID: 2, Platform: PlatformGemini, Models: []string{"gemini-4-argon-low"}, InputPrice: testPtrFloat64(0.1e-6)},
		{ID: 3, Platform: PlatformAnthropic, Models: []string{"claude-opus-5-5"}, InputPrice: testPtrFloat64(1.0e-6)},
	}

	got := findPricingForModel(rules, PlatformGemini, "gemini-4-argon-high")
	require.NotNil(t, got)
	require.Equal(t, int64(1), got.ID)

	explicit := findPricingForModel(rules, PlatformGemini, "gemini-4-argon-low")
	require.NotNil(t, explicit)
	require.Equal(t, int64(2), explicit.ID)

	claudeVariant := findPricingForModel(rules, PlatformAnthropic, "claude-opus-5.5-high")
	require.NotNil(t, claudeVariant)
	require.Equal(t, int64(3), claudeVariant.ID)
}

func TestPricingAndBillingService_GeneralVariantsUseRootPricing(t *testing.T) {
	t.Parallel()

	t.Run("catalog variant falls back to root while explicit variant wins", func(t *testing.T) {
		rootPrice := &LiteLLMModelPricing{InputCostPerToken: 2e-6, OutputCostPerToken: 10e-6}
		explicitHigh := &LiteLLMModelPricing{InputCostPerToken: 3e-6, OutputCostPerToken: 15e-6}
		datedOpus := &LiteLLMModelPricing{InputCostPerToken: 5e-6, OutputCostPerToken: 25e-6}

		svc := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
			"gemini-4-argon":           rootPrice,
			"gemini-3.1-pro":           rootPrice,
			"gemini-3.1-pro-high":      explicitHigh,
			"claude-opus-4-5-20251101": datedOpus,
		}}

		require.Same(t, rootPrice, svc.GetModelPricing("gemini-4-argon-minimal"))
		require.Same(t, rootPrice, svc.GetModelPricing("gemini-4-argon-thinking"))
		require.Same(t, explicitHigh, svc.GetModelPricing("gemini-3.1-pro-high"))
		require.Same(t, rootPrice, svc.GetModelPricing("gemini-3.1-pro-medium"))
		require.Same(t, datedOpus, svc.GetModelPricing("claude-opus-4-5-thinking"))
		require.Same(t, datedOpus, svc.GetModelPricing("claude-opus-4-5-high"))
	})

	t.Run("billing fallback and identified pricing recognize variants", func(t *testing.T) {
		bs := NewBillingService(&config.Config{}, nil)

		require.True(t, bs.HasIdentifiedTokenPricing("gemini-3.8-flash-high"))
		require.True(t, bs.HasIdentifiedTokenPricing("gemini-4-argon-high"))
		require.True(t, bs.HasIdentifiedTokenPricing("claude-haiku-5-5-high"))

		haikuBase, err := bs.GetModelPricing("claude-haiku-5-5")
		require.NoError(t, err)
		haikuHigh, err := bs.GetModelPricing("claude-haiku-5-5-high")
		require.NoError(t, err)
		require.InDelta(t, haikuBase.InputPricePerToken, haikuHigh.InputPricePerToken, 1e-12)
		require.InDelta(t, haikuBase.OutputPricePerToken, haikuHigh.OutputPricePerToken, 1e-12)

		opusHigh, err := bs.GetModelPricing("claude-opus-5-5-high")
		require.NoError(t, err)
		require.NotNil(t, opusHigh.FastMultiplier)
		require.InDelta(t, 2.0, *opusHigh.FastMultiplier, 1e-12)
	})
}

func TestChannelSupportedModels_VariantMappingInheritsRootPricing(t *testing.T) {
	t.Parallel()

	ch := &Channel{
		ModelMapping: map[string]map[string]string{
			PlatformGemini: {
				"gemini-4-argon-high": "gemini-4-argon-high",
			},
		},
		ModelPricing: []ChannelModelPricing{
			{
				Platform:        PlatformGemini,
				Models:          []string{"gemini-4-argon"},
				BillingMode:     BillingModePerRequest,
				PerRequestPrice: testPtrFloat64(0.03),
			},
		},
	}

	supported := ch.SupportedModels()
	byName := make(map[string]SupportedModel, len(supported))
	for _, m := range supported {
		byName[m.Name] = m
	}

	variant, ok := byName["gemini-4-argon-high"]
	require.True(t, ok)
	require.NotNil(t, variant.Pricing)
	require.Equal(t, BillingModePerRequest, variant.Pricing.BillingMode)
	require.NotNil(t, variant.Pricing.PerRequestPrice)
	require.InDelta(t, 0.03, *variant.Pricing.PerRequestPrice, 1e-12)
}

func TestPricingVariant_WildcardPrecedenceAcrossChannelGroupAndAccountStats(t *testing.T) {
	t.Parallel()

	const groupID = int64(400)
	broadWildcard := ChannelModelPricing{
		ID:         1,
		Platform:   PlatformAnthropic,
		Models:     []string{"claude-*"},
		InputPrice: testPtrFloat64(9e-6),
	}
	exactRoot := ChannelModelPricing{
		ID:         2,
		Platform:   PlatformAnthropic,
		Models:     []string{"claude-opus-5-5"},
		InputPrice: testPtrFloat64(5e-6),
	}
	specificWildcard := ChannelModelPricing{
		ID:         3,
		Platform:   PlatformAnthropic,
		Models:     []string{"claude-sonnet-5-5-*"},
		InputPrice: testPtrFloat64(4e-6),
	}
	sonnetRoot := ChannelModelPricing{
		ID:         4,
		Platform:   PlatformAnthropic,
		Models:     []string{"claude-sonnet-5-5"},
		InputPrice: testPtrFloat64(3e-6),
	}

	rules := []ChannelModelPricing{broadWildcard, exactRoot, specificWildcard, sonnetRoot}

	ch := Channel{
		ID:             10,
		Name:           "anthropic-ch",
		Status:         StatusActive,
		RestrictModels: true,
		GroupIDs:       []int64{groupID},
		ModelPricing:   rules,
	}
	cs := &ChannelService{}
	cs.cache.Store(populateChannelCache([]Channel{ch}, map[int64]string{groupID: PlatformAnthropic}))

	gotOpusHigh := cs.GetChannelModelPricing(context.Background(), groupID, "claude-opus-5-5-high")
	require.NotNil(t, gotOpusHigh)
	require.Equal(t, int64(2), gotOpusHigh.ID)

	gotOpusDotHigh := cs.GetChannelModelPricing(context.Background(), groupID, "claude-opus-5.5-high")
	require.NotNil(t, gotOpusDotHigh)
	require.Equal(t, int64(2), gotOpusDotHigh.ID)

	gotSonnetHigh := cs.GetChannelModelPricing(context.Background(), groupID, "claude-sonnet-5-5-high")
	require.NotNil(t, gotSonnetHigh)
	require.Equal(t, int64(3), gotSonnetHigh.ID)

	group := &Group{ID: groupID, Platform: PlatformAnthropic, ModelPricing: rules}
	bs := NewBillingService(&config.Config{}, nil)
	resolver := NewModelPricingResolver(nil, bs)

	resolvedOpus := resolver.Resolve(context.Background(), PricingInput{Model: "claude-opus-5-5-high", Group: group})
	require.Equal(t, PricingSourceGroup, resolvedOpus.Source)
	require.InDelta(t, 5e-6, resolvedOpus.BasePricing.InputPricePerToken, 1e-12)

	resolvedSonnet := resolver.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-5-5-high", Group: group})
	require.Equal(t, PricingSourceGroup, resolvedSonnet.Source)
	require.InDelta(t, 4e-6, resolvedSonnet.BasePricing.InputPricePerToken, 1e-12)

	statsOpus := findPricingForModel(rules, PlatformAnthropic, "claude-opus-5-5-high")
	require.NotNil(t, statsOpus)
	require.Equal(t, int64(2), statsOpus.ID)

	statsSonnet := findPricingForModel(rules, PlatformAnthropic, "claude-sonnet-5-5-high")
	require.NotNil(t, statsSonnet)
	require.Equal(t, int64(3), statsSonnet.ID)
}

func TestChannelService_IsModelRestrictedAllowsVariantsOfRootPricing(t *testing.T) {
	t.Parallel()

	const groupID = int64(401)
	ch := Channel{
		ID:             11,
		Name:           "restricted-gemini-ch",
		Status:         StatusActive,
		RestrictModels: true,
		GroupIDs:       []int64{groupID},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformGemini, Models: []string{"gemini-4-argon"}, InputPrice: testPtrFloat64(1e-6)},
		},
	}
	cs := &ChannelService{}
	cs.cache.Store(populateChannelCache([]Channel{ch}, map[int64]string{groupID: PlatformGemini}))

	require.False(t, cs.IsModelRestricted(context.Background(), groupID, "gemini-4-argon"))
	require.False(t, cs.IsModelRestricted(context.Background(), groupID, "gemini-4-argon-high"))
	require.False(t, cs.IsModelRestricted(context.Background(), groupID, "models/gemini-4-argon-tiered"))
	require.True(t, cs.IsModelRestricted(context.Background(), groupID, "gemini-3.8-flash-high"))
}

func TestChannelLookupMethods_VariantInheritsRootModel(t *testing.T) {
	t.Parallel()

	ch := &Channel{
		ModelPricing: []ChannelModelPricing{
			{ID: 1, Platform: PlatformAnthropic, Models: []string{"claude-opus-5-5"}, InputPrice: testPtrFloat64(5e-6)},
			{ID: 2, Platform: PlatformGemini, Models: []string{"gemini-4-argon"}, InputPrice: testPtrFloat64(2e-6)},
			{ID: 3, Platform: PlatformGemini, Models: []string{"gemini-4-argon-low"}, InputPrice: testPtrFloat64(1e-6)},
		},
	}

	got := ch.GetModelPricing("claude-opus-5.5-high")
	require.NotNil(t, got)
	require.Equal(t, int64(1), got.ID)

	gotByPlatform := ch.GetModelPricingByPlatform(PlatformGemini, "gemini-4-argon-high")
	require.NotNil(t, gotByPlatform)
	require.Equal(t, int64(2), gotByPlatform.ID)

	explicit := ch.GetModelPricingByPlatform(PlatformGemini, "gemini-4-argon-low")
	require.NotNil(t, explicit)
	require.Equal(t, int64(3), explicit.ID)

	require.Nil(t, ch.GetModelPricingByPlatform(PlatformOpenAI, "gemini-4-argon-high"))
}

func TestBillingServiceFallback_PathPrefixedExactVariantPreserved(t *testing.T) {
	t.Parallel()

	bs := NewBillingService(&config.Config{}, nil)

	kimiThinking, err := bs.GetModelPricing("kimi-k2-thinking")
	require.NoError(t, err)
	prefixed, err := bs.GetModelPricing("moonshot/kimi-k2-thinking")
	require.NoError(t, err)
	require.InDelta(t, kimiThinking.InputPricePerToken, prefixed.InputPricePerToken, 1e-12)
	require.InDelta(t, kimiThinking.OutputPricePerToken, prefixed.OutputPricePerToken, 1e-12)

	grokBase, err := bs.GetModelPricing("grok-4.6")
	require.NoError(t, err)
	grokPrefixedVariant, err := bs.GetModelPricing("xai/grok-4.6-high")
	require.NoError(t, err)
	require.InDelta(t, grokBase.InputPricePerToken, grokPrefixedVariant.InputPricePerToken, 1e-12)

	opusPrefixed, err := bs.GetModelPricing("us.anthropic.claude-opus-5-5-high")
	require.NoError(t, err)
	require.NotNil(t, opusPrefixed.FastMultiplier)
	require.InDelta(t, 2.0, *opusPrefixed.FastMultiplier, 1e-12)
}
