package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type geminiCompatSessionHashContextKey struct{}

// WithGeminiCompatSessionHash attaches a precomputed sticky session hash to ctx
// so Gemini compatibility forwarders can derive an isolated outbound X-Session-ID
// for pool-mode API key upstreams without reparsing the request body.
func WithGeminiCompatSessionHash(ctx context.Context, sessionHash string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(sessionHash)
	if trimmed == "" {
		return ctx
	}
	return context.WithValue(ctx, geminiCompatSessionHashContextKey{}, trimmed)
}

func geminiCompatSessionHashFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(geminiCompatSessionHashContextKey{}).(string)
	return strings.TrimSpace(v)
}

// isolateGeminiPoolUpstreamSessionID derives a deterministic, tenant- and account-isolated
// session identifier using HMAC-SHA256 over (apiKeyID, accountID, rawSeed).
func isolateGeminiPoolUpstreamSessionID(apiKeyID, accountID int64, raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "gemini:")
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	key := fmt.Sprintf("sub2api:gemini-pool-session:v1:key:%d:account:%d", apiKeyID, accountID)
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write([]byte(raw))
	sum := mac.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

// applyGeminiPoolSessionIDHeader injects X-Session-ID for pool-mode Gemini API key accounts
// (e.g. antigravity-manager, geminiweb2api) when X-Session-ID is not already set on headers.
// Explicit client session headers (via ExtractClientSessionID) take precedence; otherwise
// a tenant+account isolated session ID is derived from fallbackSessionHash or request context.
func applyGeminiPoolSessionIDHeader(c *gin.Context, account *Account, headers http.Header, fallbackSessionHash string) {
	if headers == nil || account == nil || account.Type != AccountTypeAPIKey || !account.IsPoolMode() {
		return
	}
	if strings.TrimSpace(headers.Get("X-Session-ID")) != "" {
		return
	}
	if clientSessionID := ExtractClientSessionID(c); clientSessionID != "" {
		headers.Set("X-Session-ID", clientSessionID)
		return
	}

	seed := strings.TrimSpace(fallbackSessionHash)
	if seed == "" && c != nil && c.Request != nil {
		seed = geminiCompatSessionHashFromContext(c.Request.Context())
	}
	if seed == "" && c != nil && c.Request != nil {
		seed = sanitizeSessionID(c.GetHeader("x-gemini-api-privileged-user-id"))
	}
	if seed == "" {
		return
	}
	if isolated := isolateGeminiPoolUpstreamSessionID(getAPIKeyIDFromContext(c), account.ID, seed); isolated != "" {
		headers.Set("X-Session-ID", isolated)
	}
}

func resolveGeminiPoolFallbackSessionHash(
	ctx context.Context,
	c *gin.Context,
	protocol string,
	model string,
	body []byte,
	parsedReq *ParsedRequest,
) string {
	if fromCtx := geminiCompatSessionHashFromContext(ctx); fromCtx != "" {
		return fromCtx
	}
	if c != nil && c.Request != nil {
		if fromReqCtx := geminiCompatSessionHashFromContext(c.Request.Context()); fromReqCtx != "" {
			return fromReqCtx
		}
	}

	if protocol == "gemini_native" {
		if c != nil && c.Request != nil {
			if privID := sanitizeSessionID(c.GetHeader("x-gemini-api-privileged-user-id")); privID != "" {
				return privID
			}
		}
		return GenerateGeminiContentSessionHash(getAPIKeyIDFromContext(c), model, body)
	}

	if len(body) > 0 {
		for _, field := range []string{"prompt_cache_key", "previous_response_id"} {
			if v := strings.TrimSpace(gjson.GetBytes(body, field).String()); v != "" {
				return v
			}
		}
	}

	req := parsedReq
	if req == nil && len(body) > 0 {
		req, _ = ParseGatewayRequestValidated(NewRequestBodyRef(body), protocol)
	}
	if req != nil {
		if req.SessionContext == nil && c != nil && c.Request != nil {
			req.SessionContext = &SessionContext{
				UserAgent: c.GetHeader("User-Agent"),
				APIKeyID:  getAPIKeyIDFromContext(c),
			}
		}
		var hashGen GatewayService
		if h := hashGen.GenerateSessionHash(req); h != "" {
			return h
		}
	}
	return ""
}

func (s *GeminiMessagesCompatService) doUpstreamWithProfile(
	upstreamReq *http.Request,
	proxyURL string,
	accountID int64,
	accountConcurrency int,
	profile HTTPUpstreamProfile,
) (*http.Response, error) {
	if upstreamReq != nil && profile != HTTPUpstreamProfileDefault {
		upstreamReq = upstreamReq.WithContext(WithHTTPUpstreamProfile(upstreamReq.Context(), profile))
	}
	return s.httpUpstream.Do(upstreamReq, proxyURL, accountID, accountConcurrency)
}

func openAIUsageToClaudeUsage(u OpenAIUsage) ClaudeUsage {
	tokens := u.billingUsageTokens()
	return ClaudeUsage{
		InputTokens:              tokens.InputTokens,
		OutputTokens:             tokens.OutputTokens,
		CacheCreationInputTokens: tokens.CacheCreationTokens,
		CacheReadInputTokens:     tokens.CacheReadTokens,
		CacheCreation5mTokens:    tokens.CacheCreation5mTokens,
		CacheCreation1hTokens:    tokens.CacheCreation1hTokens,
		ImageOutputTokens:        tokens.ImageOutputTokens,
	}
}

