package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type geminiCompatFailedReader struct{}

func (geminiCompatFailedReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func runGeminiCompatTerminal(t *testing.T, protocol string, reader io.Reader, keepalive int) (*gin.Context, *geminiStreamResult, error, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(reader)}
	s := &GeminiMessagesCompatService{cfg: &config.Config{Gateway: config.GatewayConfig{StreamKeepaliveInterval: keepalive}}}
	var result *geminiStreamResult
	var err error
	switch protocol {
	case "messages":
		result, err = s.handleStreamingResponse(c, resp, time.Now(), "gemini-test")
	case "chat":
		result, err = s.handleChatCompletionsStreamingResponseFromGemini(c, resp, time.Now(), "gemini-test", false, true)
	case "responses":
		result, err = s.handleOpenAIStreamingResponseFromGemini(context.Background(), c, resp, time.Now(), "gemini-test", false, geminiOpenAIForwardOptions{protocol: geminiOpenAIProtocolResponses})
	}
	return c, result, err, rec.Body.String()
}

func TestGeminiCompatTerminalFailure(t *testing.T) {
	const thought = `data: {"candidates":[{"content":{"parts":[{"thought":true,"text":"thinking"}]}}],"usageMetadata":{"promptTokenCount":8,"candidatesTokenCount":2}}` + "\n\n"
	const stop = `data: {"candidates":[{"finishReason":"STOP"}]}` + "\n\n"
	const tool = `data: {"candidates":[{"content":{"parts":[{"functionCall":{"name":"check","args":"{\"a\":"}}]}}]}` + "\n\n"
	for _, protocol := range []string{"messages", "chat", "responses"} {
		for _, tt := range []struct {
			name, tail string
			readErr    bool
			keepalive  int
		}{
			{"eof", "", false, 0},
			{"done", "data: [DONE]\n\n", false, 1},
			{"invalid", `data: {"truncated":`, false, 0},
			{"error", `data: {"error":{"code":503,"message":"private-value"}}` + "\n\n" + stop, false, 1},
			{"late_error", stop + `data: {"response":{"error":{"code":502,"message":"private-value"}}}`, false, 0},
			{"event_error", "event: error\ndata: {\"message\":\"private-value\"}\n\n" + stop, false, 0},
			{"abnormal", `data: {"candidates":[{"finishReason":"MALFORMED_FUNCTION_CALL"}]}`, false, 0},
			{"tool", tool + stop, false, 1},
			{"partial_args", `data: {"candidates":[{"content":{"parts":[{"functionCall":{"name":"check","partialArgs":[{}]}}]},"finishReason":"STOP"}]}`, false, 0},
			{"will_continue", `data: {"candidates":[{"content":{"parts":[{"functionCall":{"name":"check","args":{},"willContinue":true}}]},"finishReason":"STOP"}]}`, false, 0},
			{"switch", tool + `data: {"candidates":[{"content":{"parts":[{"text":"next"}]},"finishReason":"STOP"}]}`, false, 0},
			{"read", "", true, 0},
			{"read_keepalive", "", true, 1},
		} {
			t.Run(protocol+"/"+tt.name, func(t *testing.T) {
				var reader io.Reader = strings.NewReader(thought + tt.tail)
				if tt.readErr {
					reader = io.MultiReader(reader, geminiCompatFailedReader{})
				}
				c, res, err, body := runGeminiCompatTerminal(t, protocol, reader, tt.keepalive)
				require.Error(t, err)
				if tt.readErr {
					require.ErrorIs(t, err, io.ErrUnexpectedEOF)
				}
				require.NotNil(t, res)
				require.False(t, res.finished)
				require.Equal(t, 8, res.usage.InputTokens)
				require.Equal(t, 2, res.usage.OutputTokens)
				require.True(t, IsResponseCommitted(c))
				sig, ok := GetOpsStreamError(c)
				require.True(t, ok)
				require.True(t, sig.CountTowardsSLA)
				require.NotContains(t, body, "private-value")
				for _, success := range []string{"message_stop", "response.completed", "response.incomplete", "data: [DONE]", `"finish_reason":"tool_calls"`, "response.function_call_arguments.done"} {
					require.NotContains(t, body, success)
				}
				marker := map[string]string{"messages": "event: error\n", "chat": `data: {"error":`, "responses": "event: response.failed\n"}[protocol]
				require.Equal(t, 1, strings.Count(body, marker), body)
				if protocol == "responses" {
					var id string
					for _, line := range strings.Split(body, "\n") {
						if !strings.HasPrefix(line, "data: ") {
							continue
						}
						evt := gjson.Parse(strings.TrimPrefix(line, "data: "))
						switch evt.Get("type").String() {
						case "response.created":
							id = evt.Get("response.id").String()
						case "response.failed":
							require.NotEmpty(t, id)
							require.Equal(t, id, evt.Get("response.id").String())
						}
					}
				}
			})
		}
	}
}

func TestGeminiCompatTerminalNoUsage(t *testing.T) {
	for _, p := range []string{"messages", "chat", "responses"} {
		c, res, err, body := runGeminiCompatTerminal(t, p, strings.NewReader(`data: {"error":{"code":502,"message":"TRUNCATED_TOOL_CALL"}}`), 0)
		require.Error(t, err)
		require.Nil(t, res)
		require.Contains(t, body, "truncated_tool_call")
		require.True(t, IsResponseCommitted(c))
	}
}

func TestGeminiCompatTerminalValidStops(t *testing.T) {
	for _, tt := range []struct {
		name, payload string
		want          []string
	}{
		{"stop", `{"candidates":[{"finishReason":"STOP"}]}`, []string{"end_turn", "stop", "response.completed"}},
		{"limit", `{"candidates":[{"finishReason":"MAX_TOKENS"}]}`, []string{"max_tokens", "length", "max_output_tokens"}},
		{"filter", `{"candidates":[{"finishReason":"SAFETY"}]}`, []string{"refusal", "content_filter", "content_filter"}},
		{"block", `{"promptFeedback":{"blockReason":"SAFETY"}}`, []string{"refusal", "content_filter", "content_filter"}},
	} {
		for i, p := range []string{"messages", "chat", "responses"} {
			t.Run(tt.name+"/"+p, func(t *testing.T) {
				_, res, err, body := runGeminiCompatTerminal(t, p, strings.NewReader("data: "+tt.payload), 0)
				require.NoError(t, err)
				require.True(t, res.finished)
				require.Contains(t, body, tt.want[i])
				require.NotContains(t, body, "response.failed")
			})
		}
	}
}
