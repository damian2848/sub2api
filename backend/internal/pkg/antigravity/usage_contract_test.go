//go:build unit

package antigravity

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Gemini usageMetadata 只有 cachedContentTokenCount（缓存命中），没有缓存写入的 token 类别：
// 两条转换路径产出的 Claude usage 中 cache_creation_input_tokens 恒为 0，缓存命中计入
// cache_read_input_tokens 并从 input_tokens 中扣除。
func TestGeminiUsageMapping_NoCacheCreationTokens(t *testing.T) {
	const geminiBody = `{"candidates":[{"content":{"parts":[{"text":"hi"}],"role":"model"},"finishReason":"STOP"}],` +
		`"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":20,"cachedContentTokenCount":30,"thoughtsTokenCount":5}}`

	t.Run("non-stream", func(t *testing.T) {
		_, usage, err := TransformGeminiToClaude([]byte(geminiBody), "gemini-3.1-pro-preview")
		require.NoError(t, err)
		require.NotNil(t, usage)
		require.Equal(t, 70, usage.InputTokens)
		require.Equal(t, 25, usage.OutputTokens)
		require.Equal(t, 30, usage.CacheReadInputTokens)
		require.Zero(t, usage.CacheCreationInputTokens)
	})

	t.Run("stream", func(t *testing.T) {
		p := NewStreamingProcessor("gemini-3.1-pro-preview")
		out := p.ProcessLine(`data: {"response":` + geminiBody + `}`)
		require.True(t, strings.Contains(string(out), `"message_start"`))
		require.NotContains(t, string(out), `"cache_creation_input_tokens"`, "message_start 的 usage 不应携带缓存写入分项")
		_, usage := p.Finish()
		require.NotNil(t, usage)
		require.Equal(t, 70, usage.InputTokens)
		require.Equal(t, 30, usage.CacheReadInputTokens)
		require.Zero(t, usage.CacheCreationInputTokens)
	})
}

// usageMetadata 缺 promptTokenCount、只有 cachedContentTokenCount 时，input_tokens 下限为 0，
// 缓存命中仍计入 cache_read_input_tokens。
func TestGeminiUsageMapping_MissingPromptTokenCountKeepsInputNonNegative(t *testing.T) {
	const geminiBody = `{"candidates":[{"content":{"parts":[{"text":"hi"}],"role":"model"},"finishReason":"STOP"}],` +
		`"usageMetadata":{"cachedContentTokenCount":30}}`

	t.Run("non-stream", func(t *testing.T) {
		_, usage, err := TransformGeminiToClaude([]byte(geminiBody), "gemini-3.1-pro-preview")
		require.NoError(t, err)
		require.NotNil(t, usage)
		require.Zero(t, usage.InputTokens)
		require.Equal(t, 30, usage.CacheReadInputTokens)
	})

	t.Run("stream", func(t *testing.T) {
		p := NewStreamingProcessor("gemini-3.1-pro-preview")
		out := p.ProcessLine(`data: {"response":` + geminiBody + `}`)
		require.True(t, strings.Contains(string(out), `"message_start"`))
		require.NotContains(t, string(out), `"input_tokens":-`, "message_start 的 input_tokens 不应为负")
		_, usage := p.Finish()
		require.NotNil(t, usage)
		require.Zero(t, usage.InputTokens)
		require.Equal(t, 30, usage.CacheReadInputTokens)
	})
}

// 上游采用非含缓存口径（0 < promptTokenCount < cachedContentTokenCount）时，
// promptTokenCount 即为未命中缓存输入，不应减成 0 导致缓存率虚高为 100%。
func TestGeminiUsageMapping_ExclusivePromptTokenCountPreservesUncachedInput(t *testing.T) {
	const geminiBody = `{"candidates":[{"content":{"parts":[{"text":"hi"}],"role":"model"},"finishReason":"STOP"}],` +
		`"usageMetadata":{"promptTokenCount":4683,"candidatesTokenCount":933,"cachedContentTokenCount":30184,"thoughtsTokenCount":338}}`

	t.Run("non-stream", func(t *testing.T) {
		_, usage, err := TransformGeminiToClaude([]byte(geminiBody), "gemini-4-neon-high")
		require.NoError(t, err)
		require.NotNil(t, usage)
		require.Equal(t, 4683, usage.InputTokens)
		require.Equal(t, 1271, usage.OutputTokens)
		require.Equal(t, 30184, usage.CacheReadInputTokens)
	})

	t.Run("stream", func(t *testing.T) {
		p := NewStreamingProcessor("gemini-4-neon-high")
		out := p.ProcessLine(`data: {"response":` + geminiBody + `}`)
		require.Contains(t, string(out), `"input_tokens":4683`)
		_, usage := p.Finish()
		require.NotNil(t, usage)
		require.Equal(t, 4683, usage.InputTokens)
		require.Equal(t, 1271, usage.OutputTokens)
		require.Equal(t, 30184, usage.CacheReadInputTokens)
	})
}