// ForwardAsResponses handles OpenAI Responses API requests for PlatformGemini accounts.
//   - Pool-mode APIKey accounts (e.g. antigravity-manager, geminiweb2api) natively support
//     POST /v1/responses and X-Session-ID affinity: forward directly without Anthropic/Gemini
//     double conversion.
//   - Non-pool Gemini accounts (standard AI Studio APIKey, OAuth, Vertex ServiceAccount):
//     convert Responses -> Anthropic -> Gemini GenerateContent and translate back to Responses
//     JSON/SSE via apicompat.
func (s *GeminiMessagesCompatService) ForwardAsResponses(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	sessionHash string,
	parsedReq *ParsedRequest,
) (*ForwardResult, error) {
	if account == nil {
		writeResponsesError(c, http.StatusBadGateway, "upstream_error", "Gemini account is not available")
		return nil, errors.New("gemini account is nil")
	}

	normalizedBody, normalized, err := normalizeOpenAIResponsesLegacyIngressWithConfig(s.cfg, body)
	if err != nil {
		writeResponsesError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return nil, err
	}
	if normalized {
		body = normalizedBody
	}

	if account.Type == AccountTypeAPIKey && account.IsPoolMode() {
		return s.forwardResponsesPoolModePassthrough(ctx, c, account, body, sessionHash, parsedReq)
	}
	return s.forwardResponsesViaGeminiGenerateContent(ctx, c, account, body, sessionHash)
}

func (s *GeminiMessagesCompatService) forwardResponsesPoolModePassthrough(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	sessionHash string,
	parsedReq *ParsedRequest,
) (*ForwardResult, error) {
	beginUpstreamResponseModelObservation(c)
	startTime := time.Now()

	originalModel := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	if originalModel == "" {
		writeResponsesError(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return nil, errors.New("model is required")
	}
	clientStream := gjson.GetBytes(body, "stream").Bool()

	mappedModel := strings.TrimSpace(account.GetMappedModelForReasoningEffort(
		originalModel,
		responsesRequestedReasoningEffortForModelMapping(body),
	))
	if mappedModel == "" {
		mappedModel = originalModel
	}
	if geminiImageGenerationDenied(c, body, originalModel, mappedModel) {
		writeResponsesError(c, http.StatusBadRequest, "invalid_request_error", ImageGenerationPermissionMessage())
		return nil, errors.New(ImageGenerationPermissionMessage())
	}

	forwardBody := body
	if mappedModel != originalModel {
		patched, err := sjson.SetBytes(forwardBody, "model", mappedModel)
		if err != nil {
			writeResponsesError(c, http.StatusBadRequest, "invalid_request_error", "Failed to rewrite request model")
			return nil, err
		}
		forwardBody = patched
	}

	fallbackSeed := strings.TrimSpace(sessionHash)
	if fallbackSeed == "" {
		fallbackSeed = resolveGeminiPoolFallbackSessionHash(ctx, c, "responses", originalModel, forwardBody, parsedReq)
	}

	apiKey := strings.TrimSpace(account.GetCredential("api_key"))
	if apiKey == "" {
		writeResponsesError(c, http.StatusBadGateway, "upstream_error", "gemini api_key not configured")
		return nil, errors.New("gemini api_key not configured")
	}

	baseURL := account.GetGeminiBaseURL(geminicli.AIStudioBaseURL)
	normalizedBaseURL, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		writeResponsesError(c, http.StatusBadGateway, "upstream_error", err.Error())
		return nil, err
	}
	targetURL := buildOpenAIResponsesURL(normalizedBaseURL)

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	upstreamReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(forwardBody))
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		writeResponsesError(c, http.StatusBadGateway, "upstream_error", err.Error())
		return nil, err
	}
	upstreamReq.Header.Set("Authorization", "Bearer "+apiKey)
	upstreamReq.Header.Set("Content-Type", "application/json")
	if clientStream {
		upstreamReq.Header.Set("Accept", "text/event-stream")
	}
	applyGeminiPoolSessionIDHeader(c, account, upstreamReq.Header, fallbackSeed)

	resp, err := s.doUpstreamWithProfile(upstreamReq, proxyURL, account.ID, account.Concurrency, HTTPUpstreamProfileGemini)
	if err != nil {
		return nil, s.handleUpstreamTransportError(ctx, c, account, err)
	}
	defer func() { _ = resp.Body.Close() }()

	requestID := resp.Header.Get("x-request-id")
	if requestID == "" {
		requestID = resp.Header.Get("x-goog-request-id")
	}
	if requestID != "" {
		c.Header("x-request-id", requestID)
	}

	if resp.StatusCode >= http.StatusBadRequest {
		respBody := s.readUpstreamErrorBody(resp)
		policy := ErrorPolicySkipped
		if s.rateLimitService != nil {
			policy = s.rateLimitService.CheckErrorPolicy(ctx, account, resp.StatusCode, respBody, mappedModel)
		} else if account.IsCustomErrorCodesEnabled() && account.ShouldHandleErrorCode(resp.StatusCode) {
			policy = ErrorPolicyMatched
		}

		switch policy {
		case ErrorPolicySkipped:
			if failoverErr := s.skippedErrorPolicyFailoverError(c, account, resp.StatusCode, respBody, requestID); failoverErr != nil {
				failoverErr.ResponseHeaders = resp.Header.Clone()
				return nil, failoverErr
			}
			if !account.IsCustomErrorCodesEnabled() && account.IsPoolMode() && account.IsPoolModeRetryableStatus(resp.StatusCode) {
				upstreamMsg := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(respBody)))
				appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
					ProxyID:            opsUpstreamProxyID(account),
					ProxyName:          opsUpstreamProxyName(account),
					Platform:           account.Platform,
					AccountID:          account.ID,
					AccountName:        account.Name,
					UpstreamStatusCode: resp.StatusCode,
					UpstreamRequestID:  requestID,
					Kind:               "failover",
					Message:            upstreamMsg,
					Detail:             s.upstreamErrorDetail(respBody),
				})
				return nil, &UpstreamFailoverError{
					StatusCode:             resp.StatusCode,
					ResponseBody:           respBody,
					ResponseHeaders:        resp.Header.Clone(),
					RetryableOnSameAccount: true,
				}
			}
			if account.IsCustomErrorCodesEnabled() {
				return nil, s.writeGeminiCustomCodeSkippedError(c, account, resp.StatusCode, requestID, respBody, func() {
					writeResponsesError(c, http.StatusInternalServerError, "server_error", geminiCustomCodeSkippedClientMessage)
				})
			}
			return nil, s.writeGeminiNativeUpstreamError(c, account, resp, respBody, requestID, false)

		case ErrorPolicyMatched, ErrorPolicyTempUnscheduled:
			if policy == ErrorPolicyMatched {
				s.handleGeminiUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody)
			}
			upstreamMsg := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(respBody)))
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
				ProxyID:            opsUpstreamProxyID(account),
				ProxyName:          opsUpstreamProxyName(account),
				Platform:           account.Platform,
				AccountID:          account.ID,
				AccountName:        account.Name,
				UpstreamStatusCode: resp.StatusCode,
				UpstreamRequestID:  requestID,
				Kind:               "failover",
				Message:            upstreamMsg,
				Detail:             s.upstreamErrorDetail(respBody),
			})
			return nil, &UpstreamFailoverError{
				StatusCode:             resp.StatusCode,
				ResponseBody:           respBody,
				ResponseHeaders:        resp.Header.Clone(),
				RetryableOnSameAccount: policy != ErrorPolicyTempUnscheduled && account.IsPoolMode() && account.IsPoolModeRetryableStatus(resp.StatusCode),
			}
		}

		s.handleGeminiUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody)
		if s.shouldFailoverGeminiUpstreamError(resp.StatusCode) || account.IsPoolModeRetryableStatus(resp.StatusCode) {
			upstreamMsg := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(respBody)))
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
				ProxyID:            opsUpstreamProxyID(account),
				ProxyName:          opsUpstreamProxyName(account),
				Platform:           account.Platform,
				AccountID:          account.ID,
				AccountName:        account.Name,
				UpstreamStatusCode: resp.StatusCode,
				UpstreamRequestID:  requestID,
				Kind:               "failover",
				Message:            upstreamMsg,
				Detail:             s.upstreamErrorDetail(respBody),
			})
			return nil, &UpstreamFailoverError{
				StatusCode:             resp.StatusCode,
				ResponseBody:           respBody,
				ResponseHeaders:        resp.Header.Clone(),
				RetryableOnSameAccount: account.IsPoolMode() && account.IsPoolModeRetryableStatus(resp.StatusCode),
			}
		}
		return nil, s.writeGeminiNativeUpstreamError(c, account, resp, respBody, requestID, false)
	}

	reasoningEffort := ExtractResponsesReasoningEffortFromBody(forwardBody, mappedModel, originalModel)

	if clientStream {
		streamRes, streamErr := s.handlePoolModeResponsesStreaming(c, resp, startTime, account)
		if streamErr != nil {
			if streamRes != nil && streamRes.usage != nil && streamRes.usage.hasObservedTokens() {
				return &ForwardResult{
					RequestID:                     requestID,
					UpstreamHeaders:               resp.Header,
					Usage:                         *streamRes.usage,
					Model:                         originalModel,
					UpstreamModel:                 mappedModel,
					UpstreamResponseModel:         observedUpstreamResponseModel(c),
					UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
					Stream:                        true,
					Duration:                      time.Since(startTime),
					FirstTokenMs:                  streamRes.firstTokenMs,
					ReasoningEffort:               reasoningEffort,
					ClientDisconnect:              streamRes.clientDisconnect,
				}, streamErr
			}
			return nil, streamErr
		}
		return &ForwardResult{
			RequestID:                     requestID,
			UpstreamHeaders:               resp.Header,
			Usage:                         *streamRes.usage,
			Model:                         originalModel,
			UpstreamModel:                 mappedModel,
			UpstreamResponseModel:         observedUpstreamResponseModel(c),
			UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
			Stream:                        true,
			Duration:                      time.Since(startTime),
			FirstTokenMs:                  streamRes.firstTokenMs,
			ReasoningEffort:               reasoningEffort,
			ClientDisconnect:              streamRes.clientDisconnect,
		}, nil
	}

	respBody, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		return nil, err
	}

	observer := upstreamResponseModelObserverFromContext(c)
	if observer == nil {
		observer = beginUpstreamResponseModelObservation(c)
	}
	observer.ObserveOpenAI(respBody, strings.TrimSpace(gjson.GetBytes(respBody, "type").String()))

	var openAIUsage OpenAIUsage
	if parsedUsage, ok := extractOpenAIUsageFromJSONBytes(respBody); ok {
		openAIUsage = parsedUsage
	}
	claudeUsage := openAIUsageToClaudeUsage(openAIUsage)

	if s.responseHeaderFilter != nil {
		responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	}
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/json"
	}
	c.Data(resp.StatusCode, contentType, respBody)

	return &ForwardResult{
		RequestID:                     requestID,
		UpstreamHeaders:               resp.Header,
		Usage:                         claudeUsage,
		Model:                         originalModel,
		UpstreamModel:                 mappedModel,
		UpstreamResponseModel:         observedUpstreamResponseModel(c),
		UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
		Stream:                        false,
		Duration:                      time.Since(startTime),
		ReasoningEffort:               reasoningEffort,
	}, nil
}

