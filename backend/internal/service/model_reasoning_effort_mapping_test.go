package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func newReasoningEffortTestAccount(platform, accountType string, mapping map[string]string) *Account {
	mappingAny := make(map[string]any, len(mapping))
	for k, v := range mapping {
		mappingAny[k] = v
	}
	return &Account{
		ID:       392,
		Name:     "antigravitymanger",
		Platform: platform,
		Type:     accountType,
		Credentials: map[string]any{
			"api_key":       "sk-test-key",
			"base_url":      "https://upstream.example",
			"model_mapping": mappingAny,
		},
	}
}

func TestAccountResolveMappedModelForReasoningEffort(t *testing.T) {
	geminiCatalog := map[string]string{
		"gemini-4-neon":           "gemini-4-neon-medium",
		"gemini-4-neon-low":       "gemini-4-neon-low",
		"gemini-4-neon-medium":    "gemini-4-neon-medium",
		"gemini-4-neon-high":      "gemini-4-neon-high",
		"gemini-4-neon-xhigh":     "gemini-4-neon-xhigh",
		"gemini-4-carbon":         "gemini-4-carbon-medium",
		"gemini-4-carbon-low":     "gemini-4-carbon-low",
		"gemini-4-carbon-medium":  "gemini-4-carbon-medium",
		"gemini-4-carbon-high":    "gemini-4-carbon-high",
		"gemini-4-hydrogen":       "gemini-4-hydrogen-medium",
		"gemini-4-hydrogen-low":   "gemini-4-hydrogen-low",
		"gemini-4-hydrogen-high":  "gemini-4-hydrogen-high",
		"gemini-4-hydrogen-xhigh": "gemini-4-hydrogen-xhigh",
		"gemini-3.8-flash":        "gemini-3.8-flash-tiered",
		"gemini-3.8-flash-high":   "gemini-3.8-flash-high",
		"gemini-3.1-pro":          "gemini-pro-agent",
		"gemini-3.1-pro-high":     "gemini-3.1-pro-high",
	}
	geminiAccount := newReasoningEffortTestAccount(PlatformGemini, AccountTypeAPIKey, geminiCatalog)

	anthropicSelfMapped := newReasoningEffortTestAccount(PlatformAnthropic, AccountTypeAPIKey, map[string]string{
		"claude-opus-4-6":         "claude-opus-4-6-thinking",
		"claude-opus-4-6-high":    "claude-opus-4-6-high",
		"claude-opus-5-5":         "claude-opus-5-5",
		"claude-opus-5-5-low":     "claude-opus-5-5-low",
		"claude-opus-5-5-medium":  "claude-opus-5-5-medium",
		"claude-opus-5-5-high":    "claude-opus-5-5-high",
		"claude-sonnet-5-5":       "claude-sonnet-5-5",
		"claude-sonnet-5-5-high":  "claude-sonnet-5-5-high",
		"claude-haiku-5-5":        "claude-haiku-5-5-high",
		"claude-haiku-5-5-medium": "claude-haiku-5-5-medium",
	})

	tests := []struct {
		name      string
		account   *Account
		requested string
		effort    string
		want      string
		wantMatch bool
	}{
		{
			name:      "bare gemini-4-neon with high routes to -high",
			account:   geminiAccount,
			requested: "gemini-4-neon",
			effort:    "high",
			want:      "gemini-4-neon-high",
			wantMatch: true,
		},
		{
			name:      "bare gemini-4-neon with xhigh routes to -xhigh",
			account:   geminiAccount,
			requested: "gemini-4-neon",
			effort:    "x-high",
			want:      "gemini-4-neon-xhigh",
			wantMatch: true,
		},
		{
			name:      "bare gemini-4-neon with max degrades to -xhigh",
			account:   geminiAccount,
			requested: "gemini-4-neon",
			effort:    "max",
			want:      "gemini-4-neon-xhigh",
			wantMatch: true,
		},
		{
			name:      "bare gemini-4-neon with minimal degrades to -low",
			account:   geminiAccount,
			requested: "gemini-4-neon",
			effort:    "minimal",
			want:      "gemini-4-neon-low",
			wantMatch: true,
		},
		{
			name:      "bare gemini-4-neon without effort keeps default -medium",
			account:   geminiAccount,
			requested: "gemini-4-neon",
			effort:    "",
			want:      "gemini-4-neon-medium",
			wantMatch: true,
		},
		{
			name:      "models/ prefix is stripped before variant lookup",
			account:   geminiAccount,
			requested: "models/gemini-4-neon",
			effort:    "HIGH",
			want:      "gemini-4-neon-high",
			wantMatch: true,
		},
		{
			name:      "bare gemini-4-carbon with xhigh degrades to -high when -xhigh absent",
			account:   geminiAccount,
			requested: "gemini-4-carbon",
			effort:    "xhigh",
			want:      "gemini-4-carbon-high",
			wantMatch: true,
		},
		{
			name:      "bare gemini-4-hydrogen with medium still hits default target even without separate -medium key",
			account:   geminiAccount,
			requested: "gemini-4-hydrogen",
			effort:    "medium",
			want:      "gemini-4-hydrogen-medium",
			wantMatch: true,
		},
		{
			name:      "explicit suffixed model is never overridden by reasoning effort",
			account:   geminiAccount,
			requested: "gemini-4-neon-medium",
			effort:    "high",
			want:      "gemini-4-neon-medium",
			wantMatch: true,
		},
		{
			name:      "non-effort alias (-tiered) is preserved",
			account:   geminiAccount,
			requested: "gemini-3.8-flash",
			effort:    "high",
			want:      "gemini-3.8-flash-tiered",
			wantMatch: true,
		},
		{
			name:      "cross-model alias (gemini-pro-agent) is preserved",
			account:   geminiAccount,
			requested: "gemini-3.1-pro",
			effort:    "high",
			want:      "gemini-pro-agent",
			wantMatch: true,
		},
		{
			name:      "self-mapped anthropic bare model routes to matching tier variant",
			account:   anthropicSelfMapped,
			requested: "claude-opus-5-5",
			effort:    "low",
			want:      "claude-opus-5-5-low",
			wantMatch: true,
		},
		{
			name:      "self-mapped anthropic bare model without effort stays bare",
			account:   anthropicSelfMapped,
			requested: "claude-opus-5-5",
			effort:    "",
			want:      "claude-opus-5-5",
			wantMatch: true,
		},
		{
			name:      "self-mapped bare model does not upgrade low request to -high when -low absent",
			account:   anthropicSelfMapped,
			requested: "claude-sonnet-5-5",
			effort:    "low",
			want:      "claude-sonnet-5-5",
			wantMatch: true,
		},
		{
			name:      "non-effort thinking alias (-thinking) is preserved",
			account:   anthropicSelfMapped,
			requested: "claude-opus-4-6",
			effort:    "high",
			want:      "claude-opus-4-6-thinking",
			wantMatch: true,
		},
		{
			name:      "tier-default anthropic bare model allows closest downgrade",
			account:   anthropicSelfMapped,
			requested: "claude-haiku-5-5",
			effort:    "low",
			want:      "claude-haiku-5-5-medium",
			wantMatch: true,
		},
		{
			name:      "unmapped model with no variants returns unmatched",
			account:   geminiAccount,
			requested: "gemini-9.9-unknown",
			effort:    "high",
			want:      "gemini-9.9-unknown",
			wantMatch: false,
		},
		{
			name:      "nil account returns original unmatched",
			account:   nil,
			requested: "gemini-4-neon",
			effort:    "high",
			want:      "gemini-4-neon",
			wantMatch: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, matched := tt.account.ResolveMappedModelForReasoningEffort(tt.requested, tt.effort)
			require.Equal(t, tt.wantMatch, matched)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestRequestedReasoningEffortExtractorsForModelMapping(t *testing.T) {
	t.Run("gemini native", func(t *testing.T) {
		require.Equal(t, "", geminiRequestedReasoningEffortForModelMapping([]byte(`{"contents":[]}`)))
		require.Equal(t, "high", geminiRequestedReasoningEffortForModelMapping([]byte(`{"generationConfig":{"thinkingConfig":{"thinkingLevel":"HIGH"}}}`)))
		require.Equal(t, "xhigh", geminiRequestedReasoningEffortForModelMapping([]byte(`{"generation_config":{"thinking_config":{"thinking_level":"x-high"}}}`)))
		require.Equal(t, "", geminiRequestedReasoningEffortForModelMapping([]byte(`{"generationConfig":{"thinkingConfig":{"thinkingBudget":-1}}}`)))
		require.Equal(t, "minimal", geminiRequestedReasoningEffortForModelMapping([]byte(`{"generationConfig":{"thinkingConfig":{"thinkingBudget":0}}}`)))
		require.Equal(t, "low", geminiRequestedReasoningEffortForModelMapping([]byte(`{"generationConfig":{"thinkingConfig":{"thinkingBudget":1024}}}`)))
		require.Equal(t, "medium", geminiRequestedReasoningEffortForModelMapping([]byte(`{"generationConfig":{"thinkingConfig":{"thinkingBudget":4096}}}`)))
		require.Equal(t, "high", geminiRequestedReasoningEffortForModelMapping([]byte(`{"generationConfig":{"thinkingConfig":{"thinkingBudget":16384}}}`)))
	})

	t.Run("responses and chat completions", func(t *testing.T) {
		require.Equal(t, "low", responsesRequestedReasoningEffortForModelMapping([]byte(`{"model":"gemini-4-hydrogen","reasoning":{"effort":"low"}}`)))
		require.Equal(t, "xhigh", responsesRequestedReasoningEffortForModelMapping([]byte(`{"model":"gemini-4-neon","reasoning_effort":"extra_high"}`)))
		require.Equal(t, "", responsesRequestedReasoningEffortForModelMapping([]byte(`{"model":"gemini-4-neon"}`)))
		require.Equal(t, "high", chatCompletionsRequestedReasoningEffortForModelMapping([]byte(`{"model":"gemini-4-neon","reasoning_effort":"HIGH"}`)))
		require.Equal(t, "medium", chatCompletionsRequestedReasoningEffortForModelMapping([]byte(`{"model":"gemini-4-neon","reasoning":{"effort":"medium"}}`)))
	})

	t.Run("anthropic messages", func(t *testing.T) {
		require.Equal(t, "", anthropicRequestedReasoningEffortForModelMapping([]byte(`{"model":"claude-opus-5-5","messages":[]}`)))
		require.Equal(t, "minimal", anthropicRequestedReasoningEffortForModelMapping([]byte(`{"model":"claude-opus-5-5","thinking":{"type":"disabled"}}`)))
		require.Equal(t, "high", anthropicRequestedReasoningEffortForModelMapping([]byte(`{"model":"claude-opus-5-5","output_config":{"effort":"high"}}`)))
		require.Equal(t, "low", anthropicRequestedReasoningEffortForModelMapping([]byte(`{"model":"claude-opus-5-5","thinking":{"type":"enabled","budget_tokens":1024}}`)))
		require.Equal(t, "medium", anthropicRequestedReasoningEffortForModelMapping([]byte(`{"model":"claude-opus-5-5","thinking":{"type":"enabled","budget_tokens":4096}}`)))
		require.Equal(t, "high", anthropicRequestedReasoningEffortForModelMapping([]byte(`{"model":"claude-opus-5-5","thinking":{"type":"enabled","budget_tokens":16000}}`)))
	})
}

func TestGeminiForwardNative_MapsBareModelByReasoningEffort(t *testing.T) {
	gin.SetMode(gin.TestMode)

	account := newReasoningEffortTestAccount(PlatformGemini, AccountTypeAPIKey, map[string]string{
		"gemini-4-neon":        "gemini-4-neon-medium",
		"gemini-4-neon-low":    "gemini-4-neon-low",
		"gemini-4-neon-medium": "gemini-4-neon-medium",
		"gemini-4-neon-high":   "gemini-4-neon-high",
		"gemini-4-neon-xhigh":  "gemini-4-neon-xhigh",
	})

	tests := []struct {
		name              string
		requestModel      string
		body              string
		wantUpstreamModel string
	}{
		{
			name:              "bare model with thinkingLevel HIGH routes to -high",
			requestModel:      "gemini-4-neon",
			body:              `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"thinkingLevel":"HIGH"}}}`,
			wantUpstreamModel: "gemini-4-neon-high",
		},
		{
			name:              "bare model without thinkingConfig keeps default -medium",
			requestModel:      "gemini-4-neon",
			body:              `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`,
			wantUpstreamModel: "gemini-4-neon-medium",
		},
		{
			name:              "explicit suffixed model stays -medium despite HIGH thinkingLevel",
			requestModel:      "gemini-4-neon-medium",
			body:              `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"thinkingLevel":"HIGH"}}}`,
			wantUpstreamModel: "gemini-4-neon-medium",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upstream := &geminiResponsesRecordingUpstream{
				responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body: io.NopCloser(strings.NewReader(
							`{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5}}`,
						)),
					}, nil
				},
			}

			svc := &GeminiMessagesCompatService{
				httpUpstream: upstream,
				cfg: &config.Config{
					Security: config.SecurityConfig{
						URLAllowlist: config.URLAllowlistConfig{AllowInsecureHTTP: true, AllowPrivateHosts: true},
					},
				},
			}

			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			req := httptest.NewRequest(http.MethodPost, "/v1beta/models/"+tt.requestModel+":generateContent", bytes.NewReader([]byte(tt.body)))
			req.Header.Set("Content-Type", "application/json")
			c.Request = req

			result, err := svc.ForwardNative(context.Background(), c, account, tt.requestModel, "generateContent", false, []byte(tt.body))
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, rec.Code)
			require.Len(t, upstream.requests, 1)
			require.Contains(t, upstream.requests[0].URL.Path, "/v1beta/models/"+tt.wantUpstreamModel+":generateContent")
			require.Equal(t, tt.requestModel, result.Model)
			require.Equal(t, tt.wantUpstreamModel, result.UpstreamModel)
		})
	}
}

