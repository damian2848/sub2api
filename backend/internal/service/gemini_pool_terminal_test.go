package service

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGeminiPoolTerminalMissingOrError(t *testing.T) {
	const partial = "event: response.created\ndata: " + `{"type":"response.created","sequence_number":1,"response":{"id":"resp_123","model":"neon","created_at":101}}` + "\n\n" +
		`data: {"type":"response.output_text.delta","delta":"hello","sequence_number":2,"usage":{"input_tokens":30,"output_tokens":5,"input_tokens_details":{"cached_tokens":10}}}` + "\n\n"
	for name, tail := range map[string]string{
		"eof":                  "",
		"sentinel_only":        "data: [DONE]\n\n",
		"truncated_terminal":   "event: response.completed\ndata: {\"type\":\"response.completed\",",
		"empty_terminal":       "event: response.completed\n\n",
		"non_sse_error":        `{"error":{"message":"DO_NOT_ECHO"}}`,
		"bare_error":           `data: {"error":{"message":"DO_NOT_ECHO"}}` + "\n\n",
		"event_error":          "event: error\ndata: {\"message\":\"DO_NOT_ECHO\"}\n\n",
		"false_success":        `data: {"type":"response.completed","response":{"error":{"code":"DO_NOT_ECHO"}}}` + "\n\n",
		"failed_status":        `data: {"type":"response.completed","response":{"status":"failed"}}` + "\n\n",
		"cut_arguments":        `data: {"type":"response.function_call_arguments.done","arguments":"{\"key\":"}` + "\n\n",
		"cut_item":             `data: {"type":"response.output_item.done","item":{"type":"function_call","arguments":"{"}}` + "\n\n",
		"cut_final":            `data: {"type":"response.completed","response":{"output":[{"type":"function_call","arguments":"[]"}]}}` + "\n\n",
		"error_and_completion": "data: {\"type\":\"error\"}\n\ndata: {\"type\":\"response.completed\"}\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			upstream := &geminiResponsesRecordingUpstream{responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(partial + tail))}, nil
			}}
			svc := &GeminiMessagesCompatService{cfg: &config.Config{}, httpUpstream: upstream}
			const req = `{"model":"gemini-4-neon","input":"hello","stream":true}`
			c, rec := newGinResponsesContext("/v1/responses", req, 42, nil)
			result, err := svc.ForwardAsResponses(c.Request.Context(), c, newPoolModeGeminiTestAccount(406, "https://pool.example", nil), []byte(req))
			require.Error(t, err)
			var failover *UpstreamFailoverError
			require.False(t, errors.As(err, &failover))
			require.Len(t, upstream.requests, 1)
			require.True(t, IsResponseCommitted(c))
			require.NotNil(t, result)
			require.Equal(t, 20, result.Usage.InputTokens)
			require.Equal(t, 10, result.Usage.CacheReadInputTokens)
			require.Equal(t, 5, result.Usage.OutputTokens)
			body := rec.Body.String()
			require.True(t, strings.HasPrefix(body, partial))
			require.Equal(t, 1, strings.Count(body, "event: response.failed"))
			require.NotContains(t, body, "response.completed")
			require.NotContains(t, body, "DO_NOT_ECHO")
			require.NotContains(t, body, "[DONE]")
			payload := strings.TrimSpace(strings.TrimPrefix(body, partial+"event: response.failed\ndata: "))
			require.True(t, gjson.Valid(payload))
			require.Equal(t, "resp_123", gjson.Get(payload, "response.id").String())
			require.Equal(t, int64(101), gjson.Get(payload, "response.created_at").Int())
			require.Equal(t, int64(3), gjson.Get(payload, "sequence_number").Int())
			_, marked := c.Get(OpsStreamErrorKey)
			require.True(t, marked)
		})
	}
}

func TestGeminiPoolTerminalPreservesFirstLifecycleEvent(t *testing.T) {
	for _, tc := range []struct {
		event  string
		failed bool
	}{
		{"response.completed", false}, {"response.done", false}, {"response.incomplete", false},
		{"response.failed", true}, {"response.cancelled", true}, {"response.canceled", true},
	} {
		t.Run(tc.event, func(t *testing.T) {
			first := ": keepalive\r\n\r\nevent: " + tc.event + "\r\ndata: {\"response\":{\"id\":\"resp_test\",\r\ndata: \"usage\":{\"output_tokens\":11}}}\r\n\r\n"
			body := first + "event: response.completed\ndata: {\"type\":\"response.completed\"}\n\n"
			c, rec := newGinResponsesContext("/v1/responses", "", 1, nil)
			resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}
			svc := &GeminiMessagesCompatService{}
			result, err := svc.handlePoolModeResponsesStreaming(c, resp, time.Now(), &Account{ID: 406})
			require.Equal(t, tc.failed, err != nil)
			require.Equal(t, tc.failed, IsResponseCommitted(c))
			require.Equal(t, first, rec.Body.String())
			require.True(t, result.finished)
			require.Equal(t, 11, result.usage.OutputTokens)
		})
	}
}

func TestGeminiPoolTerminalToolCountAndFinalLine(t *testing.T) {
	var state geminiPoolTerminal
	state.observe([]byte(`{"item":{"type":"function_call"}}`), "response.output_item.added")
	state.observe([]byte(`{"item":{"type":"function_call","arguments":"{}"}}`), "response.output_item.done")
	state.observe([]byte(`{"response":{"output":[{"type":"message"},{"type":"function_call","arguments":"{}"},{"type":"custom_tool_call"}]}}`), "response.completed")
	require.True(t, state.finished)
	require.Equal(t, 2, state.tools())
	const last = `data: {"type":"response.done","response":{"status":"completed","error":null}}`
	c, rec := newGinResponsesContext("/v1/responses", "", 1, nil)
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(last))}
	svc := &GeminiMessagesCompatService{}
	result, err := svc.handlePoolModeResponsesStreaming(c, resp, time.Now(), &Account{ID: 406})
	require.NoError(t, err)
	require.True(t, result.finished)
	require.Equal(t, last+"\n\n", rec.Body.String())
}