func (s *GeminiMessagesCompatService) handlePoolModeResponsesStreaming(
	c *gin.Context,
	resp *http.Response,
	startTime time.Time,
	account *Account,
) (*geminiNativeStreamResult, error) {
	if s.responseHeaderFilter != nil {
		responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	}

	c.Status(resp.StatusCode)
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "text/event-stream; charset=utf-8"
	}
	c.Header("Content-Type", contentType)

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return nil, errors.New("streaming not supported")
	}

	observer := upstreamResponseModelObserverFromContext(c)
	if observer == nil {
		observer = beginUpstreamResponseModelObservation(c)
	}

	reader := newBoundedSSELineReader(resp.Body, s.cfg)
	var openAIUsage OpenAIUsage
	var firstTokenMs *int
	pendingEventType := ""
	clientDisconnect := false
	finished := false

	writeRawLine := func(line string) {
		if clientDisconnect {
			return
		}
		if _, wErr := io.WriteString(c.Writer, line); wErr != nil {
			clientDisconnect = true
			return
		}
		flusher.Flush()
	}

	for {
		line, err := reader.ReadLineString()
		if len(line) > 0 && (err == nil || errors.Is(err, io.EOF)) {
			trimmed := strings.TrimRight(line, "\r\n")
			commentCandidate := strings.TrimLeft(trimmed, " \t")
			switch {
			case trimmed == "":
				pendingEventType = ""
				writeRawLine(line)

			case strings.HasPrefix(commentCandidate, ":"):
				writeRawLine(line)

			case strings.HasPrefix(trimmed, "event:"):
				pendingEventType = strings.TrimSpace(strings.TrimPrefix(trimmed, "event:"))
				writeRawLine(line)

			case strings.HasPrefix(trimmed, "data:"):
				payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
				if payload != "" && payload != "[DONE]" {
					dataBytes := []byte(payload)
					eventType := effectiveOpenAISSEEventType(dataBytes, pendingEventType)
					observer.ObserveOpenAI(dataBytes, eventType)

					if firstTokenMs == nil && openAIStreamDataStartsSemanticTTFT(payload, eventType) {
						ms := int(time.Since(startTime).Milliseconds())
						firstTokenMs = &ms
					}

					if eventType == "response.completed" || eventType == "response.done" {
						finished = true
						if parsedUsage, ok := extractOpenAIUsageFromJSONBytes(dataBytes); ok {
							if openAIUsageHasTokens(&parsedUsage) || !openAIUsageHasTokens(&openAIUsage) {
								openAIUsage = parsedUsage
							}
						}
					} else if bytes.Contains(dataBytes, []byte(`"usage"`)) {
						if parsedUsage, ok := extractOpenAIUsageFromJSONBytes(dataBytes); ok {
							mergeOpenAIUsageNonZero(&openAIUsage, parsedUsage)
						}
					}
				} else if payload == "[DONE]" {
					finished = true
				}
				writeRawLine(line)

			default:
				writeRawLine(line)
			}
		}

		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			claudeUsage := openAIUsageToClaudeUsage(openAIUsage)
			if (clientDisconnect && claudeUsage.hasObservedTokens()) || geminiStreamAbortedWithBillableOutput(c, err, &claudeUsage) {
				clientDisconnect = true
				logger.LegacyPrintf("service.gemini_messages_compat", "[GeminiResponses] Client disconnected during pool-mode stream (account=%d), billing collected usage: %v", account.ID, err)
				break
			}
			return &geminiNativeStreamResult{
				usage:            &claudeUsage,
				firstTokenMs:     firstTokenMs,
				clientDisconnect: clientDisconnect,
				finished:         finished,
			}, err
		}
	}

	claudeUsage := openAIUsageToClaudeUsage(openAIUsage)
	return &geminiNativeStreamResult{
		usage:            &claudeUsage,
		firstTokenMs:     firstTokenMs,
		clientDisconnect: clientDisconnect,
		finished:         finished,
	}, nil
}

