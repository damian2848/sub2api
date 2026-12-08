package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type geminiResponsesRecordingUpstream struct {
	mu        int
	requests  []*http.Request
	bodies    [][]byte
	profiles  []HTTPUpstreamProfile
	responder func(call int, req *http.Request, body []byte) (*http.Response, error)
}

func (u *geminiResponsesRecordingUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	var bodyBytes []byte
	if req != nil && req.Body != nil {
		bodyBytes, _ = io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	}
	call := len(u.requests)
	u.requests = append(u.requests, req)
	u.bodies = append(u.bodies, bodyBytes)
	if req != nil {
		u.profiles = append(u.profiles, HTTPUpstreamProfileFromContext(req.Context()))
	} else {
		u.profiles = append(u.profiles, HTTPUpstreamProfileDefault)
	}
	return u.responder(call, req, bodyBytes)
}

func (u *geminiResponsesRecordingUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxyURL, accountID, concurrency)
}

func newPoolModeGeminiTestAccount(id int64, baseURL string, modelMapping map[string]any) *Account {
	creds := map[string]any{
		"api_key":   "sk-pool-gemini",
		"base_url":  baseURL,
		"pool_mode": true,
	}
	if modelMapping != nil {
		creds["model_mapping"] = modelMapping
	}
	return &Account{
		ID:          id,
		Name:        "gemini-pool",
		Platform:    PlatformGemini,
		Type:        AccountTypeAPIKey,
		Concurrency: 5,
		Credentials: creds,
	}
}

func newGinResponsesContext(path string, body string, apiKeyID int64, headers map[string]string) (*gin.Context, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if apiKeyID > 0 {
		c.Set("api_key", &APIKey{ID: apiKeyID})
	}
	c.Request = req
	return c, rec
}

func TestGeminiForwardAsResponses_PoolModeNonStreamPassthroughAndUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)

	upstreamResp := `{"id":"resp_pool_1","object":"response","model":"gemini-2.5-pro-upstream","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello from pool"}]}],"usage":{"input_tokens":100,"output_tokens":25,"total_tokens":125,"input_tokens_details":{"cached_tokens":40}}}`

	upstream := &geminiResponsesRecordingUpstream{
		responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header: http.Header{
					"Content-Type": []string{"application/json"},
					"X-Request-Id": []string{"req-pool-nonstream"},
				},
				Body: io.NopCloser(strings.NewReader(upstreamResp)),
			}, nil
		},
	}

	svc := &GeminiMessagesCompatService{
		httpUpstream: upstream,
		cfg:          &config.Config{},
	}
	account := newPoolModeGeminiTestAccount(392, "https://pool-gateway.example.com", map[string]any{
		"gemini-2.5-pro": "gemini-2.5-pro-mapped",
	})

	reqBody := `{"model":"gemini-2.5-pro","instructions":"be concise","input":[{"role":"user","content":"ping"}],"tools":[{"type":"function","name":"lookup","parameters":{"type":"object"}}],"tool_choice":"auto","reasoning":{"effort":"high"},"stream":false}`
	c, rec := newGinResponsesContext("/v1/responses", reqBody, 88, nil)

	res, err := svc.ForwardAsResponses(WithGeminiCompatSessionHash(c.Request.Context(), "sess-seed-1"), c, account, []byte(reqBody))
	require.NoError(t, err)
	require.NotNil(t, res)

	require.Len(t, upstream.requests, 1)
	sentReq := upstream.requests[0]
	sentBody := upstream.bodies[0]

	require.Equal(t, http.MethodPost, sentReq.Method)
	require.Equal(t, "https://pool-gateway.example.com/v1/responses", sentReq.URL.String())
	require.Equal(t, "Bearer sk-pool-gemini", sentReq.Header.Get("Authorization"))
	require.Equal(t, "application/json", sentReq.Header.Get("Content-Type"))
	require.Equal(t, HTTPUpstreamProfileGemini, upstream.profiles[0])

	expectedSessionID := isolateGeminiPoolUpstreamSessionID(88, 392, "sess-seed-1")
	require.NotEmpty(t, expectedSessionID)
	require.Equal(t, expectedSessionID, sentReq.Header.Get("X-Session-ID"))

	// Mapped model replaced while preserving full Responses fields.
	require.Equal(t, "gemini-2.5-pro-mapped", gjson.GetBytes(sentBody, "model").String())
	require.Equal(t, "be concise", gjson.GetBytes(sentBody, "instructions").String())
	require.Equal(t, "lookup", gjson.GetBytes(sentBody, "tools.0.name").String())
	require.Equal(t, "auto", gjson.GetBytes(sentBody, "tool_choice").String())
	require.Equal(t, "high", gjson.GetBytes(sentBody, "reasoning.effort").String())

	// Response body passed through verbatim and usage extracted properly (cached tokens deducted from InputTokens).
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, upstreamResp, rec.Body.String())
	require.Equal(t, "req-pool-nonstream", res.RequestID)
	require.Equal(t, "gemini-2.5-pro", res.Model)
	require.Equal(t, "gemini-2.5-pro-mapped", res.UpstreamModel)
	require.False(t, res.Stream)
	require.Equal(t, 60, res.Usage.InputTokens)
	require.Equal(t, 25, res.Usage.OutputTokens)
	require.Equal(t, 40, res.Usage.CacheReadInputTokens)
}

