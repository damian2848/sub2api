package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// Gemini's [DONE] and a clean transport EOF do not attest to generation
// completion. Only a candidate finish or prompt block can do so. Keep failure
// labels bounded: neither error text nor model/tool arguments go into logs.
type geminiCompatTerminal struct {
	finish        string
	tools         int
	failure       string
	status        int
	readErr       error
	errorEvent    bool
	moreArgs      bool
	usageCounters geminiUsageCounters
}

func (t *geminiCompatTerminal) decode(line string, usage *ClaudeUsage) ([]byte, map[string]any) {
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "event:") {
		t.errorEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:")) == "error"
		return nil, nil
	}
	if !strings.HasPrefix(line, "data:") {
		return nil, nil
	}
	payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
	if payload == "" || payload == "[DONE]" {
		return nil, nil
	}
	raw := []byte(payload)
	// Never unwrap past an outer error, even if the envelope also includes
	// a response object. Accept both API key and Code Assist event shapes.
	if inner := gjson.GetBytes(raw, "response"); inner.IsObject() && gjson.ValidBytes(raw) && gjson.GetBytes(raw, "error").Type == gjson.Null {
		raw = []byte(inner.Raw)
	}
	var frame map[string]any
	if json.Unmarshal(raw, &frame) != nil || frame == nil {
		t.failure = "invalid_frame"
		return nil, nil
	}
	if u := t.usageCounters.observe(raw); u != nil {
		*usage = *u
	}
	if frame["error"] != nil || frame["type"] == "error" || t.errorEvent {
		t.failure = "upstream_error"
		if sig, ok := detectGeminiResponseSignal(raw); ok && sig.Kind == geminiSignalError {
			t.status = sig.Status
			// These exact GeminiWeb codes are safe to report. Never relay
			// arbitrary upstream error messages or serialized request content.
			code, _, _ := strings.Cut(sig.Message, ": ")
			switch code {
			case "NATIVE_RESPONSE_REFUSED", "TOOL_CHOICE_NOT_SATISFIED", "TRUNCATED_TOOL_CALL", "NATIVE_TURN_FAILED", "NATIVE_TURN_TIMEOUT", "NON_MONOTONIC_NATIVE_RESPONSE", "NATIVE_QUOTA_INSUFFICIENT", "NATIVE_QUOTA_EXHAUSTED", "MODEL_DOWNGRADE_REJECTED":
				t.failure = strings.ToLower(code)
			}
		}
		return nil, nil
	}
	if fb, ok := frame["promptFeedback"].(map[string]any); ok {
		if reason, _ := fb["blockReason"].(string); reason != "" && reason != "BLOCKED_REASON_UNSPECIFIED" {
			t.finish = "SAFETY"
		}
	}
	fr := strings.ToUpper(strings.TrimSpace(extractGeminiFinishReason(frame)))
	switch {
	case fr == "", fr == "FINISH_REASON_UNSPECIFIED": // intermediate frame
	case fr == "STOP", fr == "MAX_TOKENS", isGeminiContentFilterFinishReason(fr):
		if t.finish == "" || t.finish == "STOP" || isGeminiContentFilterFinishReason(fr) {
			t.finish = fr
		}
	case fr == "MALFORMED_FUNCTION_CALL", fr == "UNEXPECTED_TOOL_CALL", fr == "TOO_MANY_TOOL_CALLS":
		t.failure = "invalid_tool_call"
	default:
		t.failure = "invalid_finish_reason"
	}
	return raw, frame
}

// Only missing arguments on a named no-argument call can default to {}.
// Unsupported structured partialArgs must not become an executable empty call.
func (t *geminiCompatTerminal) validPart(part map[string]any) bool {
	v, exists := part["functionCall"]
	if !exists {
		return true
	}
	fc, _ := v.(map[string]any)
	name, _ := fc["name"].(string)
	if strings.TrimSpace(name) == "" || (fc["partialArgs"] != nil && fc["args"] == nil) {
		t.failure = "invalid_tool_call"
		return false
	}
	return true
}

// Call before closing any tool block, including transitions to a different
// tool, thinking or text. A syntactically valid JSON scalar is not tool input.
func (t *geminiCompatTerminal) validTool(args string) bool {
	args = strings.TrimSpace(args)
	if t.moreArgs || !strings.HasPrefix(args, "{") || !json.Valid([]byte(args)) {
		t.failure = "incomplete_tool_arguments"
		return false
	}
	return true
}

func (t *geminiCompatTerminal) stopReason() string {
	switch {
	case isGeminiContentFilterFinishReason(t.finish):
		return "refusal"
	case t.finish == "MAX_TOKENS":
		return "max_tokens"
	case t.tools > 0:
		return "tool_use"
	default:
		return "end_turn"
	}
}

func (t *geminiCompatTerminal) log(c *gin.Context, protocol string) {
	logGeminiTerminal(c, protocol, t.finish, t.tools, t.failure)
}

func logGeminiTerminal(c *gin.Context, protocol, finish string, tools int, failure string) {
	ctx := context.Background()
	if c != nil && c.Request != nil {
		ctx = c.Request.Context()
	}
	logger.FromContext(ctx).Info("gemini.stream_terminal", zap.String("protocol", protocol), zap.String("finish", finish), zap.Int("tools", tools), zap.String("failure", failure), zap.Bool("context_done", ctx.Err() != nil))
}

// A failure after message_start/response.created is final: return an ordinary
// error (not a failover request) and keep measured usage for the caller.
func (t *geminiCompatTerminal) fail(c *gin.Context, result *geminiStreamResult, write func(*anthropicCompatStreamFailure)) (*geminiStreamResult, error) {
	if t.failure == "" {
		t.failure = "missing_finish_reason"
	}
	result.finished = false
	if errors.Is(t.readErr, context.Canceled) || (c.Request != nil && c.Request.Context().Err() != nil) {
		result.clientDisconnect = true
		if result.usage.hasObservedTokens() || observedGeminiImageOutputs(c) > 0 {
			return result, nil
		}
		return nil, context.Canceled
	}
	if t.status < 400 || t.status > 599 {
		t.status = http.StatusBadGateway
	}
	msg := "Gemini stream failed: " + t.failure
	code := "gemini_" + t.failure
	setOpsUpstreamError(c, t.status, msg, "")
	MarkOpsStreamFailure(c, "upstream_error", code, msg, t.status)
	MarkResponseCommitted(c)
	write(&anthropicCompatStreamFailure{errType: code, message: msg})
	if !result.usage.hasObservedTokens() {
		result = nil
	}
	if t.readErr != nil {
		return result, fmt.Errorf("stream read error: %w", t.readErr)
	}
	return result, errors.New(msg)
}