func (s *GeminiMessagesCompatService) forwardResponsesViaGeminiGenerateContent(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	sessionHash string,
) (*ForwardResult, error) {
	beginUpstreamResponseModelObservation(c)
	startTime := time.Now()

	adaptedBody, clientToolMapping, err := adaptResponsesClientToolsForAnthropic(body)
	if err != nil {
		writeResponsesError(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
		return nil, err
	}

	var responsesReq apicompat.ResponsesRequest
	if err := json.Unmarshal(adaptedBody, &responsesReq); err != nil {
		writeResponsesError(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
		return nil, err
	}
	if strings.TrimSpace(responsesReq.Model) == "" {
		writeResponsesError(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return nil, errors.New("model is required")
	}

	originalModel := responsesReq.Model
	clientStream := responsesReq.Stream

	anthropicReq, err := apicompat.ResponsesToAnthropicRequest(&responsesReq)
	if err != nil {
		writeResponsesError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return nil, err
	}
	anthropicReq.Stream = clientStream

	claudeBody, err := json.Marshal(anthropicReq)
	if err != nil {
		return nil, fmt.Errorf("marshal responses compat anthropic request: %w", err)
	}

	mappedModel := originalModel
	if account.Type == AccountTypeAPIKey || account.Type == AccountTypeServiceAccount {
		mappedModel = account.GetMappedModelForReasoningEffort(
			originalModel,
			responsesRequestedReasoningEffortForModelMapping(body),
		)
	}

	geminiReq, err := convertClaudeMessagesToGeminiGenerateContent(claudeBody, mappedModel)
	if err != nil {
		writeResponsesError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return nil, err
	}
	if geminiImageGenerationDenied(c, geminiReq, originalModel, mappedModel) {
		writeResponsesError(c, http.StatusBadRequest, "invalid_request_error", ImageGenerationPermissionMessage())
		return nil, errors.New(ImageGenerationPermissionMessage())
	}
	geminiReq = ensureGeminiFunctionCallThoughtSignatures(geminiReq)
	geminiReq = applyGeminiCompatThinkingConfig(geminiReq, claudeBody, mappedModel, clientStream)
	if textFormat := gjson.GetBytes(adaptedBody, "text.format"); textFormat.Exists() && textFormat.IsObject() {
		rf, rfErr := json.Marshal(map[string]json.RawMessage{"type": json.RawMessage(textFormat.Get("type").Raw), "json_schema": json.RawMessage(textFormat.Raw)})
		if rfErr == nil {
			geminiReq = applyGeminiChatResponseFormat(geminiReq, rf, mappedModel)
		}
	}

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	useUpstreamStream := clientStream
	if account.Type == AccountTypeOAuth && !clientStream && strings.TrimSpace(account.GetCredential("project_id")) != "" {
		useUpstreamStream = true
	}

	fallbackSeed := strings.TrimSpace(sessionHash)
	if fallbackSeed == "" && account.Type == AccountTypeAPIKey && account.IsPoolMode() {
		fallbackSeed = resolveGeminiPoolFallbackSessionHash(ctx, c, "responses", originalModel, body, nil)
	}

	buildReq, requestIDHeader := s.buildGeminiChatCompletionsUpstreamRequestFuncWithSession(
		c,
		account,
		mappedModel,
		geminiReq,
		clientStream,
		useUpstreamStream,
		fallbackSeed,
	)

	var resp *http.Response
	var checkedPolicy *ErrorPolicyResult
	maxAttempts := s.geminiMaxAttemptsPerAccount()
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		checkedPolicy = nil
		upstreamReq, idHeader, reqErr := buildReq(ctx)
		if reqErr != nil {
			if errors.Is(reqErr, context.Canceled) || errors.Is(reqErr, context.DeadlineExceeded) {
				return nil, reqErr
			}
			if failoverErr := s.handleVertexServiceAccountNotFound(ctx, c, account, reqErr); failoverErr != nil {
				return nil, failoverErr
			}
			writeResponsesError(c, http.StatusBadGateway, "upstream_error", reqErr.Error())
			return nil, reqErr
		}
		requestIDHeader = idHeader

		resp, err = s.doUpstreamWithProfile(upstreamReq, proxyURL, account.ID, account.Concurrency, HTTPUpstreamProfileGemini)
		if err != nil {
			return nil, s.handleUpstreamTransportError(ctx, c, account, err)
		}

		checked, rebuilt := s.checkErrorPolicyInLoop(ctx, account, resp, mappedModel)
		resp = rebuilt
		checkedPolicy = checked
		if checked != nil && *checked != ErrorPolicyNone {
			break
		}

		if resp.StatusCode >= http.StatusBadRequest && s.shouldRetryGeminiUpstreamError(account, resp.StatusCode) {
			respBody := s.readUpstreamErrorBody(resp)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusForbidden && isGeminiInsufficientScope(resp.Header, respBody) {
				resp = &http.Response{
					StatusCode: resp.StatusCode,
					Header:     resp.Header.Clone(),
					Body:       io.NopCloser(bytes.NewReader(respBody)),
				}
				break
			}
			if resp.StatusCode == http.StatusTooManyRequests {
				s.handleGeminiUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody)
			}
			if attempt < maxAttempts {
				upstreamReqID := resp.Header.Get(requestIDHeader)
				if upstreamReqID == "" {
					upstreamReqID = resp.Header.Get("x-goog-request-id")
				}
				upstreamMsg := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(respBody)))
				appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
					ProxyID:            opsUpstreamProxyID(account),
					ProxyName:          opsUpstreamProxyName(account),
					Platform:           account.Platform,
					AccountID:          account.ID,
					AccountName:        account.Name,
					UpstreamStatusCode: resp.StatusCode,
					UpstreamRequestID:  upstreamReqID,
					Kind:               "retry",
					Message:            upstreamMsg,
				})
				sleepGeminiBackoff(attempt)
				continue
			}
			resp = &http.Response{
				StatusCode: resp.StatusCode,
				Header:     resp.Header.Clone(),
				Body:       io.NopCloser(bytes.NewReader(respBody)),
			}
			break
		}
		break
	}
	defer func() { _ = resp.Body.Close() }()

	requestID := resp.Header.Get(requestIDHeader)
	if requestID == "" {
		requestID = resp.Header.Get("x-goog-request-id")
	}
	if requestID != "" {
		c.Header("x-request-id", requestID)
	}

	isOAuth := account.Type == AccountTypeOAuth
	if resp.StatusCode >= http.StatusBadRequest {
		respBody := s.readUpstreamErrorBody(resp)
		policy := ErrorPolicyNone
		if s.rateLimitService != nil {
			policy = s.finalErrorPolicy(ctx, account, resp.StatusCode, respBody, mappedModel, checkedPolicy)
		}
		if policy == ErrorPolicyNone || policy == ErrorPolicyMatched {
			s.handleGeminiUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody)
		}
		evBody := unwrapIfNeeded(isOAuth, respBody)

		if s.shouldFailoverGeminiUpstreamError(resp.StatusCode) {
			upstreamMsg := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(evBody)))
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
				ProxyID:            opsUpstreamProxyID(account),
				ProxyName:          opsUpstreamProxyName(account),
				Platform:           account.Platform,
				AccountID:          account.ID,
				AccountName:        account.Name,
				UpstreamStatusCode: resp.StatusCode,
				UpstreamRequestID:  requestID,
				Kind:               "failover",
				Message:            upstreamMsg,
			})
			return nil, &UpstreamFailoverError{
				StatusCode:             resp.StatusCode,
				ResponseBody:           evBody,
				ResponseHeaders:        resp.Header.Clone(),
				RetryableOnSameAccount: account.IsPoolMode() && account.IsPoolModeRetryableStatus(resp.StatusCode),
			}
		}

		if policy == ErrorPolicySkipped && account.IsCustomErrorCodesEnabled() {
			return nil, s.writeGeminiCustomCodeSkippedError(c, account, resp.StatusCode, requestID, evBody, func() {
				writeResponsesError(c, http.StatusInternalServerError, "server_error", geminiCustomCodeSkippedClientMessage)
			})
		}
		return nil, s.writeGeminiResponsesMappedError(c, account, resp.StatusCode, requestID, evBody)
	}

	reasoningEffort := ExtractResponsesReasoningEffortFromBody(body, mappedModel, originalModel)

	var usage *ClaudeUsage
	var firstTokenMs *int
	clientDisconnect := false
	if clientStream {
		streamRes, streamErr := s.handleResponsesStreamingResponseFromGemini(c, resp, startTime, originalModel, isOAuth, clientToolMapping)
		if streamErr != nil {
			if streamRes != nil && streamRes.usage != nil && streamRes.usage.hasObservedTokens() {
				return &ForwardResult{
					RequestID:                     requestID,
					UpstreamHeaders:               resp.Header,
					Usage:                         *streamRes.usage,
					Model:                         originalModel,
					UpstreamModel:                 mappedModel,
					UpstreamResponseModel:         observedUpstreamResponseModel(c),
					UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
					Stream:                        true,
					Duration:                      time.Since(startTime),
					FirstTokenMs:                  streamRes.firstTokenMs,
					ReasoningEffort:               reasoningEffort,
					ClientDisconnect:              streamRes.clientDisconnect,
					UpstreamPriceMultiplier:       VertexUpstreamPriceMultiplier(account, mappedModel, ""),
				}, streamErr
			}
			return nil, streamErr
		}
		usage = streamRes.usage
		firstTokenMs = streamRes.firstTokenMs
		clientDisconnect = streamRes.clientDisconnect
	} else if useUpstreamStream {
		collected, usageObj, collectErr := collectGeminiSSE(s.cfg, resp.Body, isOAuth)
		if collectErr != nil {
			writeResponsesError(c, http.StatusBadGateway, "upstream_error", "Failed to read upstream stream")
			return nil, collectErr
		}
		collectedBytes, _ := json.Marshal(collected)
		responsesPayload, usageObj2, convErr := geminiResponseToResponsesBytes(collected, originalModel, collectedBytes, usageObj, clientToolMapping)
		if convErr != nil {
			writeResponsesError(c, http.StatusBadGateway, "upstream_error", "Failed to parse upstream response")
			return nil, convErr
		}
		if s.responseHeaderFilter != nil {
			responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
		}
		c.Writer.Header().Set("Content-Type", "application/json; charset=utf-8")
		c.Data(http.StatusOK, "application/json; charset=utf-8", responsesPayload)
		usage = usageObj2
	} else {
		usageResp, nonStreamErr := s.handleResponsesNonStreamingResponseFromGemini(c, resp, originalModel, isOAuth, clientToolMapping)
		if nonStreamErr != nil {
			return nil, nonStreamErr
		}
		usage = usageResp
	}

	if usage == nil {
		usage = &ClaudeUsage{}
	}

	return &ForwardResult{
		RequestID:                     requestID,
		UpstreamHeaders:               resp.Header,
		Usage:                         *usage,
		Model:                         originalModel,
		UpstreamModel:                 mappedModel,
		UpstreamResponseModel:         observedUpstreamResponseModel(c),
		UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
		Stream:                        clientStream,
		Duration:                      time.Since(startTime),
		FirstTokenMs:                  firstTokenMs,
		ReasoningEffort:               reasoningEffort,
		ClientDisconnect:              clientDisconnect,
		UpstreamPriceMultiplier:       VertexUpstreamPriceMultiplier(account, mappedModel, ""),
	}, nil
}

