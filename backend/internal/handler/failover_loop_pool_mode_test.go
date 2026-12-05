package handler

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestHandleSelectionExhausted_PoolMode503Prevention(t *testing.T) {
	t.Run("single_pool_mode_account_503_exhausts_immediately_without_sleep", func(t *testing.T) {
		fs := NewFailoverState(3, false)
		mock := &mockTempUnscheduler{}

		// Simulate pool-mode account 326 / 392 returning 503 after upstream pool retries.
		fs.MarkPoolModeAccount(326)
		failoverErr := &service.UpstreamFailoverError{
			StatusCode:             http.StatusServiceUnavailable,
			RetryableOnSameAccount: false,
		}
		action := fs.HandleFailoverError(context.Background(), mock, 326, service.PlatformGemini, 2, failoverErr)
		require.Equal(t, FailoverContinue, action)
		require.Contains(t, fs.FailedAccountIDs, int64(326))
		require.Equal(t, 1, fs.SwitchCount)

		start := time.Now()
		exhaustAction := fs.HandleSelectionExhausted(context.Background())
		elapsed := time.Since(start)

		require.Equal(t, FailoverExhausted, exhaustAction, "single pool-mode account must not re-enter on 503")
		require.Less(t, elapsed, 200*time.Millisecond, "must not sleep 2s singleAccountBackoffDelay")
		require.Contains(t, fs.FailedAccountIDs, int64(326), "pool-mode account must remain in FailedAccountIDs")
	})

	t.Run("pool_mode_account_explicit_503_same_account_retry_still_works_before_exhaustion", func(t *testing.T) {
		fs := NewFailoverState(3, false)
		mock := &mockTempUnscheduler{}

		// Account explicitly configures 503 in pool_mode_retry_status_codes with retry_count=2.
		failoverErr := &service.UpstreamFailoverError{
			StatusCode:             http.StatusServiceUnavailable,
			RetryableOnSameAccount: true,
			SameAccountRetryDelay:  time.Millisecond,
		}

		// Retry 1 on same account
		fs.MarkPoolModeAccount(392)
		require.Equal(t, FailoverContinue, fs.HandleFailoverError(context.Background(), mock, 392, service.PlatformGemini, 2, failoverErr))
		require.Empty(t, fs.FailedAccountIDs)
		require.Equal(t, 1, fs.SameAccountRetryCount[392])

		// Retry 2 on same account
		fs.MarkPoolModeAccount(392)
		require.Equal(t, FailoverContinue, fs.HandleFailoverError(context.Background(), mock, 392, service.PlatformGemini, 2, failoverErr))
		require.Empty(t, fs.FailedAccountIDs)
		require.Equal(t, 2, fs.SameAccountRetryCount[392])

		// Retries exhausted -> switches away and puts 392 into FailedAccountIDs
		fs.MarkPoolModeAccount(392)
		require.Equal(t, FailoverContinue, fs.HandleFailoverError(context.Background(), mock, 392, service.PlatformGemini, 2, failoverErr))
		require.Contains(t, fs.FailedAccountIDs, int64(392))
		require.Len(t, mock.calls, 1)

		// Selection exhausted -> must terminate immediately without 2s re-entry storm
		start := time.Now()
		require.Equal(t, FailoverExhausted, fs.HandleSelectionExhausted(context.Background()))
		require.Less(t, time.Since(start), 200*time.Millisecond)
	})

	t.Run("mixed_pool_and_non_pool_accounts_keeps_pool_excluded_while_retrying_non_pool", func(t *testing.T) {
		fs := NewFailoverState(3, false)
		mock := &mockTempUnscheduler{}

		err503 := &service.UpstreamFailoverError{StatusCode: http.StatusServiceUnavailable}

		// 1) Pool-mode account 392 fails with 503
		fs.MarkPoolModeAccount(392)
		require.Equal(t, FailoverContinue, fs.HandleFailoverError(context.Background(), mock, 392, service.PlatformGemini, 0, err503))

		// 2) Profit-vetoed account 777 is rejected
		require.Equal(t, FailoverContinue, fs.RecordProfitVeto(777))

		// 3) Non-pool OAuth account 501 fails with 503
		require.Equal(t, FailoverContinue, fs.HandleFailoverError(context.Background(), mock, 501, service.PlatformAntigravity, 0, err503))

		require.Len(t, fs.FailedAccountIDs, 3)

		// Selection exhausted: non-pool 501 is eligible for 503 backoff retry, while 392 and 777 must stay excluded.
		start := time.Now()
		action := fs.HandleSelectionExhausted(context.Background())
		elapsed := time.Since(start)

		require.Equal(t, FailoverContinue, action)
		require.GreaterOrEqual(t, elapsed, 1500*time.Millisecond)
		require.Contains(t, fs.FailedAccountIDs, int64(392), "pool-mode account must remain excluded after reset")
		require.Contains(t, fs.FailedAccountIDs, int64(777), "profit-vetoed account must remain excluded after reset")
		require.NotContains(t, fs.FailedAccountIDs, int64(501), "non-pool account must be re-admitted for 503 retry")
	})

	t.Run("pool_mode_plus_profit_veto_only_exhausts_immediately", func(t *testing.T) {
		fs := NewFailoverState(5, false)
		mock := &mockTempUnscheduler{}

		require.Equal(t, FailoverContinue, fs.RecordProfitVeto(777))
		fs.MarkPoolModeAccount(392)
		require.Equal(t, FailoverContinue, fs.HandleFailoverError(context.Background(), mock, 392, service.PlatformGemini, 0, &service.UpstreamFailoverError{
			StatusCode: http.StatusServiceUnavailable,
		}))

		start := time.Now()
		action := fs.HandleSelectionExhausted(context.Background())
		require.Equal(t, FailoverExhausted, action)
		require.Less(t, time.Since(start), 200*time.Millisecond)
	})

	t.Run("zero_value_failover_state_nil_map_defense", func(t *testing.T) {
		var nilFS *FailoverState
		nilFS.MarkPoolModeAccount(1)
		require.Equal(t, FailoverExhausted, nilFS.HandleSelectionExhausted(context.Background()))

		zeroFS := &FailoverState{
			MaxSwitches:      3,
			FailedAccountIDs: map[int64]struct{}{326: {}},
			LastFailoverErr:  &service.UpstreamFailoverError{StatusCode: http.StatusServiceUnavailable},
			SwitchCount:      1,
		}
		zeroFS.MarkPoolModeAccount(326)
		require.Equal(t, FailoverExhausted, zeroFS.HandleSelectionExhausted(context.Background()))
	})

	t.Run("x_should_retry_false_skips_same_account_retry_on_pool_429", func(t *testing.T) {
		fs := NewFailoverState(3, false)
		mock := &mockTempUnscheduler{}
		hdr := make(http.Header)
		hdr.Set("X-Should-Retry", "false")

		fs.MarkPoolModeAccount(326)
		failoverErr := &service.UpstreamFailoverError{
			StatusCode:             http.StatusTooManyRequests,
			ResponseHeaders:        hdr,
			RetryableOnSameAccount: true,
		}
		action := fs.HandleFailoverError(context.Background(), mock, 326, service.PlatformGemini, 3, failoverErr)
		require.Equal(t, FailoverContinue, action)
		require.Equal(t, 0, fs.SameAccountRetryCount[326], "X-Should-Retry: false must bypass same-account retries")
		require.Contains(t, fs.FailedAccountIDs, int64(326))
	})
}
