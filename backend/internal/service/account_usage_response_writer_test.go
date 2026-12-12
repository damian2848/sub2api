//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func downstreamScalingWriterTestAccount() *Account {
	return &Account{
		ID: 901,
		Extra: map[string]any{
			DownstreamTokenScalingExtraKey: map[string]any{
				"enabled": true, "input_threshold": 100, "input_multiplier": 2,
				"output_threshold": 50, "output_multiplier": 3,
			},
		},
	}
}

func TestWrapAccountUsageResponseWriter_JSONAndSSE(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name   string
		format CacheBillingUsageFormat
		body   string
		want   string
	}{
		{
			name: "anthropic", format: CacheBillingFormatAnthropic,
			body: `{"type":"message_start","message":{"usage":{"input_tokens":101,"output_tokens":51,"cache_read_input_tokens":80}}}`,
			want: `{"type":"message_start","message":{"usage":{"input_tokens":202,"output_tokens":153,"cache_read_input_tokens":80}}}`,
		},
		{
			name: "chat_completions", format: CacheBillingFormatOpenAI,
			body: `{"usage":{"prompt_tokens":101,"completion_tokens":51,"total_tokens":152,"prompt_tokens_details":{"cached_tokens":80}}}`,
			want: `{"usage":{"prompt_tokens":202,"completion_tokens":153,"total_tokens":355,"prompt_tokens_details":{"cached_tokens":80}}}`,
		},
		{
			name: "responses", format: CacheBillingFormatOpenAI,
			body: `{"type":"response.completed","response":{"usage":{"input_tokens":101,"output_tokens":51,"total_tokens":152,"output_tokens_details":{"reasoning_tokens":20}}}}`,
			want: `{"type":"response.completed","response":{"usage":{"input_tokens":202,"output_tokens":153,"total_tokens":355,"output_tokens_details":{"reasoning_tokens":20}}}}`,
		},
		{
			name: "gemini", format: CacheBillingFormatGemini,
			body: `{"usageMetadata":{"promptTokenCount":101,"candidatesTokenCount":51,"thoughtsTokenCount":10,"totalTokenCount":162,"cachedContentTokenCount":80}}`,
			want: `{"usageMetadata":{"promptTokenCount":202,"candidatesTokenCount":153,"thoughtsTokenCount":10,"totalTokenCount":365,"cachedContentTokenCount":80}}`,
		},
	}
	for _, tc := range cases {
		for _, stream := range []bool{false, true} {
			name := tc.name + "/json"
			if stream {
				name = tc.name + "/sse"
			}
			t.Run(name, func(t *testing.T) {
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				originalWriter := c.Writer
				finish := WrapAccountUsageResponseWriter(c, downstreamScalingWriterTestAccount(), false, tc.format)
				c.Header("Content-Length", "999")
				c.Header("Content-Type", "application/json")
				wire := tc.body
				if stream {
					c.Header("Content-Type", "text/event-stream; charset=utf-8")
					wire = ": keepalive\r\nevent: usage\r\ndata: " + wire + "\r\n\r\ndata: [DONE]"
				}
				c.Status(http.StatusOK)
				source := []byte(wire)
				for start := 0; start < len(source); start += 7 {
					end := min(start+7, len(source))
					n, err := c.Writer.Write(source[start:end])
					require.NoError(t, err)
					require.Equal(t, end-start, n)
					c.Writer.Flush()
				}
				require.True(t, c.Writer.Written())
				require.Positive(t, c.Writer.Size())
				require.Equal(t, wire, string(source), "the upstream response bytes must remain unchanged")
				finish()
				require.Same(t, originalWriter, c.Writer)
				got := rec.Body.String()
				finish()
				require.Equal(t, got, rec.Body.String(), "finish must not apply scaling twice")
				require.Empty(t, rec.Header().Get("Content-Length"))
				require.Equal(t, http.StatusOK, rec.Code)
				if stream {
					require.True(t, strings.HasPrefix(got, ": keepalive\r\nevent: usage\r\ndata: "))
					require.True(t, strings.HasSuffix(got, "\r\n\r\ndata: [DONE]"))
					got = strings.TrimSuffix(strings.TrimPrefix(got, ": keepalive\r\nevent: usage\r\ndata: "), "\r\n\r\ndata: [DONE]")
				}
				require.JSONEq(t, tc.want, got)
			})
		}
	}
}