func geminiResponseToResponsesBytes(
	geminiResp map[string]any,
	originalModel string,
	rawData []byte,
	usageOverride *ClaudeUsage,
	clientToolMapping apicompat.ResponsesClientToolMapping,
) ([]byte, *ClaudeUsage, error) {
	claudeRespMap, usage := convertGeminiToClaudeMessage(geminiResp, originalModel, rawData, true)
	if usageOverride != nil && (usageOverride.InputTokens > 0 || usageOverride.OutputTokens > 0 || usageOverride.CacheReadInputTokens > 0) {
		usage = usageOverride
		if usageMap, ok := claudeRespMap["usage"].(map[string]any); ok {
			usageMap["input_tokens"] = usage.InputTokens
			usageMap["output_tokens"] = usage.OutputTokens
			usageMap["cache_read_input_tokens"] = usage.CacheReadInputTokens
		}
	}

	claudeBytes, err := json.Marshal(claudeRespMap)
	if err != nil {
		return nil, nil, err
	}
	var anthropicResp apicompat.AnthropicResponse
	if err := json.Unmarshal(claudeBytes, &anthropicResp); err != nil {
		return nil, nil, err
	}
	responsesResp := apicompat.AnthropicToResponsesResponse(&anthropicResp)
	payload, err := json.Marshal(responsesResp)
	if err != nil {
		return nil, nil, err
	}
	restored, _, restoreErr := apicompat.RestoreResponsesClientToolPayload(payload, clientToolMapping)
	if restoreErr != nil {
		return nil, nil, restoreErr
	}
	return restored, usage, nil
}