func TestGeminiForwardAsResponses_PoolModeStreamPassthroughKeepaliveAndDoneVariants(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, terminalEvent := range []string{"response.completed", "response.done"} {
		t.Run(terminalEvent, func(t *testing.T) {
			sseStream := ": keepalive\n\n" +
				"event: response.created\n" +
				`data: {"type":"response.created","response":{"id":"resp_stream_1","model":"gemini-3-flash"}}` + "\n\n" +
				"event: response.output_text.delta\n" +
				`data: {"type":"response.output_text.delta","delta":"Hello"}` + "\n\n" +
				"event: " + terminalEvent + "\n" +
				`data: {"type":"` + terminalEvent + `","response":{"id":"resp_stream_1","model":"gemini-3-flash","status":"completed","usage":{"input_tokens":50,"output_tokens":12,"input_tokens_details":{"cached_tokens":15}}}}` + "\n\n" +
				"data: [DONE]\n\n"

			upstream := &geminiResponsesRecordingUpstream{
				responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header: http.Header{
							"Content-Type": []string{"text/event-stream"},
							"X-Request-Id": []string{"req-pool-stream"},
						},
						Body: io.NopCloser(strings.NewReader(sseStream)),
					}, nil
				},
			}

			svc := &GeminiMessagesCompatService{
				httpUpstream: upstream,
				cfg:          &config.Config{},
			}
			account := newPoolModeGeminiTestAccount(326, "https://geminiweb.example.com/v1", nil)
			reqBody := `{"model":"gemini-3-flash","input":"hi","stream":true}`
			c, rec := newGinResponsesContext("/v1/responses", reqBody, 42, map[string]string{
				"X-Session-ID": "client-explicit-session-99",
			})

			res, err := svc.ForwardAsResponses(WithGeminiCompatSessionHash(c.Request.Context(), "fallback-hash"), c, account, []byte(reqBody))
			require.NoError(t, err)
			require.NotNil(t, res)

			require.Len(t, upstream.requests, 1)
			sentReq := upstream.requests[0]
			require.Equal(t, "https://geminiweb.example.com/v1/responses", sentReq.URL.String())
			require.Equal(t, "text/event-stream", sentReq.Header.Get("Accept"))
			require.Equal(t, "client-explicit-session-99", sentReq.Header.Get("X-Session-ID"))

			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, sseStream, rec.Body.String(), "SSE stream including : keepalive must be passed through verbatim")
			require.True(t, res.Stream)
			require.NotNil(t, res.FirstTokenMs, "firstTokenMs must be recorded on first semantic delta")
			require.Equal(t, 35, res.Usage.InputTokens)
			require.Equal(t, 12, res.Usage.OutputTokens)
			require.Equal(t, 15, res.Usage.CacheReadInputTokens)
		})
	}
}

type failingFlushResponseWriter struct {
	gin.ResponseWriter
	failAfterWrites int
	writes          int
}

func (w *failingFlushResponseWriter) Write(b []byte) (int, error) {
	w.writes++
	if w.writes > w.failAfterWrites {
		return 0, errors.New("broken pipe")
	}
	return w.ResponseWriter.Write(b)
}

func (w *failingFlushResponseWriter) WriteString(s string) (int, error) {
	w.writes++
	if w.writes > w.failAfterWrites {
		return 0, errors.New("broken pipe")
	}
	return w.ResponseWriter.WriteString(s)
}

