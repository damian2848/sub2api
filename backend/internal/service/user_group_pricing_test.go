//go:build unit

package service

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type userGroupPricingRepoStub struct {
	UserGroupRateRepository
	byKey map[[2]int64][]ChannelModelPricing
	calls atomic.Int32
}

func (s *userGroupPricingRepoStub) GetModelPricingByUserAndGroup(_ context.Context, userID, groupID int64) ([]ChannelModelPricing, error) {
	s.calls.Add(1)
	return s.byKey[[2]int64{userID, groupID}], nil
}

func TestModelPricingResolver_UserGroupPricingPriorityAndBilling1x(t *testing.T) {
	bs := NewBillingService(&config.Config{}, nil)
	groupPrice := 0.10
	vipPrice := 0.02
	otherGroupPrice := 0.05

	group := &Group{
		ID:             10,
		Platform:       PlatformGemini,
		RateMultiplier: 0.35,
		ModelPricing: []ChannelModelPricing{
			{
				Platform:        PlatformGemini,
				Models:          []string{"gemini-2.5-pro"},
				BillingMode:     BillingModePerRequest,
				PerRequestPrice: &groupPrice,
			},
			{
				Platform:        PlatformGemini,
				Models:          []string{"gemini-2.5-flash"},
				BillingMode:     BillingModePerRequest,
				PerRequestPrice: &otherGroupPrice,
			},
		},
	}

	repo := &userGroupPricingRepoStub{
		byKey: map[[2]int64][]ChannelModelPricing{
			{100, 10}: {
				{
					Platform:        PlatformGemini,
					Models:          []string{"gemini-2.5-pro"},
					BillingMode:     BillingModePerRequest,
					PerRequestPrice: &vipPrice,
				},
			},
		},
	}

	resolver := NewModelPricingResolver(nil, bs)
	resolver.SetUserGroupPricingRepository(repo, 5*time.Minute)

	gid := group.ID
	vipUID := int64(100)
	normalUID := int64(200)

	// 1. VIP hits user×group per-request pricing: billed directly at $0.02 (1x, ignoring 0.35x / 2x multiplier).
	resolvedVIP := resolver.Resolve(context.Background(), PricingInput{
		Model:   "gemini-2.5-pro",
		UserID:  &vipUID,
		GroupID: &gid,
		Group:   group,
	})
	require.Equal(t, PricingSourceUserGroup, resolvedVIP.Source)
	require.Equal(t, BillingModePerRequest, resolvedVIP.Mode)
	require.InDelta(t, 0.02, resolvedVIP.DefaultPerRequestPrice, 1e-9)

	vipCost, err := bs.CalculateCostUnified(CostInput{
		Ctx:            context.Background(),
		Model:          "gemini-2.5-pro",
		UserID:         &vipUID,
		GroupID:        &gid,
		Group:          group,
		RequestCount:   1,
		RateMultiplier: 0.35,
		Resolver:       resolver,
		Resolved:       resolvedVIP,
	})
	require.NoError(t, err)
	require.InDelta(t, 0.02, vipCost.ActualCost, 1e-9)

	// 2. Partial override: VIP calling another model in the same group falls back to group pricing × multiplier.
	resolvedOther := resolver.Resolve(context.Background(), PricingInput{
		Model:   "gemini-2.5-flash",
		UserID:  &vipUID,
		GroupID: &gid,
		Group:   group,
	})
	require.Equal(t, PricingSourceGroup, resolvedOther.Source)
	otherCost, err := bs.CalculateCostUnified(CostInput{
		Ctx:            context.Background(),
		Model:          "gemini-2.5-flash",
		UserID:         &vipUID,
		GroupID:        &gid,
		Group:          group,
		RequestCount:   1,
		RateMultiplier: 0.35,
		Resolver:       resolver,
		Resolved:       resolvedOther,
	})
	require.NoError(t, err)
	require.InDelta(t, 0.05*0.35, otherCost.ActualCost, 1e-9)

	// 3. Cache hit for (100, 10): repo should have been queried only once for user 100.
	require.Equal(t, int32(1), repo.calls.Load())

	// 4. Normal user without override uses group pricing × multiplier.
	resolvedNormal := resolver.Resolve(context.Background(), PricingInput{
		Model:   "gemini-2.5-pro",
		UserID:  &normalUID,
		GroupID: &gid,
		Group:   group,
	})
	require.Equal(t, PricingSourceGroup, resolvedNormal.Source)
	normalCost, err := bs.CalculateCostUnified(CostInput{
		Ctx:            context.Background(),
		Model:          "gemini-2.5-pro",
		UserID:         &normalUID,
		GroupID:        &gid,
		Group:          group,
		RequestCount:   1,
		RateMultiplier: 0.35,
		Resolver:       resolver,
		Resolved:       resolvedNormal,
	})
	require.NoError(t, err)
	require.InDelta(t, 0.10*0.35, normalCost.ActualCost, 1e-9)

	// 5. Cache invalidation picks up updated exclusive price immediately.
	updatedVIPPrice := 0.015
	repo.byKey[[2]int64{100, 10}] = []ChannelModelPricing{
		{
			Platform:        PlatformGemini,
			Models:          []string{"gemini-2.5-pro"},
			BillingMode:     BillingModePerRequest,
			PerRequestPrice: &updatedVIPPrice,
		},
	}
	InvalidateAllUserGroupPricingCaches(group.ID)
	resolvedAfter := resolver.Resolve(context.Background(), PricingInput{
		Model:   "gemini-2.5-pro",
		UserID:  &vipUID,
		GroupID: &gid,
		Group:   group,
	})
	require.Equal(t, PricingSourceUserGroup, resolvedAfter.Source)
	require.InDelta(t, 0.015, resolvedAfter.DefaultPerRequestPrice, 1e-9)
}

func TestAdminService_BatchSetAndClearGroupPricingOverrides(t *testing.T) {
	price := 0.03
	repo := &userGroupRateRepoStubForGroupRate{}
	svc := &adminServiceImpl{userGroupRateRepo: repo}

	err := svc.BatchSetGroupPricingOverrides(context.Background(), 10, []GroupPricingOverrideInput{
		{
			UserID: 7,
			ModelPricing: []ChannelModelPricing{
				{
					Platform:        PlatformGemini,
					Models:          []string{" gemini-2.5-pro "},
					BillingMode:     BillingModePerRequest,
					PerRequestPrice: &price,
				},
			},
		},
	})
	require.NoError(t, err)
	require.Equal(t, int64(10), repo.pricingSyncedGroupID)
	require.Len(t, repo.pricingSyncedEntries, 1)
	require.Equal(t, []string{"gemini-2.5-pro"}, repo.pricingSyncedEntries[0].ModelPricing[0].Models)

	err = svc.ClearGroupPricingOverrides(context.Background(), 10)
	require.NoError(t, err)
	require.Equal(t, int64(10), repo.pricingClearedGroupID)
}