func (s *GeminiMessagesCompatService) handleResponsesNonStreamingResponseFromGemini(
	c *gin.Context,
	resp *http.Response,
	originalModel string,
	isOAuth bool,
	clientToolMapping apicompat.ResponsesClientToolMapping,
) (*ClaudeUsage, error) {
	respBody, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		return nil, err
	}
	if isOAuth {
		if unwrappedBody, uwErr := unwrapGeminiResponse(respBody); uwErr == nil {
			respBody = unwrappedBody
		}
	}
	observer := upstreamResponseModelObserverFromContext(c)
	if observer == nil {
		observer = beginUpstreamResponseModelObservation(c)
	}
	observer.ObserveGemini(respBody)

	var geminiResp map[string]any
	if err := json.Unmarshal(respBody, &geminiResp); err != nil {
		writeResponsesError(c, http.StatusBadGateway, "upstream_error", "Failed to parse upstream response")
		return nil, err
	}

	payload, usage, err := geminiResponseToResponsesBytes(geminiResp, originalModel, respBody, nil, clientToolMapping)
	if err != nil {
		writeResponsesError(c, http.StatusBadGateway, "upstream_error", "Failed to parse upstream response")
		return nil, err
	}

	if s.responseHeaderFilter != nil {
		responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	}
	c.Data(http.StatusOK, "application/json", payload)
	return usage, nil
}