func TestWrapAccountUsageResponseWriter_CacheNormalizationBeforeScaling(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, threshold := range []int{99, 100} {
		account := downstreamScalingWriterTestAccount()
		account.Extra[DownstreamTokenScalingExtraKey].(map[string]any)["input_threshold"] = threshold
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		finish := WrapAccountUsageResponseWriter(c, account, true, CacheBillingFormatAnthropic)
		body := []byte(`{"usage":{"input_tokens":20,"cache_read_input_tokens":80,"output_tokens":10}}`)
		original := string(body)
		c.Header("Content-Type", "application/json")
		_, err := c.Writer.Write(body)
		require.NoError(t, err)
		finish()
		wantInput := int64(100)
		if threshold == 99 {
			wantInput = 200
		}
		require.Equal(t, wantInput, gjson.GetBytes(rec.Body.Bytes(), "usage.input_tokens").Int())
		require.Equal(t, int64(10), gjson.GetBytes(rec.Body.Bytes(), "usage.output_tokens").Int())
		require.False(t, gjson.GetBytes(rec.Body.Bytes(), "usage.cache_read_input_tokens").Exists())
		require.Equal(t, original, string(body))
	}
}

func TestWrapAccountUsageResponseWriter_InactiveAndPassthrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	disabled := downstreamScalingWriterTestAccount()
	disabled.Extra[DownstreamTokenScalingExtraKey].(map[string]any)["enabled"] = false
	identity := downstreamScalingWriterTestAccount()
	identity.Extra[DownstreamTokenScalingExtraKey].(map[string]any)["input_multiplier"] = 1
	identity.Extra[DownstreamTokenScalingExtraKey].(map[string]any)["output_multiplier"] = 1
	for _, account := range []*Account{nil, {}, disabled, identity} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		original := c.Writer
		finish := WrapAccountUsageResponseWriter(c, account, false, CacheBillingFormatOpenAI)
		require.Same(t, original, c.Writer)
		finish()
	}
	for _, tc := range []struct {
		name     string
		status   int
		mime     string
		encoding string
	}{
		{name: "error", status: http.StatusBadRequest, mime: "application/json"},
		{name: "compressed", status: http.StatusOK, mime: "application/json", encoding: "gzip"},
		{name: "binary", status: http.StatusOK, mime: "application/octet-stream"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			finish := WrapAccountUsageResponseWriter(c, downstreamScalingWriterTestAccount(), false, CacheBillingFormatOpenAI)
			c.Header("Content-Type", tc.mime)
			c.Header("Content-Encoding", tc.encoding)
			c.Status(tc.status)
			body := `{"usage":{"input_tokens":101,"output_tokens":51}}`
			_, err := c.Writer.WriteString(body)
			require.NoError(t, err)
			finish()
			require.Equal(t, tc.status, rec.Code)
			require.Equal(t, body, rec.Body.String())
		})
	}
}

func TestWrapAccountUsageResponseWriter_FailoverUsesSelectedAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	original := c.Writer
	first := downstreamScalingWriterTestAccount()
	first.Extra[DownstreamTokenScalingExtraKey].(map[string]any)["input_multiplier"] = 9
	finishFirst := WrapAccountUsageResponseWriter(c, first, false, CacheBillingFormatOpenAI)
	finishFirst() // An upstream retry returned without committing a response.
	require.Same(t, original, c.Writer)
	require.False(t, c.Writer.Written())
	finishSecond := WrapAccountUsageResponseWriter(c, downstreamScalingWriterTestAccount(), false, CacheBillingFormatOpenAI)
	finishFirst() // A stale cleanup must not unwrap the replacement attempt.
	c.Header("Content-Type", "application/json")
	_, err := c.Writer.WriteString(`{"usage":{"input_tokens":101,"output_tokens":51}}`)
	require.NoError(t, err)
	finishSecond()
	require.Same(t, original, c.Writer)
	require.JSONEq(t, `{"usage":{"input_tokens":202,"output_tokens":153}}`, rec.Body.String())
}

