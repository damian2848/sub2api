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

	if stable := GenerateGeminiCompatSessionHash(getAPIKeyIDFromContext(c), model, protocol, body, parsedReq); stable != "" {
		return stable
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

type geminiOpenAIProtocol int

const (
	geminiOpenAIProtocolChatCompletions geminiOpenAIProtocol = iota
	geminiOpenAIProtocolResponses
)

type geminiOpenAIForwardOptions struct {
	protocol           geminiOpenAIProtocol
	responseFormat     json.RawMessage
	includeUsage       bool
	clientToolMapping  apicompat.ResponsesClientToolMapping
	storeResponseState bool
	resolvedInputItems []json.RawMessage
}

// ForwardAsResponses serves OpenAI Responses API clients through Gemini accounts:
//   - Pool-mode APIKey accounts (e.g. antigravity-manager, geminiweb2api) natively support
//     POST /v1/responses and X-Session-ID affinity: forward directly without Anthropic/Gemini
//     double conversion.
//   - Non-pool Gemini accounts (/v1beta generateContent / streamGenerateContent, Code Assist
//     OAuth, or Vertex AI): convert via apicompat and, when store is enabled (default true),
//     cache conversation state by response ID so subsequent turns with previous_response_id
//     replay history against stateless Gemini upstreams.
func (s *GeminiMessagesCompatService) ForwardAsResponses(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
) (*ForwardResult, error) {
	if account == nil {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadGateway, "upstream_error", "upstream_error", "", "Gemini account is not available")
	}

	startTime := time.Now()

	normalizedBody, normalized, err := normalizeOpenAIResponsesLegacyIngressWithConfig(s.cfg, body)
	if err != nil {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "", err.Error())
	}
	if normalized {
		body = normalizedBody
	}

	if account.Type == AccountTypeAPIKey && account.IsPoolMode() {
		return s.forwardResponsesPoolModePassthrough(ctx, c, account, body, startTime)
	}

	resolvedBody, resolvedInputItems, shouldStore, prevID, err := s.resolveGeminiResponsesPreviousHistory(ctx, c, body)
	if err != nil {
		if errors.Is(err, ErrGeminiResponsesStateNotFound) {
			return nil, s.writeGeminiResponsesError(
				c,
				http.StatusBadRequest,
				"invalid_request_error",
				"previous_response_not_found",
				"previous_response_id",
				fmt.Sprintf("Previous response with id %q not found.", prevID),
			)
		}
		if prevID != "" {
			return nil, s.writeGeminiResponsesError(c, http.StatusServiceUnavailable, "api_error", "server_error", "", "Failed to load previous response state")
		}
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "", err.Error())
	}

	adaptedBody, clientToolMapping, err := adaptResponsesClientToolsForAnthropic(resolvedBody)
	if err != nil {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "", err.Error())
	}

	var responsesReq apicompat.ResponsesRequest
	if err := json.Unmarshal(adaptedBody, &responsesReq); err != nil {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "", "Failed to parse request body")
	}
	if strings.TrimSpace(responsesReq.Model) == "" {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "model", "model is required")
	}

	originalModel := responsesReq.Model
	clientStream := responsesReq.Stream

	anthropicReq, err := apicompat.ResponsesToAnthropicRequest(&responsesReq)
	if err != nil {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "", err.Error())
	}
	anthropicReq.Stream = clientStream

	claudeBody, err := json.Marshal(anthropicReq)
	if err != nil {
		return nil, fmt.Errorf("marshal responses compat request: %w", err)
	}

	var responseFormat json.RawMessage
	if responsesReq.Text != nil && len(responsesReq.Text.Format) > 0 {
		responseFormat = responsesReq.Text.Format
	}

	requestedEffort := responsesRequestedReasoningEffortForModelMapping(body)
	return s.forwardClaudeBodyAsOpenAI(ctx, c, account, claudeBody, originalModel, requestedEffort, clientStream, startTime, geminiOpenAIForwardOptions{
		protocol:           geminiOpenAIProtocolResponses,
		responseFormat:     responseFormat,
		clientToolMapping:  clientToolMapping,
		storeResponseState: shouldStore,
		resolvedInputItems: resolvedInputItems,
	})
}