func TestGeminiForwardAsResponses_PoolModeStreamClientDisconnectBillsUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)

	sseStream := "event: response.output_text.delta\n" +
		`data: {"type":"response.output_text.delta","delta":"part1"}` + "\n\n" +
		"event: response.completed\n" +
		`data: {"type":"response.completed","response":{"id":"resp_disc","usage":{"input_tokens":30,"output_tokens":9,"input_tokens_details":{"cached_tokens":10}}}}` + "\n\n"

	upstream := &geminiResponsesRecordingUpstream{
		responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(sseStream)),
			}, nil
		},
	}

	svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
	account := newPoolModeGeminiTestAccount(392, "https://pool-gateway.example.com", nil)
	reqBody := `{"model":"gemini-2.5-flash","input":"hi","stream":true}`
	c, _ := newGinResponsesContext("/v1/responses", reqBody, 10, nil)
	c.Writer = &failingFlushResponseWriter{ResponseWriter: c.Writer, failAfterWrites: 1}

	res, err := svc.ForwardAsResponses(WithGeminiCompatSessionHash(c.Request.Context(), "sess-1"), c, account, []byte(reqBody))
	require.NoError(t, err)
	require.NotNil(t, res)
	require.True(t, res.ClientDisconnect)
	require.Equal(t, 20, res.Usage.InputTokens)
	require.Equal(t, 9, res.Usage.OutputTokens)
	require.Equal(t, 10, res.Usage.CacheReadInputTokens)
}

func TestGeminiForwardAsResponses_NonPoolAccountConvertsViaGeminiV1Beta(t *testing.T) {
	gin.SetMode(gin.TestMode)

	geminiJSON := `{"candidates":[{"content":{"role":"model","parts":[{"text":"converted answer"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":18,"candidatesTokenCount":6,"cachedContentTokenCount":8}}`

	upstream := &geminiResponsesRecordingUpstream{
		responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(geminiJSON)),
			}, nil
		},
	}

	svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
	nonPoolAccount := &Account{
		ID:       501,
		Platform: PlatformGemini,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"api_key":  "ai-studio-key",
			"base_url": "https://generativelanguage.googleapis.com",
		},
	}

	reqBody := `{"model":"gemini-2.5-flash","input":"hello","stream":false}`
	c, rec := newGinResponsesContext("/v1/responses", reqBody, 11, nil)

	res, err := svc.ForwardAsResponses(WithGeminiCompatSessionHash(c.Request.Context(), "sess-nonpool"), c, nonPoolAccount, []byte(reqBody))
	require.NoError(t, err)
	require.NotNil(t, res)

	require.Len(t, upstream.requests, 1)
	sentReq := upstream.requests[0]
	require.Contains(t, sentReq.URL.Path, "/v1beta/models/gemini-2.5-flash:generateContent")
	require.Empty(t, sentReq.Header.Get("X-Session-ID"), "non-pool Gemini API key must not inject X-Session-ID")

	require.Equal(t, http.StatusOK, rec.Code)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &parsed))
	require.Equal(t, "response", parsed["object"])
	require.Equal(t, "converted answer", gjson.GetBytes(rec.Body.Bytes(), "output.0.content.0.text").String())
	require.Equal(t, 10, res.Usage.InputTokens)
	require.Equal(t, 6, res.Usage.OutputTokens)
	require.Equal(t, 8, res.Usage.CacheReadInputTokens)

	// Also verify streaming conversion for non-pool Gemini account
	geminiSSE := `data: {"candidates":[{"content":{"role":"model","parts":[{"text":"stream ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":14,"candidatesTokenCount":5,"cachedContentTokenCount":4}}` + "\n\n"
	streamUpstream := &geminiResponsesRecordingUpstream{
		responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(geminiSSE)),
			}, nil
		},
	}
	streamSvc := &GeminiMessagesCompatService{httpUpstream: streamUpstream, cfg: &config.Config{}}
	streamReq := `{"model":"gemini-2.5-flash","input":"hello","stream":true}`
	sc, srec := newGinResponsesContext("/v1/responses", streamReq, 11, nil)
	sres, serr := streamSvc.ForwardAsResponses(WithGeminiCompatSessionHash(sc.Request.Context(), "sess-nonpool-stream"), sc, nonPoolAccount, []byte(streamReq))
	require.NoError(t, serr)
	require.NotNil(t, sres)
	require.Contains(t, streamUpstream.requests[0].URL.Path, "/v1beta/models/gemini-2.5-flash:streamGenerateContent")
	require.Contains(t, srec.Body.String(), `"type":"response.output_text.delta"`)
	require.Contains(t, srec.Body.String(), `"delta":"stream ok"`)
	require.Contains(t, srec.Body.String(), `"type":"response.completed"`)
	require.Equal(t, 10, sres.Usage.InputTokens)
	require.Equal(t, 5, sres.Usage.OutputTokens)
	require.Equal(t, 4, sres.Usage.CacheReadInputTokens)
}