func TestAccountDownstreamTokenScaling_SyncsUsageAndCustomerBillingButKeepsAccountCostRaw(t *testing.T) {
	groupID := int64(11)
	makeBilling := func(model string) *BillingService {
		return newTestBillingServiceWithPrices(map[string]*ModelPricing{
			model: {InputPricePerToken: 0.001, OutputPricePerToken: 0.004, CacheReadPricePerToken: 0.0001},
		})
	}
	makeQuotaAccount := func(platform string) *Account {
		account := downstreamScalingWriterTestAccount()
		account.Platform = platform
		account.Type = AccountTypeAPIKey
		account.Extra["quota_limit"] = 1000.0
		rate := 0.8
		account.RateMultiplier = &rate
		return account
	}

	t.Run("Anthropic /v1/messages scales uncached input and output, keeps account stats and quota raw", func(t *testing.T) {
		account := makeQuotaAccount(PlatformAnthropic)
		usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
		billingRepo := &openAIRecordUsageBillingRepoStub{}
		apiKey := &APIKey{ID: 502, GroupID: &groupID, Group: &Group{ID: groupID, Platform: PlatformAnthropic, RateMultiplier: 1.5}}
		user := &User{ID: 602}
		model := "claude-sonnet-4"
		svc := newGatewayRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
		svc.billingService = makeBilling(model)

		result := &ForwardResult{RequestID: "scaling-anthropic", Model: model, Usage: ClaudeUsage{InputTokens: 101, OutputTokens: 51, CacheReadInputTokens: 80}}
		before := result.Usage
		input := &RecordUsageInput{Result: result, APIKey: apiKey, User: user, Account: account, InboundEndpoint: "/v1/messages"}
		quoted := svc.QuoteUsageCost(context.Background(), input)
		require.NoError(t, svc.RecordUsage(context.Background(), input))
		require.Equal(t, before, result.Usage, "caller ForwardResult must not be mutated")
		require.NotNil(t, usageRepo.lastLog)
		require.Equal(t, 202, usageRepo.lastLog.InputTokens)
		require.Equal(t, 153, usageRepo.lastLog.OutputTokens)
		require.Equal(t, 80, usageRepo.lastLog.CacheReadTokens)

		wantScaledTotal := 202*0.001 + 153*0.004 + 80*0.0001
		wantScaledActual := wantScaledTotal * 1.5
		wantRawTotal := 101*0.001 + 51*0.004 + 80*0.0001
		require.InDelta(t, wantScaledTotal, usageRepo.lastLog.TotalCost, 1e-12)
		require.InDelta(t, wantScaledActual, usageRepo.lastLog.ActualCost, 1e-12)
		require.InDelta(t, wantScaledActual, quoted, 1e-12)
		require.NotNil(t, usageRepo.lastLog.AccountStatsCost)
		require.InDelta(t, wantRawTotal, *usageRepo.lastLog.AccountStatsCost, 1e-12)
		require.Equal(t, 1, billingRepo.calls)
		require.InDelta(t, wantScaledActual, billingRepo.lastCmd.BalanceCost, 1e-12)
		require.InDelta(t, wantRawTotal*0.8, billingRepo.lastCmd.AccountQuotaCost, 1e-12)
	})

	t.Run("Gemini /v1beta/models scales total prompt input like wire rewriter, keeps account stats raw", func(t *testing.T) {
		account := makeQuotaAccount(PlatformGemini)
		usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
		billingRepo := &openAIRecordUsageBillingRepoStub{}
		apiKey := &APIKey{ID: 503, GroupID: &groupID, Group: &Group{ID: groupID, Platform: PlatformGemini, RateMultiplier: 1}}
		user := &User{ID: 603}
		model := "claude-sonnet-4"
		svc := newGatewayRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
		svc.billingService = makeBilling(model)

		// promptTokenCount = 101 (21 uncached + 80 cached) -> wire scales promptTokenCount to 202 (+101)
		result := &ForwardResult{RequestID: "scaling-gemini", Model: model, Usage: ClaudeUsage{InputTokens: 21, OutputTokens: 51, CacheReadInputTokens: 80}}
		require.NoError(t, svc.RecordUsage(context.Background(), &RecordUsageInput{
			Result: result, APIKey: apiKey, User: user, Account: account, InboundEndpoint: "/v1beta/models",
		}))
		require.NotNil(t, usageRepo.lastLog)
		require.Equal(t, 122, usageRepo.lastLog.InputTokens)
		require.Equal(t, 80, usageRepo.lastLog.CacheReadTokens)
		require.Equal(t, 153, usageRepo.lastLog.OutputTokens)

		wantScaled := 122*0.001 + 153*0.004 + 80*0.0001
		wantRaw := 21*0.001 + 51*0.004 + 80*0.0001
		require.InDelta(t, wantScaled, usageRepo.lastLog.TotalCost, 1e-12)
		require.InDelta(t, wantScaled, billingRepo.lastCmd.BalanceCost, 1e-12)
		require.NotNil(t, usageRepo.lastLog.AccountStatsCost)
		require.InDelta(t, wantRaw, *usageRepo.lastLog.AccountStatsCost, 1e-12)
		require.InDelta(t, wantRaw*0.8, billingRepo.lastCmd.AccountQuotaCost, 1e-12)
	})

	t.Run("OpenAI /v1/responses scales total input and output, keeps account stats and quota raw", func(t *testing.T) {
		account := makeQuotaAccount(PlatformOpenAI)
		usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
		billingRepo := &openAIRecordUsageBillingRepoStub{}
		apiKey := &APIKey{ID: 504, GroupID: &groupID, Group: &Group{ID: groupID, Platform: PlatformOpenAI, RateMultiplier: 1.2}}
		user := &User{ID: 604}
		model := "gpt-5.4"
		svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
		svc.billingService = makeBilling(model)

		// input_tokens=181 (101 uncached + 80 cached) -> wire scales input_tokens to 362 (+181), cached stays 80 => uncached 282
		result := &OpenAIForwardResult{RequestID: "scaling-openai", Model: model, Usage: OpenAIUsage{InputTokens: 181, OutputTokens: 51, CacheReadInputTokens: 80}}
		before := result.Usage
		require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
			Result: result, APIKey: apiKey, User: user, Account: account, InboundEndpoint: "/v1/responses",
		}))
		require.Equal(t, before, result.Usage, "caller OpenAIForwardResult must not be mutated")
		require.NotNil(t, usageRepo.lastLog)
		require.Equal(t, 282, usageRepo.lastLog.InputTokens)
		require.Equal(t, 80, usageRepo.lastLog.CacheReadTokens)
		require.Equal(t, 153, usageRepo.lastLog.OutputTokens)

		wantScaledTotal := 282*0.001 + 153*0.004 + 80*0.0001
		wantScaledActual := wantScaledTotal * 1.2
		wantRawTotal := 101*0.001 + 51*0.004 + 80*0.0001
		require.InDelta(t, wantScaledTotal, usageRepo.lastLog.TotalCost, 1e-12)
		require.InDelta(t, wantScaledActual, usageRepo.lastLog.ActualCost, 1e-12)
		require.NotNil(t, usageRepo.lastLog.AccountStatsCost)
		require.InDelta(t, wantRawTotal, *usageRepo.lastLog.AccountStatsCost, 1e-12)
		require.Equal(t, 1, billingRepo.calls)
		require.InDelta(t, wantScaledActual, billingRepo.lastCmd.BalanceCost, 1e-12)
		require.InDelta(t, wantRawTotal*0.8, billingRepo.lastCmd.AccountQuotaCost, 1e-12)
	})

	t.Run("OpenAI account serving Anthropic /v1/messages scales uncached input like Anthropic wire", func(t *testing.T) {
		account := makeQuotaAccount(PlatformOpenAI)
		usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
		billingRepo := &openAIRecordUsageBillingRepoStub{}
		apiKey := &APIKey{ID: 505, GroupID: &groupID, Group: &Group{ID: groupID, Platform: PlatformOpenAI, RateMultiplier: 1}}
		user := &User{ID: 605}
		model := "gpt-5.4"
		svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
		svc.billingService = makeBilling(model)

		// uncached = 181 - 80 = 101 > 100 -> scaled uncached = 202, cached stays 80
		result := &OpenAIForwardResult{RequestID: "scaling-openai-messages", Model: model, Usage: OpenAIUsage{InputTokens: 181, OutputTokens: 51, CacheReadInputTokens: 80}}
		require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
			Result: result, APIKey: apiKey, User: user, Account: account, InboundEndpoint: "/v1/messages",
		}))
		require.NotNil(t, usageRepo.lastLog)
		require.Equal(t, 202, usageRepo.lastLog.InputTokens)
		require.Equal(t, 80, usageRepo.lastLog.CacheReadTokens)
		require.Equal(t, 153, usageRepo.lastLog.OutputTokens)
		wantRaw := 101*0.001 + 51*0.004 + 80*0.0001
		require.NotNil(t, usageRepo.lastLog.AccountStatsCost)
		require.InDelta(t, wantRaw, *usageRepo.lastLog.AccountStatsCost, 1e-12)
	})

	t.Run("Below threshold or non-scaled endpoint keeps raw usage and nil AccountStatsCost", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			endpoint string
			usage    ClaudeUsage
		}{
			{name: "at_threshold", endpoint: "/v1/messages", usage: ClaudeUsage{InputTokens: 100, OutputTokens: 50, CacheReadInputTokens: 80}},
			{name: "cached_contents", endpoint: "/v1beta/cachedContents", usage: ClaudeUsage{InputTokens: 500, OutputTokens: 0}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				account := makeQuotaAccount(PlatformAnthropic)
				usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
				billingRepo := &openAIRecordUsageBillingRepoStub{}
				apiKey := &APIKey{ID: 506, GroupID: &groupID, Group: &Group{ID: groupID, Platform: PlatformAnthropic, RateMultiplier: 1}}
				user := &User{ID: 606}
				model := "claude-sonnet-4"
				svc := newGatewayRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
				svc.billingService = makeBilling(model)

				result := &ForwardResult{RequestID: "scaling-noop-" + tc.name, Model: model, Usage: tc.usage}
				require.NoError(t, svc.RecordUsage(context.Background(), &RecordUsageInput{
					Result: result, APIKey: apiKey, User: user, Account: account, InboundEndpoint: tc.endpoint,
				}))
				require.Equal(t, tc.usage.InputTokens, usageRepo.lastLog.InputTokens)
				require.Equal(t, tc.usage.OutputTokens, usageRepo.lastLog.OutputTokens)
				require.Nil(t, usageRepo.lastLog.AccountStatsCost)
			})
		}
	})
}
