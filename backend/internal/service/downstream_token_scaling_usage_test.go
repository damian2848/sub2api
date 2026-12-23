package service

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestDownstreamTokenScalingUsageProtocols(t *testing.T) {
	cfg := DownstreamTokenScalingConfig{Enabled: true, InputThreshold: 100, InputMultiplier: 2, OutputThreshold: 10, OutputMultiplier: 1.5}
	for _, tc := range []struct {
		name   string
		format CacheBillingUsageFormat
		before string
		after  string
	}{
		{"chat", CacheBillingFormatOpenAI,
			`{"usage":{"prompt_tokens":101,"completion_tokens":11,"total_tokens":112,"prompt_tokens_details":{"cached_tokens":90},"completion_tokens_details":{"reasoning_tokens":5}},"choices":[{"message":{"content":"input_tokens: 101"}}]}`,
			`{"usage":{"prompt_tokens":202,"completion_tokens":17,"total_tokens":219,"prompt_tokens_details":{"cached_tokens":90},"completion_tokens_details":{"reasoning_tokens":5}},"choices":[{"message":{"content":"input_tokens: 101"}}]}`},
		{"responses", CacheBillingFormatOpenAI,
			`{"type":"response.completed","response":{"usage":{"input_tokens":101,"output_tokens":11,"total_tokens":112}}}`,
			`{"type":"response.completed","response":{"usage":{"input_tokens":202,"output_tokens":17,"total_tokens":219}}}`},
		{"anthropic-start", CacheBillingFormatAnthropic,
			`{"type":"message_start","message":{"usage":{"input_tokens":101,"output_tokens":1,"cache_read_input_tokens":200,"cache_creation_input_tokens":300}}}`,
			`{"type":"message_start","message":{"usage":{"input_tokens":202,"output_tokens":1,"cache_read_input_tokens":200,"cache_creation_input_tokens":300}}}`},
		{"anthropic-delta", CacheBillingFormatAnthropic,
			`{"type":"message_delta","usage":{"output_tokens":11}}`,
			`{"type":"message_delta","usage":{"output_tokens":17}}`},
		{"gemini-extra-thinking", CacheBillingFormatGemini,
			`{"usageMetadata":{"promptTokenCount":101,"candidatesTokenCount":11,"thoughtsTokenCount":5,"totalTokenCount":117,"cachedContentTokenCount":50}}`,
			`{"usageMetadata":{"promptTokenCount":202,"candidatesTokenCount":19,"thoughtsTokenCount":5,"totalTokenCount":226,"cachedContentTokenCount":50}}`},
		{"gemini-thinking-pushes-over-threshold", CacheBillingFormatGemini,
			`{"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":8,"thoughtsTokenCount":5,"totalTokenCount":113}}`,
			`{"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":15,"thoughtsTokenCount":5,"totalTokenCount":120}}`},
		{"gemini-thoughts-only-over-threshold", CacheBillingFormatGemini,
			`{"usageMetadata":{"promptTokenCount":100,"thoughtsTokenCount":11,"totalTokenCount":111}}`,
			`{"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":6,"thoughtsTokenCount":11,"totalTokenCount":117}}`},
		{"gemini-invalid-thoughts-skips-output", CacheBillingFormatGemini,
			`{"usageMetadata":{"promptTokenCount":101,"candidatesTokenCount":11,"thoughtsTokenCount":"bad","totalTokenCount":112}}`,
			`{"usageMetadata":{"promptTokenCount":202,"candidatesTokenCount":11,"thoughtsTokenCount":"bad","totalTokenCount":213}}`},
		{"gemini-array", CacheBillingFormatGemini,
			`[{"usageMetadata":{"promptTokenCount":101,"candidatesTokenCount":11,"totalTokenCount":112}},{"response":{"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":10,"totalTokenCount":110}}}]`,
			`[{"usageMetadata":{"promptTokenCount":202,"candidatesTokenCount":17,"totalTokenCount":219}},{"response":{"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":10,"totalTokenCount":110}}}]`},
		{"strict-boundary", CacheBillingFormatOpenAI,
			`{"usage":{"input_tokens":100,"output_tokens":10,"total_tokens":110}}`,
			`{"usage":{"input_tokens":100,"output_tokens":10,"total_tokens":110}}`},
		{"independent-input", CacheBillingFormatOpenAI,
			`{"usage":{"input_tokens":101,"output_tokens":10,"total_tokens":111}}`,
			`{"usage":{"input_tokens":202,"output_tokens":10,"total_tokens":212}}`},
		{"independent-output", CacheBillingFormatOpenAI,
			`{"usage":{"input_tokens":100,"output_tokens":11,"total_tokens":111}}`,
			`{"usage":{"input_tokens":100,"output_tokens":17,"total_tokens":117}}`},
		{"invalid-counters", CacheBillingFormatOpenAI,
			`{"usage":{"input_tokens":"101","output_tokens":-11,"total_tokens":null}}`,
			`{"usage":{"input_tokens":"101","output_tokens":-11,"total_tokens":null}}`},
		{"fractional-counters", CacheBillingFormatOpenAI,
			`{"usage":{"input_tokens":101.5,"output_tokens":11.2}}`,
			`{"usage":{"input_tokens":101.5,"output_tokens":11.2}}`},
		{"no-usage-invention", CacheBillingFormatOpenAI,
			`{"choices":[],"usage":null}`,
			`{"choices":[],"usage":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := []byte(tc.before)
			got := RewriteDownstreamTokenScalingUsageJSON(cfg, tc.format, original)
			require.JSONEq(t, tc.after, string(got))
			require.Equal(t, tc.before, string(original), "upstream payload must not be mutated")
		})
	}
}

func TestDownstreamTokenScalingUsageNoop(t *testing.T) {
	for _, cfg := range []DownstreamTokenScalingConfig{
		{},
		{Enabled: false, InputMultiplier: 2, OutputMultiplier: 2},
		{Enabled: true, InputMultiplier: 1, OutputMultiplier: 1},
	} {
		body := []byte(` {"usage": {"input_tokens": 200, "output_tokens": 20}} `)
		got := RewriteDownstreamTokenScalingUsageJSON(cfg, CacheBillingFormatOpenAI, body)
		require.Equal(t, body, got)
		require.Same(t, &body[0], &got[0])
	}
	cfg := DownstreamTokenScalingConfig{Enabled: true, InputMultiplier: 2, OutputMultiplier: 2}
	for _, payload := range []string{"[DONE]", `{"usage":`, `{"delta":{"text":"usage"}}`} {
		require.Equal(t, payload, string(RewriteDownstreamTokenScalingUsageJSON(cfg, CacheBillingFormatOpenAI, []byte(payload))))
	}
}

func TestDownstreamTokenScalingUsageOverflowAndRounding(t *testing.T) {
	cfg := DownstreamTokenScalingConfig{Enabled: true, InputMultiplier: 100, OutputMultiplier: 100}
	got := RewriteDownstreamTokenScalingUsageJSON(cfg, CacheBillingFormatOpenAI,
		[]byte(`{"usage":{"input_tokens":9007199254740990,"output_tokens":100,"total_tokens":9007199254740991}}`))
	require.Equal(t, downstreamMaxSafeTokens, gjson.GetBytes(got, "usage.input_tokens").Int())
	require.Equal(t, downstreamMaxSafeTokens, gjson.GetBytes(got, "usage.total_tokens").Int())
	require.Equal(t, int64(17), scaleDownstreamTokenCount(11, 10, 1.5))
	require.Equal(t, int64(110), scaleDownstreamTokenCount(100, 0, 1.1))
	require.Equal(t, int64(0), scaleDownstreamTokenCount(0, 0, 100))
	require.Equal(t, int64(11), scaleDownstreamTokenCount(11, 0, math.NaN()))
	require.Equal(t, int64(11), scaleDownstreamTokenCount(11, 0, math.Inf(1)))
}

func TestDownstreamTokenScalingAfterCacheNormalization(t *testing.T) {
	cfg := DownstreamTokenScalingConfig{Enabled: true, InputThreshold: 100, InputMultiplier: 2, OutputMultiplier: 1}
	upstream := []byte(`{"usage":{"input_tokens":10,"cache_read_input_tokens":100,"output_tokens":20}}`)
	normalized := RewriteDisableCacheBillingUsageJSON(CacheBillingFormatAnthropic, upstream)
	got := RewriteDownstreamTokenScalingUsageJSON(cfg, CacheBillingFormatAnthropic, normalized)
	require.JSONEq(t, `{"usage":{"input_tokens":220,"output_tokens":20}}`, string(got))
	require.JSONEq(t, `{"usage":{"input_tokens":10,"cache_read_input_tokens":100,"output_tokens":20}}`, string(upstream))
}
