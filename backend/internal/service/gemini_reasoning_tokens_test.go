package service

import (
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

const (
	geminiUsageWithThoughts    = `{"candidates":[{"content":{"parts":[{"text":"hello"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":158,"candidatesTokenCount":429,"thoughtsTokenCount":477,"totalTokenCount":1064}}`
	geminiUsageWithoutThoughts = `{"candidates":[{"content":{"parts":[{"text":"hello"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":158,"candidatesTokenCount":429}}`
)

func newGeminiReasoningTest(contentType, body string) (*GeminiMessagesCompatService, *gin.Context, *httptest.ResponseRecorder, *http.Response) {
	gin.SetMode(gin.TestMode)
	svc := &GeminiMessagesCompatService{cfg: &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}}}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	return svc, c, rec, &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{contentType}}, Body: io.NopCloser(strings.NewReader(body))}
}

// Thinking tokens are shown as a breakdown and stay inside completion_tokens.
func TestGeminiChatCompletionsReportsReasoningTokens(t *testing.T) {
	svc, c, rec, resp := newGeminiReasoningTest("application/json", geminiUsageWithThoughts)
	usage, err := svc.handleOpenAINonStreamingResponseFromGemini(c.Request.Context(), c, resp, "gemini-4-neon", false, geminiOpenAIForwardOptions{protocol: geminiOpenAIProtocolChatCompletions})
	require.NoError(t, err)
	require.Equal(t, 906, usage.OutputTokens)
	body := rec.Body.String()
	require.EqualValues(t, 906, gjson.Get(body, "usage.completion_tokens").Int(), body)
	require.EqualValues(t, 1064, gjson.Get(body, "usage.total_tokens").Int(), body)
	require.EqualValues(t, 477, gjson.Get(body, "usage.completion_tokens_details.reasoning_tokens").Int(), body)

	svc, c, rec, resp = newGeminiReasoningTest("application/json", geminiUsageWithoutThoughts)
	usage, err = svc.handleOpenAINonStreamingResponseFromGemini(c.Request.Context(), c, resp, "gemini-4-neon", false, geminiOpenAIForwardOptions{protocol: geminiOpenAIProtocolChatCompletions})
	require.NoError(t, err)
	require.Equal(t, 429, usage.OutputTokens)
	require.False(t, gjson.Get(rec.Body.String(), "usage.completion_tokens_details.reasoning_tokens").Exists())
}

func TestGeminiChatCompletionsStreamReportsReasoningTokens(t *testing.T) {
	svc, c, rec, resp := newGeminiReasoningTest("text/event-stream", "data: "+geminiUsageWithThoughts+"\n\n")
	result, err := svc.handleChatCompletionsStreamingResponseFromGemini(c, resp, time.Now(), "gemini-4-neon", false, true)
	require.NoError(t, err)
	require.Equal(t, 906, result.usage.OutputTokens)
	var usage gjson.Result
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		if u := gjson.Get(strings.TrimPrefix(line, "data: "), "usage"); u.IsObject() {
			usage = u
		}
	}
	require.EqualValues(t, 906, usage.Get("completion_tokens").Int(), rec.Body.String())
	require.EqualValues(t, 477, usage.Get("completion_tokens_details.reasoning_tokens").Int(), rec.Body.String())
}

func TestGeminiResponsesReportsReasoningTokens(t *testing.T) {
	svc, c, rec, resp := newGeminiReasoningTest("application/json", geminiUsageWithThoughts)
	_, err := svc.handleOpenAINonStreamingResponseFromGemini(c.Request.Context(), c, resp, "gemini-4-neon", false, geminiOpenAIForwardOptions{protocol: geminiOpenAIProtocolResponses})
	require.NoError(t, err)
	body := rec.Body.String()
	require.EqualValues(t, 906, gjson.Get(body, "usage.output_tokens").Int(), body)
	require.EqualValues(t, 477, gjson.Get(body, "usage.output_tokens_details.reasoning_tokens").Int(), body)
}
