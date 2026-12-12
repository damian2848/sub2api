//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAccount_IsCacheBillingDisabledInGroup(t *testing.T) {
	g1 := int64(1)
	g2 := int64(2)
	g3 := int64(3)
	zero := int64(0)

	var nilAccount *Account
	require.False(t, nilAccount.IsCacheBillingDisabledInGroup(&g1))

	account := &Account{
		ID: 42,
		AccountGroups: []AccountGroup{
			{AccountID: 42, GroupID: 1, DisableCacheBilling: true},
			{AccountID: 42, GroupID: 2, DisableCacheBilling: false},
		},
	}

	require.True(t, account.IsCacheBillingDisabledInGroup(&g1))
	require.False(t, account.IsCacheBillingDisabledInGroup(&g2))
	require.False(t, account.IsCacheBillingDisabledInGroup(&g3))
	require.False(t, account.IsCacheBillingDisabledInGroup(nil))
	require.False(t, account.IsCacheBillingDisabledInGroup(&zero))
}

func TestValidateGroupDisableCacheBilling(t *testing.T) {
	require.NoError(t, ValidateGroupDisableCacheBilling(nil))
	require.NoError(t, ValidateGroupDisableCacheBilling(map[int64]bool{1: true, 2: false}))
	require.Error(t, ValidateGroupDisableCacheBilling(map[int64]bool{0: true}))
	require.Error(t, ValidateGroupDisableCacheBilling(map[int64]bool{-5: false}))
}

