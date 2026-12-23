//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPerRequestBilling_ZeroTokenTextRequestIsNotCharged(t *testing.T) {
	cfg := &config.Config{RunMode: config.RunModeStandard}
	cfg.Default.RateMultiplier = 1
	bs := NewBillingService(cfg, nil)
	groupID := int64(64)
	perReq := 0.04
	group := &Group{
		ID:             groupID,
		Platform:       PlatformGemini,
		Status:         StatusActive,
		Hydrated:       true,
		RateMultiplier: 1,
		ModelPricing: []ChannelModelPricing{{
			Models:          []string{"gemini-4-carbon"},
			BillingMode:     BillingModePerRequest,
			PerRequestPrice: &perReq,
		}},
	}
	resolver := NewModelPricingResolver(nil, bs)

	t.Run("gateway_record_usage_zero_tokens_free", func(t *testing.T) {
		usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
		userRepo := &openAIRecordUsageUserRepoStub{}
		svc := newGatewayRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{})
		svc.billingService = bs
		svc.resolver = resolver

		apiKey := &APIKey{ID: 215, GroupID: &groupID, Group: group, User: &User{ID: 254}}
		err := svc.RecordUsage(context.Background(), &RecordUsageInput{
			Result: &ForwardResult{
				RequestID: "req_zero_per_req",
				Model:     "gemini-4-carbon",
				Stream:    true,
				Usage:     ClaudeUsage{},
			},
			APIKey:        apiKey,
			User:          apiKey.User,
			Account:       &Account{ID: 326, Platform: PlatformGemini, Type: AccountTypeAPIKey},
			QuotaPlatform: PlatformGemini,
		})
		require.NoError(t, err)
		require.NotNil(t, usageRepo.lastLog)
		require.Equal(t, 0.0, usageRepo.lastLog.TotalCost)
		require.Equal(t, 0.0, usageRepo.lastLog.ActualCost)
		require.NotNil(t, usageRepo.lastLog.BillingMode)
		require.Equal(t, string(BillingModePerRequest), *usageRepo.lastLog.BillingMode)
		require.Equal(t, 0, userRepo.deductCalls)
	})

	t.Run("gateway_record_usage_nonzero_tokens_bills_per_request", func(t *testing.T) {
		usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
		userRepo := &openAIRecordUsageUserRepoStub{}
		svc := newGatewayRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{})
		svc.billingService = bs
		svc.resolver = resolver

		apiKey := &APIKey{ID: 215, GroupID: &groupID, Group: group, User: &User{ID: 254}}
		err := svc.RecordUsage(context.Background(), &RecordUsageInput{
			Result: &ForwardResult{
				RequestID: "req_nonzero_per_req",
				Model:     "gemini-4-carbon",
				Stream:    true,
				Usage:     ClaudeUsage{InputTokens: 120, OutputTokens: 35},
			},
			APIKey:        apiKey,
			User:          apiKey.User,
			Account:       &Account{ID: 326, Platform: PlatformGemini, Type: AccountTypeAPIKey},
			QuotaPlatform: PlatformGemini,
		})
		require.NoError(t, err)
		require.NotNil(t, usageRepo.lastLog)
		require.InDelta(t, 0.04, usageRepo.lastLog.TotalCost, 1e-12)
		require.InDelta(t, 0.04, usageRepo.lastLog.ActualCost, 1e-12)
		require.Equal(t, 1, userRepo.deductCalls)
	})

	t.Run("openai_gateway_record_usage_zero_tokens_free", func(t *testing.T) {
		usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
		userRepo := &openAIRecordUsageUserRepoStub{}
		oaSvc := &OpenAIGatewayService{
			cfg:            cfg,
			usageLogRepo:   usageRepo,
			userRepo:       userRepo,
			billingService: bs,
			resolver:       resolver,
		}
		apiKey := &APIKey{ID: 213, GroupID: &groupID, Group: group, User: &User{ID: 272}}
		err := oaSvc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
			Result: &OpenAIForwardResult{
				RequestID:     "oa_zero_per_req",
				Model:         "gemini-4-carbon",
				BillingModel:  "gemini-4-carbon",
				UpstreamModel: "gemini-4-carbon",
				Usage:         OpenAIUsage{},
			},
			APIKey:        apiKey,
			User:          apiKey.User,
			Account:       &Account{ID: 408, Platform: PlatformGemini, Type: AccountTypeAPIKey},
			QuotaPlatform: PlatformGemini,
		})
		require.NoError(t, err)
		require.NotNil(t, usageRepo.lastLog)
		require.Equal(t, 0.0, usageRepo.lastLog.TotalCost)
		require.Equal(t, 0.0, usageRepo.lastLog.ActualCost)
		require.Equal(t, 0, userRepo.deductCalls)
	})

	t.Run("openai_gateway_record_usage_multiturn_nonzero_still_bills", func(t *testing.T) {
		usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
		userRepo := &openAIRecordUsageUserRepoStub{}
		oaSvc := &OpenAIGatewayService{
			cfg:            cfg,
			usageLogRepo:   usageRepo,
			userRepo:       userRepo,
			billingService: bs,
			resolver:       resolver,
		}
		apiKey := &APIKey{ID: 213, GroupID: &groupID, Group: group, User: &User{ID: 272}}
		err := oaSvc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
			Result: &OpenAIForwardResult{
				RequestID:     "oa_multiturn_per_req",
				Model:         "gemini-4-carbon",
				BillingModel:  "gemini-4-carbon",
				UpstreamModel: "gemini-4-carbon",
				Usage:         OpenAIUsage{OutputTokens: 25},
				TurnUsages: []OpenAIUsage{
					{},
					{OutputTokens: 25},
				},
			},
			APIKey:        apiKey,
			User:          apiKey.User,
			Account:       &Account{ID: 408, Platform: PlatformGemini, Type: AccountTypeAPIKey},
			QuotaPlatform: PlatformGemini,
		})
		require.NoError(t, err)
		require.NotNil(t, usageRepo.lastLog)
		require.InDelta(t, 0.04, usageRepo.lastLog.TotalCost, 1e-12)
		require.InDelta(t, 0.04, usageRepo.lastLog.ActualCost, 1e-12)
		require.Equal(t, 1, userRepo.deductCalls)
	})
}