func TestGeminiForwardAsResponses_MapsBareModelByReasoningEffort(t *testing.T) {
	gin.SetMode(gin.TestMode)

	modelMapping := map[string]any{
		"gemini-4-hydrogen":        "gemini-4-hydrogen-medium",
		"gemini-4-hydrogen-low":    "gemini-4-hydrogen-low",
		"gemini-4-hydrogen-medium": "gemini-4-hydrogen-medium",
		"gemini-4-hydrogen-high":   "gemini-4-hydrogen-high",
		"gemini-4-hydrogen-xhigh":  "gemini-4-hydrogen-xhigh",
	}

	t.Run("pool mode passthrough rewrites body model by reasoning.effort", func(t *testing.T) {
		account := newPoolModeGeminiTestAccount(392, "https://pool.example", modelMapping)
		upstream := &geminiResponsesRecordingUpstream{
			responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body: io.NopCloser(strings.NewReader(
						`{"id":"resp_1","object":"response","status":"completed","model":"gemini-4-hydrogen-low","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}`,
					)),
				}, nil
			},
		}

		svc := &GeminiMessagesCompatService{
			httpUpstream: upstream,
			cfg: &config.Config{
				Security: config.SecurityConfig{
					URLAllowlist: config.URLAllowlistConfig{AllowInsecureHTTP: true, AllowPrivateHosts: true},
				},
			},
		}

		body := []byte(`{"model":"gemini-4-hydrogen","input":"hello","reasoning":{"effort":"low"},"stream":false}`)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		c.Request = req

		result, err := svc.ForwardAsResponses(context.Background(), c, account, body, "", nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Len(t, upstream.bodies, 1)
		require.Equal(t, "gemini-4-hydrogen-low", gjson.GetBytes(upstream.bodies[0], "model").String())
		require.Equal(t, "gemini-4-hydrogen", result.Model)
		require.Equal(t, "gemini-4-hydrogen-low", result.UpstreamModel)
	})

	t.Run("non-pool generateContent path routes URL model by reasoning.effort", func(t *testing.T) {
		account := newReasoningEffortTestAccount(PlatformGemini, AccountTypeAPIKey, map[string]string{
			"gemini-4-hydrogen":        "gemini-4-hydrogen-medium",
			"gemini-4-hydrogen-low":    "gemini-4-hydrogen-low",
			"gemini-4-hydrogen-medium": "gemini-4-hydrogen-medium",
			"gemini-4-hydrogen-high":   "gemini-4-hydrogen-high",
			"gemini-4-hydrogen-xhigh":  "gemini-4-hydrogen-xhigh",
		})
		upstream := &geminiResponsesRecordingUpstream{
			responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body: io.NopCloser(strings.NewReader(
						`{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5}}`,
					)),
				}, nil
			},
		}

		svc := &GeminiMessagesCompatService{
			httpUpstream: upstream,
			cfg: &config.Config{
				Security: config.SecurityConfig{
					URLAllowlist: config.URLAllowlistConfig{AllowInsecureHTTP: true, AllowPrivateHosts: true},
				},
			},
		}

		body := []byte(`{"model":"gemini-4-hydrogen","input":"hello","reasoning":{"effort":"xhigh"},"stream":false}`)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		c.Request = req

		result, err := svc.ForwardAsResponses(context.Background(), c, account, body, "", nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Len(t, upstream.requests, 1)
		require.Contains(t, upstream.requests[0].URL.Path, "/v1beta/models/gemini-4-hydrogen-xhigh:generateContent")
		require.Equal(t, "gemini-4-hydrogen", result.Model)
		require.Equal(t, "gemini-4-hydrogen-xhigh", result.UpstreamModel)
	})
}

