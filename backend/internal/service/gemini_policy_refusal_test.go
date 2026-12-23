package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const geminiPolicyRefusalBody = `{"error":{"code":422,"message":"NATIVE_RESPONSE_REFUSED: Google declined this request under its usage policy; change the request instead of retrying it","status":"FAILED_PRECONDITION"}}`

func TestGeminiPolicyRefusalKeeps422ForOpenAIClients(t *testing.T) {
	for _, protocol := range []geminiOpenAIProtocol{geminiOpenAIProtocolChatCompletions, geminiOpenAIProtocolResponses} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		s := &GeminiMessagesCompatService{}
		require.Error(t, s.writeGeminiOpenAIMappedError(c, protocol, nil, http.StatusUnprocessableEntity, "req", []byte(geminiPolicyRefusalBody)))
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
		require.Contains(t, gjson.Get(rec.Body.String(), "error.message").String(), "Google declined this request")
		require.False(t, s.shouldFailoverGeminiUpstreamError(http.StatusUnprocessableEntity))
		require.False(t, s.shouldRetryGeminiUpstreamError(nil, http.StatusUnprocessableEntity))
	}
}

func TestGeminiPolicyRefusalInsideStreamIsNamed(t *testing.T) {
	const thought = `data: {"candidates":[{"content":{"parts":[{"thought":true,"text":"thinking"}]}}]}` + "\n\n"
	for _, protocol := range []string{"messages", "chat", "responses"} {
		_, _, err, body := runGeminiCompatTerminal(t, protocol, strings.NewReader(thought+"data: "+geminiPolicyRefusalBody+"\n\n"), 0)
		require.Error(t, err)
		require.Contains(t, body, "native_response_refused")
		require.NotContains(t, body, `"finish_reason":"stop"`)
		require.NotContains(t, body, "[DONE]")
	}
}

func TestGeminiPolicyRefusalKeeps422ForClaudeClients(t *testing.T) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	s := &GeminiMessagesCompatService{}
	require.Error(t, s.writeGeminiMappedError(c, &Account{ID: 1, Platform: PlatformGemini}, http.StatusUnprocessableEntity, "req", []byte(geminiPolicyRefusalBody)))
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	require.Contains(t, gjson.Get(rec.Body.String(), "error.message").String(), "Google declined this request")
}