func (s *GeminiMessagesCompatService) handleResponsesStreamingResponseFromGemini(
	c *gin.Context,
	resp *http.Response,
	startTime time.Time,
	originalModel string,
	isOAuth bool,
	clientToolMapping apicompat.ResponsesClientToolMapping,
) (*geminiStreamResult, error) {
	if s.responseHeaderFilter != nil {
		responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	}
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return nil, errors.New("streaming not supported")
	}

	observer := upstreamResponseModelObserverFromContext(c)
	if observer == nil {
		observer = beginUpstreamResponseModelObservation(c)
	}

	anthState := apicompat.NewAnthropicEventToResponsesState()
	anthState.Model = originalModel
	clientToolRestorer := apicompat.NewResponsesClientToolStreamRestorer(clientToolMapping)

	var usage ClaudeUsage
	var firstTokenMs *int
	firstChunk := true
	finishReason := ""
	clientDisconnect := false
	streamResult := func() *geminiStreamResult {
		return &geminiStreamResult{usage: &usage, firstTokenMs: firstTokenMs, clientDisconnect: clientDisconnect, finished: finishReason != ""}
	}

	writeResponseEvent := func(resEvt apicompat.ResponsesStreamEvent) bool {
		raw, mErr := json.Marshal(resEvt)
		if mErr != nil {
			return false
		}
		payloads, _, rErr := clientToolRestorer.RestoreEvent(raw)
		if rErr != nil {
			return false
		}
		for _, restored := range payloads {
			eventType := gjson.GetBytes(restored, "type").String()
			if _, wErr := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", eventType, restored); wErr != nil {
				clientDisconnect = true
				return true
			}
		}
		return false
	}

	emitAnthropicEvent := func(evt *apicompat.AnthropicStreamEvent) bool {
		for _, resEvt := range apicompat.AnthropicEventToResponsesEvents(evt, anthState) {
			if writeResponseEvent(resEvt) {
				return true
			}
		}
		flusher.Flush()
		return false
	}

	messageID := generateAnthropicMsgID()
	if emitAnthropicEvent(&apicompat.AnthropicStreamEvent{
		Type: "message_start",
		Message: &apicompat.AnthropicResponse{
			ID:         messageID,
			Type:       "message",
			Role:       "assistant",
			Model:      originalModel,
			Content:    []apicompat.AnthropicContentBlock{},
			StopReason: nil,
			Usage:      apicompat.AnthropicUsage{},
		},
	}) {
		return streamResult(), nil
	}

	sawToolUse := false
	nextBlockIndex := 0
	openBlockIndex := -1
	openBlockType := ""
	var seenText geminiTextDelta
	var seenThought geminiTextDelta
	openToolIndex := -1
	openToolName := ""
	var toolBoundary geminiToolCallBoundary
	var seenToolJSON geminiTextDelta

	closeOpenBlock := func() bool {
		if openBlockIndex < 0 {
			return false
		}
		disconnected := emitAnthropicEvent(&apicompat.AnthropicStreamEvent{Type: "content_block_stop"})
		openBlockIndex = -1
		openBlockType = ""
		return disconnected
	}
	closeOpenTool := func() bool {
		if openToolIndex < 0 {
			return false
		}
		disconnected := emitAnthropicEvent(&apicompat.AnthropicStreamEvent{Type: "content_block_stop"})
		openToolIndex = -1
		openToolName = ""
		seenToolJSON.reset()
		toolBoundary = geminiToolCallBoundary{}
		return disconnected
	}

	reader := newBoundedSSELineReader(resp.Body, s.cfg)
	for {
		line, err := reader.ReadLineString()
		if len(line) > 0 {
			trimmed := strings.TrimRight(line, "\r\n")
			if strings.HasPrefix(trimmed, "data:") {
				payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
				if payload != "" && payload != "[DONE]" {
					rawBytes := []byte(payload)
					if isOAuth {
						if innerBytes, uwErr := unwrapGeminiResponse(rawBytes); uwErr == nil {
							rawBytes = innerBytes
						}
					}
					observer.ObserveGemini(rawBytes)

					var geminiResp map[string]any
					if uErr := json.Unmarshal(rawBytes, &geminiResp); uErr == nil {
						if firstChunk {
							firstChunk = false
							ms := int(time.Since(startTime).Milliseconds())
							firstTokenMs = &ms
						}
						if fr := extractGeminiFinishReason(geminiResp); fr != "" {
							finishReason = fr
						}
						if u := extractGeminiUsage(rawBytes); u != nil {
							usage = *u
						}

						for _, part := range extractGeminiParts(geminiResp) {
							if text, ok := part["text"].(string); ok && isGeminiThoughtPart(part) {
								delta := seenThought.next(text)
								if delta == "" {
									continue
								}
								if openToolIndex >= 0 {
									if closeOpenTool() {
										return streamResult(), nil
									}
								}
								if openBlockType != "thinking" {
									if closeOpenBlock() {
										return streamResult(), nil
									}
									idx := nextBlockIndex
									nextBlockIndex++
									openBlockIndex = idx
									openBlockType = "thinking"
									if emitAnthropicEvent(&apicompat.AnthropicStreamEvent{
										Type:         "content_block_start",
										Index:        &idx,
										ContentBlock: &apicompat.AnthropicContentBlock{Type: "thinking"},
									}) {
										return streamResult(), nil
									}
								}
								if emitAnthropicEvent(&apicompat.AnthropicStreamEvent{
									Type:  "content_block_delta",
									Delta: &apicompat.AnthropicDelta{Type: "thinking_delta", Thinking: delta},
								}) {
									return streamResult(), nil
								}
								continue
							}
							if text, ok := part["text"].(string); ok && text != "" {
								if openToolIndex >= 0 {
									if closeOpenTool() {
										return streamResult(), nil
									}
								}
								delta := seenText.next(text)
								if delta == "" {
									continue
								}
								if openBlockType != "text" {
									if closeOpenBlock() {
										return streamResult(), nil
									}
									idx := nextBlockIndex
									nextBlockIndex++
									openBlockIndex = idx
									openBlockType = "text"
									if emitAnthropicEvent(&apicompat.AnthropicStreamEvent{
										Type:         "content_block_start",
										Index:        &idx,
										ContentBlock: &apicompat.AnthropicContentBlock{Type: "text", Text: ""},
									}) {
										return streamResult(), nil
									}
								}
								if emitAnthropicEvent(&apicompat.AnthropicStreamEvent{
									Type:  "content_block_delta",
									Delta: &apicompat.AnthropicDelta{Type: "text_delta", Text: delta},
								}) {
									return streamResult(), nil
								}
								continue
							}

							if fc, ok := part["functionCall"].(map[string]any); ok && fc != nil {
								name, _ := fc["name"].(string)
								if strings.TrimSpace(name) == "" {
									name = "tool"
								}
								if closeOpenBlock() {
									return streamResult(), nil
								}
								argsJSONText := geminiToolCallArgsJSON(fc["args"])
								if openToolIndex >= 0 && toolBoundary.startsNewBlock(openToolName, seenToolJSON.seen.String(), argsJSONText, fc) {
									if closeOpenTool() {
										return streamResult(), nil
									}
								}
								if openToolIndex < 0 {
									idx := nextBlockIndex
									nextBlockIndex++
									openToolIndex = idx
									openToolName = name
									sawToolUse = true
									if emitAnthropicEvent(&apicompat.AnthropicStreamEvent{
										Type:  "content_block_start",
										Index: &idx,
										ContentBlock: &apicompat.AnthropicContentBlock{
											Type:  "tool_use",
											ID:    "toolu_" + randomHex(8),
											Name:  name,
											Input: json.RawMessage(`{}`),
										},
									}) {
										return streamResult(), nil
									}
								}

								delta := seenToolJSON.next(argsJSONText)
								toolBoundary.observe(fc)
								if delta != "" {
									if emitAnthropicEvent(&apicompat.AnthropicStreamEvent{
										Type:  "content_block_delta",
										Delta: &apicompat.AnthropicDelta{Type: "input_json_delta", PartialJSON: delta},
									}) {
										return streamResult(), nil
									}
								}
							}
						}
					}
				}
			}
		}

		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if geminiStreamAbortedWithBillableOutput(c, err, &usage) {
				clientDisconnect = true
				return streamResult(), nil
			}
			return streamResult(), fmt.Errorf("stream read error: %w", err)
		}
	}

	if closeOpenBlock() {
		return streamResult(), nil
	}
	if closeOpenTool() {
		return streamResult(), nil
	}

	stopReason := mapGeminiFinishReasonToClaudeStopReason(finishReason)
	if sawToolUse {
		stopReason = "tool_use"
	}
	anthState.InputTokens = usage.InputTokens
	anthState.CacheReadInputTokens = usage.CacheReadInputTokens
	if emitAnthropicEvent(&apicompat.AnthropicStreamEvent{
		Type:  "message_delta",
		Delta: &apicompat.AnthropicDelta{Type: "message_delta", StopReason: stopReason},
		Usage: &apicompat.AnthropicUsage{
			InputTokens:          usage.InputTokens,
			OutputTokens:         usage.OutputTokens,
			CacheReadInputTokens: usage.CacheReadInputTokens,
		},
	}) {
		return streamResult(), nil
	}
	if emitAnthropicEvent(&apicompat.AnthropicStreamEvent{Type: "message_stop"}) {
		return streamResult(), nil
	}

	for _, resEvt := range apicompat.FinalizeAnthropicResponsesStream(anthState) {
		if writeResponseEvent(resEvt) {
			return streamResult(), nil
		}
	}
	flusher.Flush()

	return streamResult(), nil
}

