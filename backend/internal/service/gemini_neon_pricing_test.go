package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestGeminiNeonAndHydrogenPricingAliases(t *testing.T) {
	neonBase := &LiteLLMModelPricing{InputCostPerToken: 3e-6, OutputCostPerToken: 15e-6, CacheReadInputTokenCost: 0.15e-6}
	hydrogenBase := &LiteLLMModelPricing{InputCostPerToken: 1.5e-6, OutputCostPerToken: 7.5e-6, CacheReadInputTokenCost: 0.075e-6}
	svc := &PricingService{
		pricingData: map[string]*LiteLLMModelPricing{
			"gemini-4-neon":     neonBase,
			"gemini-4-hydrogen": hydrogenBase,
		},
	}

	for _, model := range []string{
		"gemini-4-neon",
		"gemini-4-neon-minimal",
		"gemini-4-neon-low",
		"gemini-4-neon-medium",
		"gemini-4-neon-high",
		"gemini-4-neon-xhigh",
		"gemini-4-neon-tiered",
		"models/gemini-4-neon",
		"models/gemini-4-neon-high",
		"projects/p/locations/global/publishers/google/models/gemini-4-neon-xhigh",
	} {
		t.Run(model, func(t *testing.T) {
			require.Same(t, neonBase, svc.GetIdentifiedModelPricing(model))
			require.Same(t, neonBase, svc.GetModelPricing(model))
		})
	}

	for _, model := range []string{
		"gemini-4-hydrogen",
		"gemini-4-hydrogen-minimal",
		"gemini-4-hydrogen-low",
		"gemini-4-hydrogen-medium",
		"gemini-4-hydrogen-high",
		"gemini-4-hydrogen-xhigh",
		"gemini-4-hydrogen-tiered",
		"models/gemini-4-hydrogen-high",
	} {
		t.Run(model, func(t *testing.T) {
			require.Same(t, hydrogenBase, svc.GetIdentifiedModelPricing(model))
			require.Same(t, hydrogenBase, svc.GetModelPricing(model))
		})
	}

	// A separately published tier price must take precedence over base normalization.
	tier := &LiteLLMModelPricing{InputCostPerToken: 3.5e-6}
	svc.pricingData["gemini-4-neon-high"] = tier
	require.Same(t, tier, svc.GetIdentifiedModelPricing("gemini-4-neon-high"))
	require.Equal(t, "gemini-4-neon-cyber", normalizeGeminiThinkingTierAlias("gemini-4-neon-cyber"))
}

func TestGeminiNeonFallbackBilling(t *testing.T) {
	svc := NewBillingService(&config.Config{}, nil)
	tokens := UsageTokens{InputTokens: 1_000_000, OutputTokens: 1_000_000, CacheReadTokens: 1_000_000}
	for _, model := range []string{
		"gemini-4-neon",
		"gemini-4-neon-minimal",
		"gemini-4-neon-low",
		"gemini-4-neon-medium",
		"gemini-4-neon-high",
		"gemini-4-neon-xhigh",
		"gemini-4-neon-tiered",
		"gemini-4-neon-cyber-permissive",
		"models/gemini-4-neon-high",
		"projects/p/locations/global/publishers/google/models/gemini-4-neon-xhigh",
	} {
		t.Run(model, func(t *testing.T) {
			cost, err := svc.CalculateCost(model, tokens, 1)
			require.NoError(t, err)
			require.InDelta(t, 3, cost.InputCost, 1e-12)
			require.InDelta(t, 15, cost.OutputCost, 1e-12)
			require.InDelta(t, 0.15, cost.CacheReadCost, 1e-12)
			require.InDelta(t, 18.15, cost.TotalCost, 1e-12)
			priority, err := svc.CalculateCostWithServiceTier(model, tokens, 1, "priority")
			require.NoError(t, err)
			require.InDelta(t, 18.15*1.8, priority.TotalCost, 1e-12)
			require.Zero(t, svc.CacheStoragePricePerTokenHour(model))
		})
	}
}

func TestDefaultPricingIncludesGeminiNeon(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "resources", "model-pricing", "model_prices_and_context_window.json"))
	require.NoError(t, err)
	svc := &PricingService{}
	svc.pricingData, err = svc.parsePricingData(data)
	require.NoError(t, err)
	for _, model := range []string{"gemini-4-neon", "gemini-4-neon-high", "gemini-4-neon-xhigh"} {
		pricing := svc.GetIdentifiedModelPricing(model)
		require.NotNil(t, pricing, model)
		require.Equal(t, "gemini", pricing.LiteLLMProvider, model)
		require.InDelta(t, 3e-6, pricing.InputCostPerToken, 1e-15, model)
		require.InDelta(t, 15e-6, pricing.OutputCostPerToken, 1e-15, model)
		require.InDelta(t, 0.15e-6, pricing.CacheReadInputTokenCost, 1e-15, model)
		require.InDelta(t, 5.4e-6, pricing.InputCostPerTokenPriority, 1e-15, model)
		require.InDelta(t, 27e-6, pricing.OutputCostPerTokenPriority, 1e-15, model)
		require.InDelta(t, 0.27e-6, pricing.CacheReadInputTokenCostPriority, 1e-15, model)
		require.Zero(t, pricing.LongContextInputTokenThreshold, model)
		require.Zero(t, pricing.CacheStorageCostPerTokenPerHour, model)
	}
	require.Contains(t, svc.ListModelNamesForPlatform(domain.PlatformSpec{LiteLLMProvider: "gemini"}), "gemini-4-neon")

	billing := NewBillingService(&config.Config{}, svc)
	cost, err := billing.CalculateCost("gemini-4-neon-high", UsageTokens{
		InputTokens:     74072,
		OutputTokens:    919,
		CacheReadTokens: 0,
	}, 0.4)
	require.NoError(t, err)
	require.InDelta(t, 0.236001, cost.TotalCost, 1e-9)
	require.InDelta(t, 0.0944004, cost.ActualCost, 1e-9)

	var catalog map[string]map[string]any
	require.NoError(t, json.Unmarshal(data, &catalog))
	require.Equal(t, float64(1048576), catalog["gemini-4-neon"]["max_input_tokens"])
	require.Equal(t, float64(65536), catalog["gemini-4-neon"]["max_output_tokens"])
	require.Equal(t, float64(65536), catalog["gemini-4-neon"]["max_tokens"])
}
