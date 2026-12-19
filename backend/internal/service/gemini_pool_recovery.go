package service

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// Opt in only gateways that own their own sub-account retry loop. In
// particular, do not treat every Gemini API key or pool as GeminiWeb.
func geminiWebPool(a *Account) bool {
	if a == nil || a.ID <= 0 || a.Platform != PlatformGemini || a.Type != AccountTypeAPIKey || !a.IsPoolMode() || a.IsCustomErrorCodesEnabled() {
		return false
	}
	for _, id := range strings.Split(os.Getenv("GEMINIWEB_POOL_ACCOUNT_IDS"), ",") {
		if strings.TrimSpace(id) == strconv.FormatInt(a.ID, 10) {
			return true
		}
	}
	return false
}

const geminiWebRefused GatewayFailureReason = "gemini_upstream_refused"

// PrepareGeminiPoolFailure runs before handler failover, after the writer
// guard. Preserve the upstream HTTP status/body for ops and passthrough rules.
// Only string constants from this allowlist may reach a client.
func PrepareGeminiPoolFailure(a *Account, e *UpstreamFailoverError) {
	if e == nil || e.StatusCode < 500 || !geminiWebPool(a) || e.BoundUpstreamPassthrough || !e.ShouldRetryNextAccount() || e.Stage != "" {
		return
	}
	msg := strings.TrimSpace(gjson.GetBytes(e.ResponseBody, "error.message").String())
	status := e.StatusCode
	var reason GatewayFailureReason
	var message string
	var retryAfter time.Duration
	var maxRetryDelay time.Duration
	switch {
	case e.Reason == geminiWebRefused:
		reason, message = geminiWebRefused, "Gemini gateway connection refused; please retry."
		maxRetryDelay, retryAfter = 3*time.Second, time.Second
	case status == http.StatusServiceUnavailable && msg == "server is restarting; please retry":
		reason, message = "gemini_restarting", "Gemini gateway is restarting; please retry."
		maxRetryDelay, retryAfter = 3*time.Second, 2*time.Second
	case status == http.StatusServiceUnavailable && (msg == "all accounts are busy" || msg == "no account available" || msg == "POOL_EXHAUSTED"):
		reason, message = "gemini_pool_busy", "Gemini pool has no available capacity; please retry later."
		// GeminiWeb sends Retry-After: 5 when account acquisition times out.
		// Honor it once, without shortening longer provider backoffs.
		maxRetryDelay, retryAfter = 5*time.Second, 2*time.Second
	case msg == "NATIVE_QUOTA_INSUFFICIENT" || msg == "NATIVE_QUOTA_EXHAUSTED":
		reason, message = "gemini_quota_exhausted", "Gemini upstream quota is temporarily exhausted."
		status, retryAfter = http.StatusServiceUnavailable, 5*time.Second
	case msg == "MODEL_DOWNGRADE_REJECTED":
		reason, message = "gemini_model_unavailable", "Requested Gemini model unavailable; model downgrade rejected."
		status = http.StatusServiceUnavailable
	case msg == "NATIVE_TURN_TIMEOUT" || status == http.StatusGatewayTimeout:
		reason, message = "gemini_timeout", "Gemini generation timed out."
		status = http.StatusGatewayTimeout
	case msg == "TRUNCATED_TOOL_CALL" || msg == "INVALID_TOOL_JSON" || msg == "TOOL_CHOICE_NOT_SATISFIED" || msg == "MALFORMED_TOOL_CALL":
		reason, message = "gemini_tool_error", "Gemini did not produce a complete valid tool call."
	case msg == "NON_MONOTONIC_NATIVE_RESPONSE" || msg == "NATIVE_TURN_FAILED" || msg == "INCOMPLETE_NATIVE_RESPONSE" || msg == "INVALID_STRUCTURED_OUTPUT_JSON":
		reason, message = "gemini_generation_failed", "Gemini generation failed or returned incomplete output."
	default:
		// An HTML 502, EOF or reset does not prove the POST was never
		// accepted. Do not automatically replay an ambiguous generation.
		reason, message = "gemini_upstream_error", "Gemini upstream gateway request failed."
	}
	now := time.Now()
	if reset := parseRetryAfterResetTime(e.ResponseHeaders, now); reset != nil && reset.After(now) {
		retryAfter = reset.Sub(now)
	}
	e.Stage, e.Scope, e.Reason = GatewayFailureStageInference, GatewayFailureScopeProvider, reason
	e.ClientStatusCode, e.ClientMessage = status, message
	e.UpstreamRetryAfter = retryAfter
	e.RequestScopedTransient = true
	e.RetryableOnSameAccount = maxRetryDelay > 0 && retryAfter <= maxRetryDelay && a.GetPoolModeRetryCount() > 0 && !strings.EqualFold(strings.TrimSpace(e.ResponseHeaders.Get("X-Should-Retry")), "false")
	if e.RetryableOnSameAccount {
		e.SameAccountRetryMax = 1
		e.SameAccountRetryDelay = retryAfter
		if retryAfter < time.Second {
			e.SameAccountRetryDelay = time.Second
		}
	}
}

func (e *UpstreamFailoverError) IsGeminiPoolFailure() bool {
	return e != nil && e.Stage == GatewayFailureStageInference && strings.HasPrefix(string(e.Reason), "gemini_") && e.ClientMessage != "" && e.ClientStatusCode >= 500
}