func (s *GeminiMessagesCompatService) writeGeminiResponsesMappedError(
	c *gin.Context,
	account *Account,
	upstreamStatus int,
	upstreamRequestID string,
	body []byte,
) error {
	upstreamMsg := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(body)))
	setOpsUpstreamError(c, upstreamStatus, upstreamMsg, "")
	if account != nil {
		appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
			ProxyID:            opsUpstreamProxyID(account),
			ProxyName:          opsUpstreamProxyName(account),
			Platform:           account.Platform,
			AccountID:          account.ID,
			AccountName:        account.Name,
			UpstreamStatusCode: upstreamStatus,
			UpstreamRequestID:  upstreamRequestID,
			Kind:               "http_error",
			Message:            upstreamMsg,
		})
	}

	if status, errCode, errMsg, matched := applyErrorPassthroughRule(
		c,
		PlatformGemini,
		upstreamStatus,
		body,
		http.StatusBadGateway,
		"upstream_error",
		"Upstream request failed",
	); matched {
		writeResponsesError(c, status, errCode, errMsg)
		return fmt.Errorf("%s", errMsg)
	}

	statusCode := http.StatusBadGateway
	errCode := "upstream_error"
	errMsg := "Upstream request failed"
	if mapped := mapGeminiErrorBodyToClaudeError(body); mapped != nil {
		if mapped.Type != "" {
			errCode = mapped.Type
		}
		if mapped.Message != "" {
			errMsg = mapped.Message
		}
		if mapped.StatusCode > 0 {
			statusCode = mapped.StatusCode
		}
	}

	switch upstreamStatus {
	case http.StatusBadRequest:
		if statusCode == http.StatusBadGateway {
			statusCode = http.StatusBadRequest
		}
		if errCode == "upstream_error" {
			errCode = "invalid_request_error"
		}
		if errMsg == "Upstream request failed" {
			if upstreamMsg != "" {
				errMsg = upstreamMsg
			} else {
				errMsg = "Invalid request"
			}
		}
	case http.StatusNotFound:
		statusCode = http.StatusNotFound
		if errCode == "upstream_error" {
			errCode = "not_found_error"
		}
		if errMsg == "Upstream request failed" {
			errMsg = "Resource not found"
		}
	case http.StatusTooManyRequests:
		statusCode = http.StatusTooManyRequests
		if errCode == "upstream_error" {
			errCode = "rate_limit_error"
		}
		if errMsg == "Upstream request failed" {
			errMsg = "Upstream rate limit exceeded, please retry later"
		}
	case 529:
		statusCode = http.StatusServiceUnavailable
		if errCode == "upstream_error" {
			errCode = "overloaded_error"
		}
		if errMsg == "Upstream request failed" {
			errMsg = "Upstream service overloaded, please retry later"
		}
	}

	if upstreamMsg != "" && errMsg == "Upstream request failed" {
		errMsg = upstreamMsg
	}
	writeResponsesError(c, statusCode, errCode, errMsg)
	return fmt.Errorf("%s", errMsg)
}