func TestRewriteDisableCacheBillingUsageJSON(t *testing.T) {
	t.Run("Anthropic merges cache_read and cache_creation into input_tokens", func(t *testing.T) {
		raw := `{
			"id":"msg_1",
			"type":"message",
			"usage":{
				"input_tokens":100,
				"cache_creation_input_tokens":300,
				"cache_read_input_tokens":600,
				"cache_creation":{"ephemeral_5m_input_tokens":200,"ephemeral_1h_input_tokens":100},
				"output_tokens":50
			}
		}`
		rewritten := RewriteDisableCacheBillingUsageJSON(CacheBillingFormatAnthropic, []byte(raw))
		var parsed map[string]any
		require.NoError(t, json.Unmarshal(rewritten, &parsed))
		usage := parsed["usage"].(map[string]any)
		require.Equal(t, float64(1000), usage["input_tokens"])
		require.Equal(t, float64(50), usage["output_tokens"])
		require.NotContains(t, usage, "cache_creation_input_tokens")
		require.NotContains(t, usage, "cache_read_input_tokens")
		require.NotContains(t, usage, "cache_creation")
	})

	t.Run("Anthropic SSE message_start merges nested message.usage", func(t *testing.T) {
		raw := `{"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":10,"cache_read_input_tokens":90,"cache_creation":{"ephemeral_5m_input_tokens":50},"output_tokens":1}}}`
		rewritten := RewriteDisableCacheBillingUsageJSON(CacheBillingFormatAnthropic, []byte(raw))
		var parsed struct {
			Message struct {
				Usage map[string]any `json:"usage"`
			} `json:"message"`
		}
		require.NoError(t, json.Unmarshal(rewritten, &parsed))
		require.Equal(t, float64(150), parsed.Message.Usage["input_tokens"])
		require.Equal(t, float64(1), parsed.Message.Usage["output_tokens"])
		require.NotContains(t, parsed.Message.Usage, "cache_read_input_tokens")
		require.NotContains(t, parsed.Message.Usage, "cache_creation")
	})

	t.Run("OpenAI Chat Completions removes prompt_tokens_details.cached_tokens and keeps prompt_tokens", func(t *testing.T) {
		raw := `{"id":"chatcmpl-1","usage":{"prompt_tokens":1200,"completion_tokens":80,"total_tokens":1280,"prompt_tokens_details":{"cached_tokens":900,"audio_tokens":10}}}`
		rewritten := RewriteDisableCacheBillingUsageJSON(CacheBillingFormatOpenAI, []byte(raw))
		var parsed struct {
			Usage map[string]any `json:"usage"`
		}
		require.NoError(t, json.Unmarshal(rewritten, &parsed))
		require.Equal(t, float64(1200), parsed.Usage["prompt_tokens"])
		require.Equal(t, float64(80), parsed.Usage["completion_tokens"])
		details := parsed.Usage["prompt_tokens_details"].(map[string]any)
		require.NotContains(t, details, "cached_tokens")
		require.Equal(t, float64(10), details["audio_tokens"])
	})

	t.Run("OpenAI Chat Completions removes empty prompt_tokens_details object", func(t *testing.T) {
		raw := `{"id":"chatcmpl-2","usage":{"prompt_tokens":1200,"completion_tokens":80,"total_tokens":1280,"prompt_tokens_details":{"cached_tokens":900}}}`
		rewritten := RewriteDisableCacheBillingUsageJSON(CacheBillingFormatOpenAI, []byte(raw))
		var parsed struct {
			Usage map[string]any `json:"usage"`
		}
		require.NoError(t, json.Unmarshal(rewritten, &parsed))
		require.Equal(t, float64(1200), parsed.Usage["prompt_tokens"])
		require.NotContains(t, parsed.Usage, "prompt_tokens_details")
	})

	t.Run("OpenAI Responses removes input_tokens_details.cached_tokens in response.completed", func(t *testing.T) {
		raw := `{"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":500,"input_tokens_details":{"cached_tokens":400},"output_tokens":60,"total_tokens":560}}}`
		rewritten := RewriteDisableCacheBillingUsageJSON(CacheBillingFormatOpenAI, []byte(raw))
		var parsed struct {
			Response struct {
				Usage map[string]any `json:"usage"`
			} `json:"response"`
		}
		require.NoError(t, json.Unmarshal(rewritten, &parsed))
		require.Equal(t, float64(500), parsed.Response.Usage["input_tokens"])
		require.Equal(t, float64(60), parsed.Response.Usage["output_tokens"])
		require.NotContains(t, parsed.Response.Usage, "input_tokens_details")
	})

	t.Run("OpenAI DeepSeek prompt_cache_hit_tokens stripped", func(t *testing.T) {
		raw := `{"usage":{"prompt_tokens":1000,"completion_tokens":20,"prompt_cache_hit_tokens":700,"prompt_cache_miss_tokens":300}}`
		rewritten := RewriteDisableCacheBillingUsageJSON(CacheBillingFormatOpenAI, []byte(raw))
		var parsed struct {
			Usage map[string]any `json:"usage"`
		}
		require.NoError(t, json.Unmarshal(rewritten, &parsed))
		require.Equal(t, float64(1000), parsed.Usage["prompt_tokens"])
		require.NotContains(t, parsed.Usage, "prompt_cache_hit_tokens")
		require.NotContains(t, parsed.Usage, "prompt_cache_miss_tokens")
	})

	t.Run("Gemini removes cachedContentTokenCount and cacheTokensDetails while keeping promptTokenCount", func(t *testing.T) {
		raw := `{"candidates":[],"usageMetadata":{"promptTokenCount":1400,"candidatesTokenCount":120,"totalTokenCount":1520,"cachedContentTokenCount":1000,"cacheTokensDetails":[{"modality":"TEXT","tokenCount":1000}]}}`
		rewritten := RewriteDisableCacheBillingUsageJSON(CacheBillingFormatGemini, []byte(raw))
		var parsed struct {
			UsageMetadata map[string]any `json:"usageMetadata"`
		}
		require.NoError(t, json.Unmarshal(rewritten, &parsed))
		require.Equal(t, float64(1400), parsed.UsageMetadata["promptTokenCount"])
		require.Equal(t, float64(120), parsed.UsageMetadata["candidatesTokenCount"])
		require.NotContains(t, parsed.UsageMetadata, "cachedContentTokenCount")
		require.NotContains(t, parsed.UsageMetadata, "cacheTokensDetails")
	})

	t.Run("Gemini wrapped response.usageMetadata stripped", func(t *testing.T) {
		raw := `{"response":{"candidates":[],"usageMetadata":{"promptTokenCount":500,"candidatesTokenCount":50,"cachedContentTokenCount":300}}}`
		rewritten := RewriteDisableCacheBillingUsageJSON(CacheBillingFormatGemini, []byte(raw))
		var parsed struct {
			Response struct {
				UsageMetadata map[string]any `json:"usageMetadata"`
			} `json:"response"`
		}
		require.NoError(t, json.Unmarshal(rewritten, &parsed))
		require.Equal(t, float64(500), parsed.Response.UsageMetadata["promptTokenCount"])
		require.NotContains(t, parsed.Response.UsageMetadata, "cachedContentTokenCount")
	})
}