func (s *GeminiMessagesCompatService) forwardResponsesPoolModePassthrough(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	startTime time.Time,
) (*ForwardResult, error) {
	beginUpstreamResponseModelObservation(c)

	originalModel := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	if originalModel == "" {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "model", "model is required")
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
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "", ImageGenerationPermissionMessage())
	}

	forwardBody := body
	if mappedModel != originalModel {
		patched, err := sjson.SetBytes(forwardBody, "model", mappedModel)
		if err != nil {
			return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "", "Failed to rewrite request model")
		}
		forwardBody = patched
	}

	fallbackSeed := resolveGeminiPoolFallbackSessionHash(ctx, c, "responses", originalModel, forwardBody, nil)

	apiKey := strings.TrimSpace(account.GetCredential("api_key"))
	if apiKey == "" {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadGateway, "upstream_error", "upstream_error", "", "gemini api_key not configured")
	}

	baseURL := account.GetGeminiBaseURL(geminicli.AIStudioBaseURL)
	normalizedBaseURL, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadGateway, "upstream_error", "upstream_error", "", err.Error())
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
		return nil, s.writeGeminiResponsesError(c, http.StatusBadGateway, "upstream_error", "upstream_error", "", err.Error())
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
					_ = s.writeGeminiResponsesError(c, http.StatusInternalServerError, "server_error", "server_error", "", geminiCustomCodeSkippedClientMessage)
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
	var terminal geminiPoolTerminal
	clientDisconnect := false

	writeFrame := func(frame string) {
		if clientDisconnect {
			return
		}
		if _, wErr := io.WriteString(c.Writer, frame); wErr != nil {
			clientDisconnect = true
			return
		}
		flusher.Flush()
	}

	// Classify each bounded event before forwarding it. Sending the event: line
	// first could otherwise label a replacement failure as a successful turn.
	var streamErr error
	for {
		frame, raw, err := readGeminiPoolFrame(reader)
		if err != nil {
			if errors.Is(err, io.EOF) {
				terminal.reason = "missing_terminal"
				break
			}
			claudeUsage := openAIUsageToClaudeUsage(openAIUsage)
			if (clientDisconnect && claudeUsage.hasObservedTokens()) || geminiStreamAbortedWithBillableOutput(c, err, &claudeUsage) {
				clientDisconnect = true
				break
			}
			terminal.reason, streamErr = "read_error", err
			break
		}
		if frame.Data == "" {
			// A 200 carrying plain JSON/HTML is not a keepalive. Never mix a
			// raw error body or an empty terminal header into downstream SSE.
			trimmed := strings.TrimSpace(raw)
			if isOpenAICompatResponsesTerminalEvent(frame.EventType) || strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "<") {
				terminal.reason = "invalid_event"
				break
			}
			writeFrame(raw)
			continue
		}
		if frame.Data == "[DONE]" {
			// This is a transport sentinel, not a Responses lifecycle event.
			terminal.reason = "missing_terminal"
			break
		}
		data := []byte(frame.Data)
		if !gjson.ValidBytes(data) || !gjson.ParseBytes(data).IsObject() {
			terminal.reason = "invalid_event"
			break
		}
		event := effectiveOpenAISSEEventType(data, frame.EventType)
		observer.ObserveOpenAI(data, event)
		if firstTokenMs == nil && openAIStreamDataStartsSemanticTTFT(frame.Data, event) {
			ms := int(time.Since(startTime).Milliseconds())
			firstTokenMs = &ms
		}
		if bytes.Contains(data, []byte(`"usage"`)) {
			if parsed, ok := extractOpenAIUsageFromJSONBytes(data); ok {
				if event == "response.completed" || event == "response.done" {
					if openAIUsageHasTokens(&parsed) || !openAIUsageHasTokens(&openAIUsage) {
						openAIUsage = parsed
					}
				} else {
					mergeOpenAIUsageNonZero(&openAIUsage, parsed)
				}
			}
		}
		terminal.observe(data, event)
		if terminal.reason != "" && !terminal.finished {
			break
		}
		writeFrame(raw)
		if terminal.finished {
			// Preserve an optional buffered trailer, but never block waiting for
			// another frame after the first terminal or emit a second terminal.
			if trailer := geminiPoolDoneTrailer(reader); trailer != "" {
				writeFrame(trailer)
			}
			break
		}
	}

	if !terminal.finished && c.Request != nil && c.Request.Context().Err() != nil {
		clientDisconnect = true
	}
	if !clientDisconnect && (!terminal.finished || terminal.failed) {
		MarkResponseCommitted(c)
		message := "Gemini Responses stream failed: " + terminal.reason
		MarkOpsStreamFailure(c, "upstream_error", terminal.reason, message, http.StatusBadGateway)
		if !terminal.finished {
			if !c.Writer.Written() {
				c.Header("Content-Type", "text/event-stream; charset=utf-8")
			}
			writeFrame(terminal.failureSSE(message))
		}
		if streamErr == nil {
			streamErr = errors.New(message)
		}
	}
	failure := ""
	if clientDisconnect {
		failure = "client_disconnect"
	} else if streamErr != nil {
		failure = terminal.reason
	}
	logGeminiTerminal(c, "responses_pool", terminal.reason, terminal.tools(), failure)
	claudeUsage := openAIUsageToClaudeUsage(openAIUsage)
	return &geminiNativeStreamResult{
		usage:            &claudeUsage,
		firstTokenMs:     firstTokenMs,
		clientDisconnect: clientDisconnect,
		finished:         terminal.finished,
	}, streamErr
}