func TestGeminiForwardAsChatCompletions_MapsBareModelByReasoningEffort(t *testing.T) {
	gin.SetMode(gin.TestMode)

	account := newReasoningEffortTestAccount(PlatformGemini, AccountTypeAPIKey, map[string]string{
		"gemini-4-neon":        "gemini-4-neon-medium",
		"gemini-4-neon-low":    "gemini-4-neon-low",
		"gemini-4-neon-medium": "gemini-4-neon-medium",
		"gemini-4-neon-high":   "gemini-4-neon-high",
		"gemini-4-neon-xhigh":  "gemini-4-neon-xhigh",
	})
	upstream := &geminiResponsesRecordingUpstream{
		responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(
					`{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5}}`,
				)),
			}, nil
		},
	}

	svc := &GeminiMessagesCompatService{
		httpUpstream: upstream,
		cfg: &config.Config{
			Security: config.SecurityConfig{
				URLAllowlist: config.URLAllowlistConfig{AllowInsecureHTTP: true, AllowPrivateHosts: true},
			},
		},
	}

	body := []byte(`{"model":"gemini-4-neon","reasoning_effort":"xhigh","stream":false,"messages":[{"role":"user","content":"hi"}]}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req

	result, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, upstream.requests, 1)
	require.Contains(t, upstream.requests[0].URL.Path, "/v1beta/models/gemini-4-neon-xhigh:generateContent")
	require.Equal(t, "gemini-4-neon", result.Model)
	require.Equal(t, "gemini-4-neon-xhigh", result.UpstreamModel)
}

func TestAntigravityGatewayService_GetMappedModelForReasoningEffort(t *testing.T) {
	svc := &AntigravityGatewayService{}
	account := newAntigravityAccountWithMapping(map[string]string{
		"gemini-4-neon":         "gemini-4-neon-medium",
		"gemini-4-neon-low":     "gemini-4-neon-low",
		"gemini-4-neon-medium":  "gemini-4-neon-medium",
		"gemini-4-neon-high":    "gemini-4-neon-high",
		"gemini-4-neon-xhigh":   "gemini-4-neon-xhigh",
		"gemini-3.8-flash-low":  "gemini-3.8-flash-low",
		"gemini-3.8-flash-high": "gemini-3.8-flash-high",
	})

	require.Equal(t, "gemini-4-neon-medium", svc.getMappedModelForReasoningEffort(account, "gemini-4-neon", "", "high"))
	require.Equal(t, "gemini-4-neon-high", svc.getMappedModelForReasoningEffort(account, "gemini-4-neon", "high", "high"))
	require.Equal(t, "gemini-4-neon-xhigh", svc.getMappedModelForReasoningEffort(account, "gemini-4-neon", "xhigh", "xhigh"))
	require.Equal(t, "gemini-4-neon-low", svc.getMappedModelForReasoningEffort(account, "gemini-4-neon", "low", "low"))
	require.Equal(t, "gemini-4-neon-medium", svc.getMappedModelForReasoningEffort(account, "gemini-4-neon-medium", "high", "high"))
	require.Equal(t, "gemini-3.8-flash-high", svc.getMappedModelForReasoningEffort(account, "gemini-3.8-flash", "", "high"))
	require.Equal(t, "gemini-3.8-flash-low", svc.getMappedModelForReasoningEffort(account, "gemini-3.8-flash", "low", "low"))
	require.Empty(t, svc.getMappedModelForReasoningEffort(account, "gemini-9.9-flash", "high", "high"))
}