func TestWrapDisableCacheBillingResponseWriter_JSONAndSSE(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("JSON response rewritten and Content-Length cleared", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		finish := WrapDisableCacheBillingResponseWriter(c, true, CacheBillingFormatGemini)

		body := `{"candidates":[],"usageMetadata":{"promptTokenCount":800,"candidatesTokenCount":50,"cachedContentTokenCount":600}}`
		c.Header("Content-Type", "application/json")
		c.Header("Content-Length", "999")
		c.Status(http.StatusOK)
		_, err := c.Writer.Write([]byte(body))
		require.NoError(t, err)
		require.True(t, c.Writer.Written())
		require.Greater(t, c.Writer.Size(), 0)
		finish()

		require.Equal(t, http.StatusOK, rec.Code)
		require.Empty(t, rec.Header().Get("Content-Length"))
		var parsed struct {
			UsageMetadata map[string]any `json:"usageMetadata"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &parsed))
		require.Equal(t, float64(800), parsed.UsageMetadata["promptTokenCount"])
		require.Equal(t, float64(50), parsed.UsageMetadata["candidatesTokenCount"])
		require.NotContains(t, parsed.UsageMetadata, "cachedContentTokenCount")
	})

	t.Run("SSE response rewritten across fragmented chunks", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		finish := WrapDisableCacheBillingResponseWriter(c, true, CacheBillingFormatAnthropic)

		c.Header("Content-Type", "text/event-stream; charset=utf-8")
		c.Status(http.StatusOK)
		sse := "event: message_start\n" +
			"data: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\",\"usage\":{\"input_tokens\":20,\"cache_read_input_tokens\":80,\"cache_creation_input_tokens\":100,\"output_tokens\":0}}}\n\n" +
			"event: message_delta\n" +
			"data: {\"type\":\"message_delta\",\"usage\":{\"input_tokens\":20,\"cache_read_input_tokens\":80,\"output_tokens\":30}}\n\n"

		// 按小块写入以验证跨分片缓冲行组装
		for i := 0; i < len(sse); i += 17 {
			end := i + 17
			if end > len(sse) {
				end = len(sse)
			}
			_, err := c.Writer.Write([]byte(sse[i:end]))
			require.NoError(t, err)
		}
		finish()

		out := rec.Body.String()
		require.NotContains(t, out, "cache_read_input_tokens")
		require.NotContains(t, out, "cache_creation_input_tokens")
		require.Contains(t, out, `"input_tokens":200`)
		require.Contains(t, out, `"input_tokens":100`)
		require.Contains(t, out, `"output_tokens":30`)
	})

	t.Run("Non-2xx error response passed through untouched", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		finish := WrapDisableCacheBillingResponseWriter(c, true, CacheBillingFormatOpenAI)

		errBody := `{"error":{"message":"cached_tokens invalid"}}`
		c.Header("Content-Type", "application/json")
		c.Status(http.StatusBadRequest)
		_, err := c.Writer.Write([]byte(errBody))
		require.NoError(t, err)
		finish()

		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Equal(t, errBody, rec.Body.String())
	})

	t.Run("Disabled flag leaves writer untouched", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		orig := c.Writer
		finish := WrapDisableCacheBillingResponseWriter(c, false, CacheBillingFormatGemini)
		require.Equal(t, orig, c.Writer)
		finish()
	})
}

func TestGatewayService_RecordUsage_DisableCacheBilling(t *testing.T) {
	groupDisabledID := int64(10)
	groupNormalID := int64(20)

	makeAccount := func() *Account {
		return &Account{
			ID:       701,
			Platform: PlatformGemini,
			AccountGroups: []AccountGroup{
				{AccountID: 701, GroupID: groupDisabledID, DisableCacheBilling: true},
				{AccountID: 701, GroupID: groupNormalID, DisableCacheBilling: false},
			},
		}
	}

	makeService := func() (*GatewayService, *openAIRecordUsageLogRepoStub, *openAIRecordUsageBillingRepoStub) {
		usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
		billingRepo := &openAIRecordUsageBillingRepoStub{}
		svc := newGatewayRecordUsageServiceWithBillingRepoForTest(
			usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{},
		)
		svc.billingService = newTestBillingServiceWithPrices(map[string]*ModelPricing{
			"claude-sonnet-4": {
				InputPricePerToken:         0.001,
				OutputPricePerToken:        0.004,
				CacheReadPricePerToken:     0.0001,
				CacheCreationPricePerToken: 0.002,
			},
		})
		return svc, usageRepo, billingRepo
	}

	t.Run("Group with disable_cache_billing bills all input tokens at input rate and zeros cache logs", func(t *testing.T) {
		svc, usageRepo, billingRepo := makeService()
		result := &ForwardResult{
			RequestID: "req-disable-cache",
			Model:     "claude-sonnet-4",
			Usage: ClaudeUsage{
				InputTokens:              200,
				OutputTokens:             100,
				CacheReadInputTokens:     500,
				CacheCreationInputTokens: 300,
				CacheCreation5mTokens:    200,
				CacheCreation1hTokens:    100,
			},
			CacheStorageTokenHours: 10,
		}

		err := svc.RecordUsage(context.Background(), &RecordUsageInput{
			Result:            result,
			APIKey:            &APIKey{ID: 501, GroupID: &groupDisabledID, Group: &Group{ID: groupDisabledID, Platform: PlatformGemini, RateMultiplier: 1.0}},
			User:              &User{ID: 601},
			Account:           makeAccount(),
			ForceCacheBilling: true, // 开启禁用缓存计费时应忽略强制缓存计费
		})
		require.NoError(t, err)
		require.NotNil(t, usageRepo.lastLog)

		// 所有输入 200 + 500 + 300 = 1000 按普通 input 计费，缓存读写归零
		require.Equal(t, 1000, usageRepo.lastLog.InputTokens)
		require.Equal(t, 100, usageRepo.lastLog.OutputTokens)
		require.Equal(t, 0, usageRepo.lastLog.CacheReadTokens)
		require.Equal(t, 0, usageRepo.lastLog.CacheCreationTokens)
		require.Equal(t, 0, usageRepo.lastLog.CacheCreation5mTokens)
		require.Equal(t, 0, usageRepo.lastLog.CacheCreation1hTokens)
		require.InDelta(t, 0.0, usageRepo.lastLog.CacheReadCost, 1e-12)
		require.InDelta(t, 0.0, usageRepo.lastLog.CacheCreationCost, 1e-12)

		wantInputCost := 1000 * 0.001
		wantOutputCost := 100 * 0.004
		wantTotalCost := wantInputCost + wantOutputCost
		require.InDelta(t, wantInputCost, usageRepo.lastLog.InputCost, 1e-12)
		require.InDelta(t, wantOutputCost, usageRepo.lastLog.OutputCost, 1e-12)
		require.InDelta(t, wantTotalCost, usageRepo.lastLog.TotalCost, 1e-12)
		require.InDelta(t, wantTotalCost, usageRepo.lastLog.ActualCost, 1e-12)
		require.Equal(t, 1, billingRepo.calls)
		require.InDelta(t, wantTotalCost, billingRepo.lastCmd.BalanceCost, 1e-12)
	})

	t.Run("Group without disable_cache_billing keeps normal cache pricing", func(t *testing.T) {
		svc, usageRepo, _ := makeService()
		result := &ForwardResult{
			RequestID: "req-normal-cache",
			Model:     "claude-sonnet-4",
			Usage: ClaudeUsage{
				InputTokens:              200,
				OutputTokens:             100,
				CacheReadInputTokens:     500,
				CacheCreationInputTokens: 300,
			},
		}

		err := svc.RecordUsage(context.Background(), &RecordUsageInput{
			Result:  result,
			APIKey:  &APIKey{ID: 501, GroupID: &groupNormalID, Group: &Group{ID: groupNormalID, Platform: PlatformGemini, RateMultiplier: 1.0}},
			User:    &User{ID: 601},
			Account: makeAccount(),
		})
		require.NoError(t, err)
		require.NotNil(t, usageRepo.lastLog)

		require.Equal(t, 200, usageRepo.lastLog.InputTokens)
		require.Equal(t, 500, usageRepo.lastLog.CacheReadTokens)
		require.Equal(t, 300, usageRepo.lastLog.CacheCreationTokens)
		require.InDelta(t, 200*0.001, usageRepo.lastLog.InputCost, 1e-12)
		require.InDelta(t, 500*0.0001, usageRepo.lastLog.CacheReadCost, 1e-12)
		require.InDelta(t, 300*0.002, usageRepo.lastLog.CacheCreationCost, 1e-12)
	})
}

func TestOpenAIGatewayService_RecordUsage_DisableCacheBilling(t *testing.T) {
	groupDisabledID := int64(11)
	groupNormalID := int64(22)

	makeAccount := func() *Account {
		return &Account{
			ID:       801,
			Platform: PlatformOpenAI,
			AccountGroups: []AccountGroup{
				{AccountID: 801, GroupID: groupDisabledID, DisableCacheBilling: true},
				{AccountID: 801, GroupID: groupNormalID, DisableCacheBilling: false},
			},
		}
	}

	makeService := func() (*OpenAIGatewayService, *openAIRecordUsageLogRepoStub) {
		usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
		userRepo := &openAIRecordUsageUserRepoStub{}
		subRepo := &openAIRecordUsageSubRepoStub{}
		svc := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, subRepo, nil)
		svc.billingService = newTestBillingServiceWithPrices(map[string]*ModelPricing{
			"gpt-5.4": {
				InputPricePerToken:          0.002,
				OutputPricePerToken:         0.008,
				CacheReadPricePerToken:      0.0002,
				CacheCreationPricePerToken:  0.003,
				ImageInputPricePerToken:     0.005,
				ImageCacheReadPricePerToken: 0.0005,
			},
		})
		return svc, usageRepo
	}

	t.Run("Group with disable_cache_billing bills full OpenAI input_tokens as normal input", func(t *testing.T) {
		svc, usageRepo := makeService()
		result := &OpenAIForwardResult{
			RequestID: "openai-disable-cache",
			Model:     "gpt-5.4",
			Usage: OpenAIUsage{
				InputTokens:              1000, // OpenAI 口径：总输入已含缓存与图片输入
				OutputTokens:             100,
				CacheReadInputTokens:     700,
				CacheCreationInputTokens: 200,
				ImageInputTokens:         50,
				ImageCacheReadTokens:     30,
			},
		}

		err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
			Result:  result,
			APIKey:  &APIKey{ID: 502, GroupID: &groupDisabledID, Group: &Group{ID: groupDisabledID, Platform: PlatformOpenAI, RateMultiplier: 1.0}},
			User:    &User{ID: 602},
			Account: makeAccount(),
		})
		require.NoError(t, err)
		require.NotNil(t, usageRepo.lastLog)

		// 总输入 1000 中含 50 image input 与 950 text input；缓存读写归零，全部按普通单价计费
		require.Equal(t, 1000, usageRepo.lastLog.InputTokens)
		require.Equal(t, 50, usageRepo.lastLog.ImageInputTokens)
		require.Equal(t, 100, usageRepo.lastLog.OutputTokens)
		require.Equal(t, 0, usageRepo.lastLog.CacheReadTokens)
		require.Equal(t, 0, usageRepo.lastLog.CacheCreationTokens)
		require.NotContains(t, usageRepo.lastLog.ImageSizeBreakdown, "image_cache_read_tokens")
		require.InDelta(t, 0.0, usageRepo.lastLog.CacheReadCost, 1e-12)
		require.InDelta(t, 0.0, usageRepo.lastLog.CacheCreationCost, 1e-12)
		wantTextInputCost := 950 * 0.002
		wantImageInputCost := 50 * 0.005
		wantOutputCost := 100 * 0.008
		require.InDelta(t, wantTextInputCost, usageRepo.lastLog.InputCost, 1e-12)
		require.InDelta(t, wantOutputCost, usageRepo.lastLog.OutputCost, 1e-12)
		require.InDelta(t, wantTextInputCost+wantImageInputCost+wantOutputCost, usageRepo.lastLog.TotalCost, 1e-12)
	})

	t.Run("Group without disable_cache_billing keeps normal OpenAI cache pricing", func(t *testing.T) {
		svc, usageRepo := makeService()
		result := &OpenAIForwardResult{
			RequestID: "openai-normal-cache",
			Model:     "gpt-5.4",
			Usage: OpenAIUsage{
				InputTokens:              1000,
				OutputTokens:             100,
				CacheReadInputTokens:     700,
				CacheCreationInputTokens: 200,
			},
		}

		err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
			Result:  result,
			APIKey:  &APIKey{ID: 502, GroupID: &groupNormalID, Group: &Group{ID: groupNormalID, Platform: PlatformOpenAI, RateMultiplier: 1.0}},
			User:    &User{ID: 602},
			Account: makeAccount(),
		})
		require.NoError(t, err)
		require.NotNil(t, usageRepo.lastLog)

		require.Equal(t, 100, usageRepo.lastLog.InputTokens)
		require.Equal(t, 700, usageRepo.lastLog.CacheReadTokens)
		require.Equal(t, 200, usageRepo.lastLog.CacheCreationTokens)
		require.InDelta(t, 100*0.002, usageRepo.lastLog.InputCost, 1e-12)
		require.InDelta(t, 700*0.0002, usageRepo.lastLog.CacheReadCost, 1e-12)
		require.InDelta(t, 200*0.003, usageRepo.lastLog.CacheCreationCost, 1e-12)
	})
}

func TestRewriteDisableCacheBillingSSELine_CRLFAndComment(t *testing.T) {
	rewrite := func(payload []byte) []byte {
		return RewriteDisableCacheBillingUsageJSON(CacheBillingFormatOpenAI, payload)
	}
	line := "data: {\"usage\":{\"prompt_tokens\":100,\"prompt_tokens_details\":{\"cached_tokens\":60}}}\r\n"
	rewritten := string(rewriteUsageSSELine(rewrite, []byte(line)))
	require.True(t, strings.HasSuffix(rewritten, "\r\n"))
	require.NotContains(t, rewritten, "cached_tokens")
	require.Contains(t, rewritten, `"prompt_tokens":100`)

	done := "data: [DONE]\n"
	require.Equal(t, done, string(rewriteUsageSSELine(rewrite, []byte(done))))
}
