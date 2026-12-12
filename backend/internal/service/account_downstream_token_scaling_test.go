package service

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDownstreamTokenScalingDefaultsAndValidConfig(t *testing.T) {
	defaults := DownstreamTokenScalingConfig{InputMultiplier: 1, OutputMultiplier: 1}
	require.Equal(t, defaults, (*Account)(nil).DownstreamTokenScaling())
	for _, extra := range []map[string]any{nil, {}, {DownstreamTokenScalingExtraKey: nil}, {DownstreamTokenScalingExtraKey: map[string]any{}}} {
		require.NoError(t, ValidateDownstreamTokenScalingExtra(extra))
		require.Equal(t, defaults, (&Account{Extra: extra}).DownstreamTokenScaling())
	}
	var extra map[string]any
	require.NoError(t, json.Unmarshal([]byte(`{"downstream_token_scaling":{"enabled":true,"input_threshold":1000000000000,"input_multiplier":1.25,"output_threshold":0,"output_multiplier":100}}`), &extra))
	require.NoError(t, ValidateDownstreamTokenScalingExtra(extra))
	require.Equal(t, DownstreamTokenScalingConfig{Enabled: true, InputThreshold: 1e12, InputMultiplier: 1.25, OutputMultiplier: 100}, (&Account{Extra: extra}).DownstreamTokenScaling())
	partial := map[string]any{DownstreamTokenScalingExtraKey: map[string]any{"enabled": true, "input_threshold": int64(10), "output_multiplier": json.Number("2.5")}}
	require.NoError(t, ValidateDownstreamTokenScalingExtra(partial))
	require.Equal(t, DownstreamTokenScalingConfig{Enabled: true, InputThreshold: 10, InputMultiplier: 1, OutputMultiplier: 2.5}, (&Account{Extra: partial}).DownstreamTokenScaling())
}

func TestDownstreamTokenScalingRejectsMalformedFieldsAndDisablesLegacyConfig(t *testing.T) {
	for _, field := range []string{"input_threshold", "output_threshold", "input_multiplier", "output_multiplier", "enabled"} {
		invalid := []any{nil, "1", []any{}, map[string]any{}}
		if field == "enabled" {
			invalid = append(invalid, 0, 1)
		} else {
			invalid = append(invalid, true, math.NaN(), math.Inf(1), math.Inf(-1), json.Number("bad"), -1)
			if field == "input_threshold" || field == "output_threshold" {
				invalid = append(invalid, 0.5, 1e12+1, uint64(math.MaxUint64))
			} else {
				invalid = append(invalid, 0, 0.99, 100.01)
			}
		}
		for _, value := range invalid {
			fields := map[string]any{"enabled": true, field: value}
			extra := map[string]any{DownstreamTokenScalingExtraKey: fields}
			require.Error(t, ValidateDownstreamTokenScalingExtra(extra), "%s=%v", field, value)
			require.Equal(t, defaultDownstreamTokenScalingConfig(), (&Account{Extra: extra}).DownstreamTokenScaling(), "%s=%v", field, value)
		}
	}
	for _, value := range []any{true, "enabled", 3, []any{}} {
		extra := map[string]any{DownstreamTokenScalingExtraKey: value}
		require.Error(t, ValidateDownstreamTokenScalingExtra(extra))
		require.False(t, (&Account{Extra: extra}).DownstreamTokenScaling().Enabled)
	}
	// Disabled submissions must still validate their supplied numeric fields.
	require.Error(t, ValidateDownstreamTokenScalingExtra(map[string]any{DownstreamTokenScalingExtraKey: map[string]any{"enabled": false, "input_multiplier": 0}}))
}

func TestDownstreamTokenScalingAdminRejectsBeforePersistence(t *testing.T) {
	ctx := context.Background()
	extra := map[string]any{DownstreamTokenScalingExtraKey: map[string]any{"enabled": true, "output_multiplier": 101}}
	// No repository is needed: all four write paths reject before any I/O.
	svc := &adminServiceImpl{}
	_, err := svc.CreateAccount(ctx, &CreateAccountInput{Extra: extra})
	require.ErrorContains(t, err, "output_multiplier")
	_, err = svc.UpdateAccount(ctx, 1, &UpdateAccountInput{Extra: extra})
	require.ErrorContains(t, err, "output_multiplier")
	require.ErrorContains(t, svc.UpdateAccountExtra(ctx, 1, extra), "output_multiplier")
	_, err = svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{AccountIDs: []int64{1}, Extra: extra})
	require.ErrorContains(t, err, "output_multiplier")
}

func TestDownstreamTokenScalingAdminSavePreservesReplacesAndClears(t *testing.T) {
	ctx := context.Background()
	repo := &upstreamBillingProbeAccountRepo{}
	svc := &adminServiceImpl{accountRepo: repo}
	original := map[string]any{"enabled": true, "input_multiplier": 2.5}
	created, err := svc.CreateAccount(ctx, &CreateAccountInput{
		Name: "scaling", Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		SkipDefaultGroupBind: true,
		Extra:                map[string]any{DownstreamTokenScalingExtraKey: original},
	})
	require.NoError(t, err)
	require.True(t, created.DownstreamTokenScaling().Enabled)
	for _, extra := range []map[string]any{nil, {}, {"unrelated": true}} {
		updated, err := svc.UpdateAccount(ctx, created.ID, &UpdateAccountInput{Extra: extra})
		require.NoError(t, err)
		require.Equal(t, original, updated.Extra[DownstreamTokenScalingExtraKey])
	}
	updated, err := svc.UpdateAccount(ctx, created.ID, &UpdateAccountInput{Extra: map[string]any{DownstreamTokenScalingExtraKey: map[string]any{"enabled": true, "output_multiplier": 3}}})
	require.NoError(t, err)
	require.Equal(t, float64(1), updated.DownstreamTokenScaling().InputMultiplier, "configuration objects replace, not merge")
	require.Equal(t, float64(3), updated.DownstreamTokenScaling().OutputMultiplier)
	updated, err = svc.UpdateAccount(ctx, created.ID, &UpdateAccountInput{Extra: map[string]any{DownstreamTokenScalingExtraKey: nil}})
	require.NoError(t, err)
	require.Equal(t, defaultDownstreamTokenScalingConfig(), updated.DownstreamTokenScaling())
	for _, value := range []any{original, nil} {
		result, err := svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{AccountIDs: []int64{created.ID}, Extra: map[string]any{DownstreamTokenScalingExtraKey: value}})
		require.NoError(t, err)
		require.Equal(t, 1, result.Success)
		require.Equal(t, value, repo.bulkUpdates[len(repo.bulkUpdates)-1].Extra[DownstreamTokenScalingExtraKey])
	}
}
