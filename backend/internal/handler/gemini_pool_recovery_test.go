package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGeminiPoolRecovery(t *testing.T) {
	t.Setenv("GEMINIWEB_POOL_ACCOUNT_IDS", "326, 406")
	a := &service.Account{ID: 406, Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"pool_mode": true, "pool_mode_retry_status_codes": []any{401., 403.}}}
	for _, tc := range []struct {
		msg        string
		up, client int
		code       string
		after      string
		retry      bool
	}{
		{"all accounts are busy", 503, 503, "gemini_pool_busy", "2", true},
		{"NATIVE_QUOTA_INSUFFICIENT", 502, 503, "gemini_quota_exhausted", "5", false},
		{"NATIVE_TURN_TIMEOUT", 502, 504, "gemini_timeout", "", false},
		{"TRUNCATED_TOOL_CALL", 502, 502, "gemini_tool_error", "", false},
		{"NON_MONOTONIC_NATIVE_RESPONSE", 502, 502, "gemini_generation_failed", "", false},
		{"MODEL_DOWNGRADE_REJECTED", 502, 503, "gemini_model_unavailable", "", false},
		{"private diagnostics", 502, 502, "gemini_upstream_error", "", false},
	} {
		t.Run(tc.code, func(t *testing.T) {
			e := &service.UpstreamFailoverError{StatusCode: tc.up, ResponseBody: []byte(`{"error":{"message":"` + tc.msg + `"}}`)}
			service.PrepareGeminiPoolFailure(a, e)
			require.Equal(t, tc.retry, e.RetryableOnSameAccount)
			require.Equal(t, tc.up, e.StatusCode)
			var h GatewayHandler
			for _, path := range []string{"/v1/responses", "/v1/chat/completions", "/v1/messages", "/v1beta/models"} {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest(http.MethodPost, path, nil)
				switch path {
				case "/v1/responses":
					h.handleResponsesFailoverExhausted(c, e, false)
				case "/v1/chat/completions":
					h.handleCCFailoverExhausted(c, e, false)
				case "/v1/messages":
					h.handleFailoverExhausted(c, e, service.PlatformGemini, false)
				default:
					h.handleGeminiFailoverExhausted(c, e)
				}
				require.Equal(t, tc.client, w.Code, path)
				require.Equal(t, tc.after, w.Header().Get("Retry-After"), path)
				require.Contains(t, w.Body.String(), e.ClientMessage)
				require.NotContains(t, w.Body.String(), "private diagnostics")
				if path != "/v1beta/models" {
					require.Contains(t, w.Body.String(), tc.code)
				}
			}
		})
	}
}

func TestGeminiPoolBusyRetriesOnceOnSameAccount(t *testing.T) {
	t.Setenv("GEMINIWEB_POOL_ACCOUNT_IDS", "406")
	a := &service.Account{ID: 406, Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"pool_mode": true}}
	newBusyErr := func(headers http.Header) *service.UpstreamFailoverError {
		e := &service.UpstreamFailoverError{StatusCode: 503, ResponseBody: []byte(`{"error":{"message":"all accounts are busy"}}`), ResponseHeaders: headers}
		service.PrepareGeminiPoolFailure(a, e)
		return e
	}
	e := newBusyErr(nil)
	require.Equal(t, 2*time.Second, sameAccountRetryDelayFor(e, 1))
	require.True(t, sameAccountRetryAllowed(e, 0, 3))
	require.False(t, sameAccountRetryAllowed(e, 1, 3))

	busy := newBusyErr(http.Header{"Retry-After": {"5"}})
	require.Equal(t, 5*time.Second, sameAccountRetryDelayFor(busy, 1))
	require.True(t, sameAccountRetryAllowed(busy, 0, 3))
	require.False(t, sameAccountRetryAllowed(busy, 1, 3))
	require.False(t, newBusyErr(http.Header{"Retry-After": {"6"}}).RetryableOnSameAccount)
	require.False(t, newBusyErr(http.Header{"Retry-After": {"5"}, "X-Should-Retry": {"false"}}).RetryableOnSameAccount)

	a.Credentials["pool_mode_retry_count"] = 0
	require.False(t, newBusyErr(nil).RetryableOnSameAccount)
	a.Credentials["pool_mode_retry_count"] = 3
	require.False(t, newBusyErr(http.Header{"X-Should-Retry": {"false"}}).RetryableOnSameAccount)
	require.False(t, newBusyErr(http.Header{"Retry-After": {"45"}}).RetryableOnSameAccount)
}

func TestGeminiPoolSingleRestartRetry(t *testing.T) {
	t.Setenv("GEMINIWEB_POOL_ACCOUNT_IDS", "406")
	a := &service.Account{ID: 406, Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"pool_mode": true}}
	newErr := func(headers http.Header) *service.UpstreamFailoverError {
		e := &service.UpstreamFailoverError{StatusCode: 503, ResponseBody: []byte(`{"error":{"message":"server is restarting; please retry"}}`), ResponseHeaders: headers}
		service.PrepareGeminiPoolFailure(a, e)
		return e
	}
	e := newErr(nil)
	require.True(t, e.IsGeminiPoolFailure())
	require.Equal(t, 2*time.Second, sameAccountRetryDelayFor(e, 1))
	require.True(t, sameAccountRetryAllowed(e, 0, 3))
	require.False(t, sameAccountRetryAllowed(e, 1, 3))
	require.True(t, e.RequestScopedTransient)
	fs := NewFailoverState(3, false)
	fs.MarkPoolModeAccount(a.ID)
	e.SameAccountRetryDelay = time.Millisecond
	gw := &service.GatewayService{}
	require.Equal(t, FailoverContinue, fs.HandleFailoverError(context.Background(), gw, a.ID, a.Platform, 3, e))
	require.Empty(t, fs.FailedAccountIDs)
	require.Equal(t, FailoverContinue, fs.HandleFailoverError(context.Background(), gw, a.ID, a.Platform, 3, e))
	require.Equal(t, FailoverExhausted, fs.HandleSelectionExhausted(context.Background()))
	require.False(t, newErr(http.Header{"X-Should-Retry": {"false"}}).RetryableOnSameAccount)
	require.False(t, newErr(http.Header{"Retry-After": {"5"}}).RetryableOnSameAccount)
	require.False(t, newErr(http.Header{"Retry-After": {"45"}}).RetryableOnSameAccount)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	n, _ := c.Writer.Write([]byte(": ping\n\n"))
	recordGatewayStreamHeartbeat(c, n)
	(&GatewayHandler{}).handleResponsesFailoverExhausted(c, e, true)
	require.Contains(t, w.Body.String(), "event: response.failed")
	require.Contains(t, w.Body.String(), "gemini_restarting")
	require.Empty(t, w.Header().Get("Retry-After"))
	a.Credentials["pool_mode_retry_count"] = 0
	require.False(t, newErr(nil).RetryableOnSameAccount)
	a.ID = 408
	require.False(t, newErr(nil).IsGeminiPoolFailure())
}