// geminiThinkingTokensDetails carries thoughtsTokenCount into the OpenAI usage
// details. The count is already part of OutputTokens.
func geminiThinkingTokensDetails(usage *ClaudeUsage) *apicompat.AnthropicOutputTokensDetails {
	if usage == nil || !usage.thinkingTokensPresent {
		return nil
	}
	return &apicompat.AnthropicOutputTokensDetails{ThinkingTokens: usage.thinkingTokens}
}

func geminiResponseToResponses(
	geminiResp map[string]any,
	originalModel string,
	rawData []byte,
	usageOverride *ClaudeUsage,
) (*apicompat.ResponsesResponse, *ClaudeUsage, error) {
	claudeRespMap, usage := convertGeminiToClaudeMessage(geminiResp, originalModel, rawData, true)
	if usageOverride != nil && (usageOverride.InputTokens > 0 || usageOverride.OutputTokens > 0 || usageOverride.CacheReadInputTokens > 0) {
		usage = usageOverride
		if usageMap, ok := claudeRespMap["usage"].(map[string]any); ok {
			usageMap["input_tokens"] = usage.InputTokens
			usageMap["output_tokens"] = usage.OutputTokens
			if usage.CacheReadInputTokens > 0 {
				usageMap["cache_read_input_tokens"] = usage.CacheReadInputTokens
			}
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
	anthropicResp.Usage.OutputTokensDetails = geminiThinkingTokensDetails(usage)
	responsesResp := apicompat.AnthropicToResponsesResponse(&anthropicResp)

	if groundingInfo := extractGeminiGroundingMetadata(geminiResp); groundingInfo != nil {
		var fullText strings.Builder
		for _, item := range responsesResp.Output {
			if item.Type != "message" {
				continue
			}
			for _, part := range item.Content {
				if part.Type == "output_text" && !strings.HasPrefix(part.Text, "![image](data:") {
					_, _ = fullText.WriteString(part.Text)
				}
			}
		}
		if annotations := geminiGroundingToResponsesAnnotations(groundingInfo, fullText.String()); len(annotations) > 0 {
			attached := false
			for i := range responsesResp.Output {
				if responsesResp.Output[i].Type != "message" {
					continue
				}
				for j := range responsesResp.Output[i].Content {
					part := &responsesResp.Output[i].Content[j]
					if part.Type == "output_text" && !strings.HasPrefix(part.Text, "![image](data:") {
						part.Annotations = annotations
						attached = true
						break
					}
				}
				if attached {
					break
				}
			}
		}
		if wsItems := geminiGroundingToResponsesWebSearchItems(groundingInfo); len(wsItems) > 0 {
			responsesResp.Output = append(wsItems, responsesResp.Output...)
		}
	}

	return responsesResp, usage, nil
}

func (s *GeminiMessagesCompatService) writeGeminiResponsesJSON(
	ctx context.Context,
	c *gin.Context,
	responsesResp *apicompat.ResponsesResponse,
	opts geminiOpenAIForwardOptions,
) error {
	respBytes, err := json.Marshal(responsesResp)
	if err != nil {
		return s.writeGeminiResponsesError(c, http.StatusBadGateway, "upstream_error", "upstream_error", "", "Failed to marshal response")
	}
	if restored, changed, restoreErr := apicompat.RestoreResponsesClientToolPayload(respBytes, opts.clientToolMapping); restoreErr == nil && changed {
		respBytes = restored
		if opts.storeResponseState {
			var restoredResp apicompat.ResponsesResponse
			if json.Unmarshal(respBytes, &restoredResp) == nil {
				responsesResp = &restoredResp
			}
		}
	}
	if opts.storeResponseState && responsesResp != nil {
		s.saveGeminiResponsesState(ctx, c, responsesResp.ID, opts.resolvedInputItems, responsesResp.Output)
	}
	c.Data(http.StatusOK, "application/json", respBytes)
	return nil
}

func (s *GeminiMessagesCompatService) writeGeminiResponsesError(c *gin.Context, status int, errType, code, param, message string) error {
	MarkResponseCommitted(c)
	errBody := gin.H{
		"type":    errType,
		"message": message,
	}
	if code != "" {
		errBody["code"] = code
	} else if errType != "" {
		errBody["code"] = errType
	}
	if param != "" {
		errBody["param"] = param
	}
	c.JSON(status, gin.H{
		"error": errBody,
	})
	return fmt.Errorf("%s", message)
}