func TestGeminiForwardNative_SkipUsageRecordOnZeroTokenFailures(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("stream_error_envelope_zero_tokens_skips_usage", func(t *testing.T) {
		body := "data: {\"error\":{\"code\":502,\"message\":\"upstream did not produce valid JSON\",\"status\":\"UNAVAILABLE\"}}\n\n"
		svc := newGeminiSignalService("text/event-stream", body)
		c, rec := newGeminiNativeTestContext(t)

		result, err := svc.ForwardNative(context.Background(), c, geminiSignalTestAccount(),
			"gemini-4-carbon", "streamGenerateContent", true, geminiSignalTestRequest())
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, body, rec.Body.String())
		require.True(t, result.SkipUsageRecord)

		streamErrs := GetOpsStreamErrors(c)
		require.Len(t, streamErrs, 1)
		require.Equal(t, "UNAVAILABLE", streamErrs[0].Code)
	})

	t.Run("stream_silent_eof_without_finish_or_usage_marks_incomplete_and_skips_usage", func(t *testing.T) {
		body := "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"thinking...\",\"thought\":true}],\"role\":\"model\"}}],\"modelVersion\":\"gemini-4-carbon\"}\n\n"
		svc := newGeminiSignalService("text/event-stream", body)
		c, rec := newGeminiNativeTestContext(t)

		result, err := svc.ForwardNative(context.Background(), c, geminiSignalTestAccount(),
			"gemini-4-carbon", "streamGenerateContent", true, geminiSignalTestRequest())
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, body, rec.Body.String())
		require.True(t, result.SkipUsageRecord)

		streamErrs := GetOpsStreamErrors(c)
		require.Len(t, streamErrs, 1)
		require.Equal(t, geminiSignalIncompleteStreamReason, streamErrs[0].Code)
		require.Equal(t, http.StatusBadGateway, streamErrs[0].IntendedStatus)
		require.True(t, streamErrs[0].CountTowardsSLA)
	})

	t.Run("stream_empty_body_skips_usage", func(t *testing.T) {
		svc := newGeminiSignalService("text/event-stream", "")
		c, _ := newGeminiNativeTestContext(t)

		result, err := svc.ForwardNative(context.Background(), c, geminiSignalTestAccount(),
			"gemini-4-carbon", "streamGenerateContent", true, geminiSignalTestRequest())
		require.NoError(t, err)
		require.NotNil(t, result)
		require.True(t, result.SkipUsageRecord)
	})

	t.Run("stream_partial_usage_then_error_keeps_usage_record", func(t *testing.T) {
		body := "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"partial\"}],\"role\":\"model\"}}],\"usageMetadata\":{\"promptTokenCount\":10,\"candidatesTokenCount\":2}}\n\n" +
			"data: {\"error\":{\"code\":503,\"message\":\"overloaded\",\"status\":\"UNAVAILABLE\"}}\n\n"
		svc := newGeminiSignalService("text/event-stream", body)
		c, _ := newGeminiNativeTestContext(t)

		result, err := svc.ForwardNative(context.Background(), c, geminiSignalTestAccount(),
			"gemini-4-carbon", "streamGenerateContent", true, geminiSignalTestRequest())
		require.NoError(t, err)
		require.NotNil(t, result)
		require.False(t, result.SkipUsageRecord)
		require.Equal(t, 10, result.Usage.InputTokens)
		require.Equal(t, 2, result.Usage.OutputTokens)
	})

	t.Run("non_stream_error_envelope_zero_tokens_skips_usage", func(t *testing.T) {
		body := `{"error":{"code":500,"message":"Internal error","status":"INTERNAL"}}`
		svc := newGeminiSignalService("application/json", body)
		c, _ := newGeminiNativeTestContext(t)

		result, err := svc.ForwardNative(context.Background(), c, geminiSignalTestAccount(),
			"gemini-4-carbon", "generateContent", false, geminiSignalTestRequest())
		require.NoError(t, err)
		require.NotNil(t, result)
		require.True(t, result.SkipUsageRecord)
	})

	t.Run("count_tokens_skips_usage", func(t *testing.T) {
		svc := newGeminiSignalService("application/json", `{"totalTokens":42}`)
		c, _ := newGeminiNativeTestContext(t)

		result, err := svc.ForwardNative(context.Background(), c, geminiSignalTestAccount(),
			"gemini-4-carbon", "countTokens", false, geminiSignalTestRequest())
		require.NoError(t, err)
		require.NotNil(t, result)
		require.True(t, result.SkipUsageRecord)
	})

	t.Run("non_stream_invalid_json_body_marks_abnormal_and_skips_usage", func(t *testing.T) {
		svc := newGeminiSignalService("text/html", "<html>502 Bad Gateway</html>")
		c, rec := newGeminiNativeTestContext(t)

		result, err := svc.ForwardNative(context.Background(), c, geminiSignalTestAccount(),
			"gemini-4-carbon", "generateContent", false, geminiSignalTestRequest())
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, "<html>502 Bad Gateway</html>", rec.Body.String())
		require.True(t, result.SkipUsageRecord)

		streamErrs := GetOpsStreamErrors(c)
		require.Len(t, streamErrs, 1)
		require.Equal(t, geminiSignalInvalidJSONReason, streamErrs[0].Code)
		require.Equal(t, http.StatusBadGateway, streamErrs[0].IntendedStatus)
		require.True(t, streamErrs[0].CountTowardsSLA)
	})

	t.Run("stream_unspecified_finish_reason_silent_eof_skips_usage", func(t *testing.T) {
		body := "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"partial\"}]},\"finishReason\":\"FINISH_REASON_UNSPECIFIED\"}]}\n\n"
		svc := newGeminiSignalService("text/event-stream", body)
		c, _ := newGeminiNativeTestContext(t)

		result, err := svc.ForwardNative(context.Background(), c, geminiSignalTestAccount(),
			"gemini-4-carbon", "streamGenerateContent", true, geminiSignalTestRequest())
		require.NoError(t, err)
		require.NotNil(t, result)
		require.True(t, result.SkipUsageRecord)

		streamErrs := GetOpsStreamErrors(c)
		require.Len(t, streamErrs, 1)
		require.Equal(t, geminiSignalIncompleteStreamReason, streamErrs[0].Code)
	})

	t.Run("oauth_error_envelope_with_response_object_preserves_outer_error", func(t *testing.T) {
		raw := []byte(`{"error":{"code":502,"message":"upstream failed","status":"UNAVAILABLE"},"response":{"candidates":[{"content":{"parts":[{"text":"partial"}]}}]}}`)
		unwrapped, err := unwrapGeminiResponse(raw)
		require.NoError(t, err)
		require.Equal(t, string(raw), string(unwrapped))

		sig, ok := detectGeminiResponseSignal(raw)
		require.True(t, ok)
		require.Equal(t, geminiSignalError, sig.Kind)
		require.Equal(t, "UNAVAILABLE", sig.Reason)
		require.Equal(t, http.StatusBadGateway, sig.Status)
	})

	t.Run("non_stream_oauth_upstream_stream_silent_eof_skips_usage", func(t *testing.T) {
		body := "data: {\"response\":{\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"thinking\",\"thought\":true}]}}]}}\n\n"
		svc := newGeminiSignalService("text/event-stream", body)
		svc.tokenProvider = &GeminiTokenProvider{}
		c, _ := newGeminiNativeTestContext(t)
		acc := geminiSignalTestAccount()
		acc.Type = AccountTypeOAuth
		acc.Credentials = map[string]any{
			"access_token": "tok",
			"project_id":   "proj-1",
			"expires_at":   time.Now().Add(time.Hour).Format(time.RFC3339),
		}

		result, err := svc.ForwardNative(context.Background(), c, acc,
			"gemini-4-carbon", "generateContent", false, geminiSignalTestRequest())
		require.NoError(t, err)
		require.NotNil(t, result)
		require.True(t, result.SkipUsageRecord)

		streamErrs := GetOpsStreamErrors(c)
		require.Len(t, streamErrs, 1)
		require.Equal(t, geminiSignalIncompleteStreamReason, streamErrs[0].Code)
	})
}

func TestAccountStatsCost_PerRequestZeroTokensReturnsNil(t *testing.T) {
	price := 0.04
	cs := newTestChannelServiceWithCache(t, &channelCache{
		channelByGroupID: map[int64]*Channel{
			64: {
				ID:     2,
				Status: StatusActive,
				AccountStatsPricingRules: []AccountStatsPricingRule{{
					AccountIDs: []int64{408},
					GroupIDs:   []int64{64},
					Pricing: []ChannelModelPricing{{
						Models:          []string{"gemini-4-carbon"},
						BillingMode:     BillingModePerRequest,
						PerRequestPrice: &price,
					}},
				}},
			},
		},
		groupPlatform: map[int64]string{64: PlatformGemini},
	})
	log := &UsageLog{}
	applyAccountStatsCost(context.Background(), log, cs, nil, 408, 64, "gemini-4-carbon", "gemini-4-carbon", UsageTokens{}, 0, time.Now(), false, 1)
	require.Nil(t, log.AccountStatsCost)
}