func TestGeminiForwardAsResponses_PoolModeRetryableStatusReturnsFailoverError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	upstream := &geminiResponsesRecordingUpstream{
		responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusServiceUnavailable,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"pool overloaded"}}`)),
			}, nil
		},
	}
	svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
	acc := newPoolModeGeminiTestAccount(392, "https://pool-gateway.example.com", nil)
	acc.Credentials["pool_mode_retry_status_codes"] = []any{float64(503)}

	c, rec := newGinResponsesContext("/v1/responses", `{"model":"gemini-2.5-pro","input":"hi"}`, 1, nil)
	res, err := svc.ForwardAsResponses(WithGeminiCompatSessionHash(c.Request.Context(), "sess-1"), c, acc, []byte(`{"model":"gemini-2.5-pro","input":"hi"}`))
	require.Nil(t, res)
	var failoverErr *UpstreamFailoverError
	require.ErrorAs(t, err, &failoverErr)
	require.Equal(t, http.StatusServiceUnavailable, failoverErr.StatusCode)
	require.True(t, failoverErr.RetryableOnSameAccount)
	require.Empty(t, rec.Body.String())
}

func TestGeminiPoolSessionIDInjection_AllOutboundPathsAndIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1. Verify HMAC tenant + account isolation
	idKey1Acc1 := isolateGeminiPoolUpstreamSessionID(101, 326, "gemini:same-hash")
	idKey1Acc1Plain := isolateGeminiPoolUpstreamSessionID(101, 326, "same-hash")
	idKey2Acc1 := isolateGeminiPoolUpstreamSessionID(202, 326, "same-hash")
	idKey1Acc2 := isolateGeminiPoolUpstreamSessionID(101, 392, "same-hash")
	require.NotEmpty(t, idKey1Acc1)
	require.Equal(t, idKey1Acc1, idKey1Acc1Plain, "gemini: prefix should normalize to same isolated ID")
	require.NotEqual(t, idKey1Acc1, idKey2Acc1, "different API keys must not share upstream session IDs")
	require.NotEqual(t, idKey1Acc1, idKey1Acc2, "different accounts must not share upstream session IDs")

	geminiOKBody := `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":2}}`

	t.Run("ForwardNative_injects_X_Session_ID", func(t *testing.T) {
		upstream := &geminiResponsesRecordingUpstream{
			responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(geminiOKBody)),
				}, nil
			},
		}
		svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
		acc := newPoolModeGeminiTestAccount(326, "https://geminiweb.example.com", nil)
		c, _ := newGinResponsesContext("/v1beta/models/gemini-2.5-flash:generateContent", `{}`, 77, nil)
		ctx := WithGeminiCompatSessionHash(c.Request.Context(), "gemini:native-turn-hash")

		_, err := svc.ForwardNative(ctx, c, acc, "gemini-2.5-flash", "generateContent", false, []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`))
		require.NoError(t, err)
		require.Len(t, upstream.requests, 1)
		require.Equal(t, isolateGeminiPoolUpstreamSessionID(77, 326, "native-turn-hash"), upstream.requests[0].Header.Get("X-Session-ID"))
		require.Equal(t, HTTPUpstreamProfileGemini, upstream.profiles[0])
	})

	t.Run("Forward_Messages_injects_X_Session_ID", func(t *testing.T) {
		upstream := &geminiResponsesRecordingUpstream{
			responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(geminiOKBody)),
				}, nil
			},
		}
		svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
		acc := newPoolModeGeminiTestAccount(392, "https://agm.example.com", nil)
		claudeReq := `{"model":"gemini-2.5-flash","max_tokens":64,"messages":[{"role":"user","content":"hello"}]}`
		c, _ := newGinResponsesContext("/v1/messages", claudeReq, 77, nil)
		ctx := WithGeminiCompatSessionHash(c.Request.Context(), "gemini:messages-turn-hash")

		_, err := svc.Forward(ctx, c, acc, []byte(claudeReq))
		require.NoError(t, err)
		require.Len(t, upstream.requests, 1)
		require.Equal(t, isolateGeminiPoolUpstreamSessionID(77, 392, "messages-turn-hash"), upstream.requests[0].Header.Get("X-Session-ID"))
		require.Equal(t, HTTPUpstreamProfileGemini, upstream.profiles[0])
	})

	t.Run("ForwardAsChatCompletions_injects_X_Session_ID", func(t *testing.T) {
		upstream := &geminiResponsesRecordingUpstream{
			responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(geminiOKBody)),
				}, nil
			},
		}
		svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
		acc := newPoolModeGeminiTestAccount(392, "https://agm.example.com", nil)
		ccReq := `{"model":"gemini-2.5-flash","messages":[{"role":"user","content":"hello"}]}`
		c, _ := newGinResponsesContext("/v1/chat/completions", ccReq, 77, nil)
		ctx := WithGeminiCompatSessionHash(c.Request.Context(), "cc-turn-hash")

		_, err := svc.ForwardAsChatCompletions(ctx, c, acc, []byte(ccReq))
		require.NoError(t, err)
		require.Len(t, upstream.requests, 1)
		require.Equal(t, isolateGeminiPoolUpstreamSessionID(77, 392, "cc-turn-hash"), upstream.requests[0].Header.Get("X-Session-ID"))
		require.Equal(t, HTTPUpstreamProfileGemini, upstream.profiles[0])
	})
}

func TestGeminiNativeStreaming_KeepaliveForwardedWithoutPollutingFallbackBuffer(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("keepalive_before_unframed_error_json_preserves_error_detection", func(t *testing.T) {
		streamWithKeepaliveAndError := ": keepalive\n\n" +
			"  : ping\n\n" +
			`{"error":{"code":503,"message":"Model capacity exhausted after heartbeat","status":"UNAVAILABLE"}}` + "\n"

		upstream := &geminiResponsesRecordingUpstream{
			responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader(streamWithKeepaliveAndError)),
				}, nil
			},
		}
		svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
		acc := newPoolModeGeminiTestAccount(392, "https://agm.example.com", nil)
		c, rec := newGinResponsesContext("/v1beta/models/gemini-2.5-pro:streamGenerateContent", `{}`, 1, nil)

		_, err := svc.ForwardNative(c.Request.Context(), c, acc, "gemini-2.5-pro", "streamGenerateContent", true, []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`))
		require.NoError(t, err)

		// Both keepalive lines are flushed verbatim to client.
		require.Contains(t, rec.Body.String(), ": keepalive\n\n")
		require.Contains(t, rec.Body.String(), "  : ping\n\n")

		// Because `: keepalive` was NOT added to fallback buffer, finalizeGeminiSSESignal cleanly parses the JSON error envelope!
		v, exists := c.Get(OpsUpstreamErrorsKey)
		require.True(t, exists, "expected ops upstream error event from fallback JSON detection")
		events, ok := v.([]*OpsUpstreamErrorEvent)
		require.True(t, ok)
		require.NotEmpty(t, events)
		require.Contains(t, events[0].Message, "Model capacity exhausted after heartbeat")
	})

	t.Run("keepalive_then_normal_data_sse_passes_through_cleanly", func(t *testing.T) {
		sse := ": keepalive\n\n" +
			`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"pong"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":3}}` + "\n\n"

		upstream := &geminiResponsesRecordingUpstream{
			responder: func(_ int, _ *http.Request, _ []byte) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader(sse)),
				}, nil
			},
		}
		svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
		acc := newPoolModeGeminiTestAccount(326, "https://geminiweb.example.com", nil)
		c, rec := newGinResponsesContext("/v1beta/models/gemini-2.5-flash:streamGenerateContent", `{}`, 1, nil)

		res, err := svc.ForwardNative(c.Request.Context(), c, acc, "gemini-2.5-flash", "streamGenerateContent", true, []byte(`{"contents":[{"role":"user","parts":[{"text":"ping"}]}]}`))
		require.NoError(t, err)
		require.NotNil(t, res)
		require.Equal(t, sse, rec.Body.String())
		require.Equal(t, 7, res.Usage.InputTokens)
		require.Equal(t, 3, res.Usage.OutputTokens)
	})
}
