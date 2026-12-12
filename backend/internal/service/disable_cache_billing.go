package service

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// CacheBillingUsageFormat 指定客户端响应体中 usage 的协议格式，
// 用于在账号×分组开启「禁用缓存计费」时改写返回给客户端的 token 明细。
type CacheBillingUsageFormat uint8

const (
	// CacheBillingFormatAnthropic Anthropic Messages 格式：input_tokens 不含缓存读写，
	// 禁用缓存计费时需将 cache_read / cache_creation 累加回 input_tokens 并移除缓存字段。
	CacheBillingFormatAnthropic CacheBillingUsageFormat = iota + 1
	// CacheBillingFormatOpenAI OpenAI Chat Completions / Responses / Images 格式：
	// prompt_tokens / input_tokens 已含缓存部分，只需移除缓存明细字段（并在异常情况下保底）。
	CacheBillingFormatOpenAI
	// CacheBillingFormatGemini Gemini v1beta 格式：
	// usageMetadata.promptTokenCount 已含 cachedContentTokenCount，只需移除缓存字段（并在异常情况下保底）。
	CacheBillingFormatGemini
)

func effectiveGroupIDFromAPIKey(apiKey *APIKey) *int64 {
	if apiKey == nil {
		return nil
	}
	if apiKey.GroupID != nil && *apiKey.GroupID > 0 {
		return apiKey.GroupID
	}
	if apiKey.Group != nil && apiKey.Group.ID > 0 {
		id := apiKey.Group.ID
		return &id
	}
	return nil
}

// applyDisableCacheBillingToClaudeUsage 将缓存读写 token 合并回普通 input_tokens，
// 并清零全部缓存 token 计数，使后续计费、账号统计成本与使用日志均按普通输入输出处理。
func applyDisableCacheBillingToClaudeUsage(usage *ClaudeUsage) {
	if usage == nil {
		return
	}
	creationTokens := usage.CacheCreationInputTokens
	if creationTokens <= 0 {
		creationTokens = max(usage.CacheCreation5mTokens, 0) + max(usage.CacheCreation1hTokens, 0)
	}
	usage.InputTokens = max(usage.InputTokens, 0) + max(usage.CacheReadInputTokens, 0) + max(creationTokens, 0)
	usage.CacheReadInputTokens = 0
	usage.CacheCreationInputTokens = 0
	usage.CacheCreation5mTokens = 0
	usage.CacheCreation1hTokens = 0
}

// applyDisableCacheBillingToOpenAIUsage 清零 OpenAIUsage 中的缓存读写明细，
// 保留总 InputTokens / ImageInputTokens，使全部输入 token 按普通输入计价与记账。
func applyDisableCacheBillingToOpenAIUsage(usage *OpenAIUsage) {
	if usage == nil {
		return
	}
	creationTokens := usage.CacheCreationInputTokens
	if creationTokens <= 0 {
		creationTokens = max(usage.CacheCreation5mTokens, 0) + max(usage.CacheCreation1hTokens, 0)
	}
	totalCacheInput := max(usage.CacheReadInputTokens, 0) + max(creationTokens, 0)
	if usage.InputTokens < totalCacheInput {
		usage.InputTokens = totalCacheInput
	}
	if usage.ImageInputTokens < usage.ImageCacheReadTokens {
		usage.ImageInputTokens = usage.ImageCacheReadTokens
	}
	usage.CacheReadInputTokens = 0
	usage.ImageCacheReadTokens = 0
	usage.CacheCreationInputTokens = 0
	usage.CacheCreation5mTokens = 0
	usage.CacheCreation1hTokens = 0
	usage.CacheCreation30mInputTokens = 0
	usage.CacheCreation12hInputTokens = 0
}

var (
	cacheMarkerCachedTokens            = []byte("cached_tokens")
	cacheMarkerPromptCacheHit          = []byte("prompt_cache_hit_tokens")
	cacheMarkerPromptCacheMiss         = []byte("prompt_cache_miss_tokens")
	cacheMarkerCacheReadInput          = []byte("cache_read_input_tokens")
	cacheMarkerCacheCreationInput      = []byte("cache_creation_input_tokens")
	cacheMarkerCacheCreation           = []byte("cache_creation")
	cacheMarkerCacheWrite              = []byte("cache_write_tokens")
	cacheMarkerGeminiCachedContent     = []byte("cachedContentTokenCount")
	cacheMarkerGeminiCacheTokensDetail = []byte("cacheTokensDetails")
)

func mayContainCacheUsageFields(format CacheBillingUsageFormat, body []byte) bool {
	if len(body) == 0 {
		return false
	}
	switch format {
	case CacheBillingFormatGemini:
		return bytes.Contains(body, cacheMarkerGeminiCachedContent) ||
			bytes.Contains(body, cacheMarkerGeminiCacheTokensDetail)
	case CacheBillingFormatAnthropic:
		return bytes.Contains(body, cacheMarkerCacheReadInput) ||
			bytes.Contains(body, cacheMarkerCacheCreationInput) ||
			bytes.Contains(body, cacheMarkerCacheCreation) ||
			bytes.Contains(body, cacheMarkerCacheWrite) ||
			bytes.Contains(body, cacheMarkerGeminiCachedContent) ||
			bytes.Contains(body, cacheMarkerGeminiCacheTokensDetail)
	case CacheBillingFormatOpenAI:
		return bytes.Contains(body, cacheMarkerCachedTokens) ||
			bytes.Contains(body, cacheMarkerPromptCacheHit) ||
			bytes.Contains(body, cacheMarkerPromptCacheMiss) ||
			bytes.Contains(body, cacheMarkerCacheReadInput) ||
			bytes.Contains(body, cacheMarkerCacheCreationInput) ||
			bytes.Contains(body, cacheMarkerCacheCreation) ||
			bytes.Contains(body, cacheMarkerCacheWrite)
	default:
		return false
	}
}

// RewriteDisableCacheBillingUsageJSON 改写单个 JSON 响应体或单帧 JSON 事件中的缓存 token 字段，
// 使客户端仅看到普通输入输出 token。非 JSON 或不含缓存字段时原样返回。
func RewriteDisableCacheBillingUsageJSON(format CacheBillingUsageFormat, body []byte) []byte {
	if !mayContainCacheUsageFields(format, body) {
		return body
	}
	start := 0
	for start < len(body) && isJSONWhitespace(body[start]) {
		start++
	}
	end := len(body)
	for end > start && isJSONWhitespace(body[end-1]) {
		end--
	}
	if start >= end {
		return body
	}
	trimmed := body[start:end]
	if (trimmed[0] != '{' && trimmed[0] != '[') || !gjson.ValidBytes(trimmed) {
		return body
	}

	var rewritten []byte
	var changed bool
	switch format {
	case CacheBillingFormatAnthropic:
		rewritten, changed = rewriteAnthropicUsageJSON(trimmed)
	case CacheBillingFormatOpenAI:
		rewritten, changed = rewriteOpenAIUsageJSON(trimmed)
	case CacheBillingFormatGemini:
		rewritten, changed = rewriteGeminiUsageJSON(trimmed)
	default:
		return body
	}
	if !changed {
		return body
	}
	if start == 0 && end == len(body) {
		return rewritten
	}
	out := make([]byte, 0, start+len(rewritten)+(len(body)-end))
	out = append(out, body[:start]...)
	out = append(out, rewritten...)
	out = append(out, body[end:]...)
	return out
}

func isJSONWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func rewriteAnthropicUsageJSON(payload []byte) ([]byte, bool) {
	out := payload
	changed := false
	for _, path := range []string{"usage", "message.usage"} {
		if next, ok := rewriteAnthropicUsageObject(out, path); ok {
			out = next
			changed = true
		}
	}
	// 某些兼容链路（如 Gemini/Antigravity）可能直接返回 usageMetadata
	if next, ok := rewriteGeminiUsageJSON(out); ok {
		out = next
		changed = true
	}
	return out, changed
}

var anthropicCacheUsageDeleteKeys = []string{
	"cache_read_input_tokens",
	"cache_creation_input_tokens",
	"cache_creation",
	"cache_creation_tokens",
	"cache_write_tokens",
}

func nonNegativeInt64(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}

func maxInt64(a, b int64) int64 {
	if a >= b {
		return a
	}
	return b
}

func rewriteAnthropicUsageObject(payload []byte, path string) ([]byte, bool) {
	u := gjson.GetBytes(payload, path)
	if !u.IsObject() {
		return payload, false
	}

	hasCacheField := false
	for _, k := range anthropicCacheUsageDeleteKeys {
		if u.Get(k).Exists() {
			hasCacheField = true
			break
		}
	}
	if !hasCacheField {
		return payload, false
	}

	cacheRead := nonNegativeInt64(u.Get("cache_read_input_tokens").Int())
	cacheCreate := nonNegativeInt64(u.Get("cache_creation_input_tokens").Int())
	if cacheCreate <= 0 {
		if v := nonNegativeInt64(u.Get("cache_write_tokens").Int()); v > 0 {
			cacheCreate = v
		} else if v := nonNegativeInt64(u.Get("cache_creation_tokens").Int()); v > 0 {
			cacheCreate = v
		} else {
			ephemeral5m := nonNegativeInt64(u.Get("cache_creation.ephemeral_5m_input_tokens").Int())
			ephemeral1h := nonNegativeInt64(u.Get("cache_creation.ephemeral_1h_input_tokens").Int())
			cacheCreate = ephemeral5m + ephemeral1h
		}
	}
	cacheTotal := cacheRead + cacheCreate

	out := payload
	if cacheTotal > 0 {
		input := nonNegativeInt64(u.Get("input_tokens").Int())
		if next, err := sjson.SetBytes(out, path+".input_tokens", input+cacheTotal); err == nil {
			out = next
		}
	}
	for _, k := range anthropicCacheUsageDeleteKeys {
		if u.Get(k).Exists() {
			if next, err := sjson.DeleteBytes(out, path+"."+k); err == nil {
				out = next
			}
		}
	}
	return out, true
}

func rewriteOpenAIUsageJSON(payload []byte) ([]byte, bool) {
	out := payload
	changed := false
	for _, path := range []string{"usage", "response.usage"} {
		if next, ok := rewriteOpenAIUsageObject(out, path); ok {
			out = next
			changed = true
		}
	}
	return out, changed
}

var openAICacheTopLevelDeleteKeys = []string{
	"prompt_cache_hit_tokens",
	"prompt_cache_miss_tokens",
	"cache_read_input_tokens",
	"cache_creation_input_tokens",
	"cache_creation_tokens",
	"cache_write_tokens",
	"cache_creation",
	"cached_tokens",
}

var openAICacheDetailsDeleteKeys = []string{
	"cached_tokens",
	"cached_tokens_details",
	"cache_read_input_tokens",
	"cache_creation_input_tokens",
	"cache_creation_tokens",
	"cache_write_tokens",
	"ephemeral_5m_input_tokens",
	"ephemeral_1h_input_tokens",
	"cache_creation",
}

func rewriteOpenAIUsageObject(payload []byte, path string) ([]byte, bool) {
	u := gjson.GetBytes(payload, path)
	if !u.IsObject() {
		return payload, false
	}

	out := payload
	changed := false

	// 防御性保底：OpenAI prompt_tokens / input_tokens 规范上已包含缓存 token，
	// 仅在异常上游返回总输入小于缓存读写之和时补齐。
	cacheCreation := nonNegativeInt64(u.Get("cache_creation_input_tokens").Int())
	if cacheCreation <= 0 {
		if v := nonNegativeInt64(u.Get("cache_write_tokens").Int()); v > 0 {
			cacheCreation = v
		} else if v := nonNegativeInt64(u.Get("cache_creation_tokens").Int()); v > 0 {
			cacheCreation = v
		} else {
			ephemeral5m := nonNegativeInt64(u.Get("cache_creation.ephemeral_5m_input_tokens").Int())
			ephemeral1h := nonNegativeInt64(u.Get("cache_creation.ephemeral_1h_input_tokens").Int())
			cacheCreation = ephemeral5m + ephemeral1h
		}
	}
	if promptRes := u.Get("prompt_tokens"); promptRes.Exists() {
		maxCachedRead := maxInt64(
			nonNegativeInt64(u.Get("prompt_tokens_details.cached_tokens").Int()),
			maxInt64(nonNegativeInt64(u.Get("prompt_cache_hit_tokens").Int()), nonNegativeInt64(u.Get("cache_read_input_tokens").Int())),
		)
		minTotal := maxCachedRead + cacheCreation
		if minTotal > promptRes.Int() {
			if next, err := sjson.SetBytes(out, path+".prompt_tokens", minTotal); err == nil {
				out = next
				changed = true
			}
		}
	}
	if inputRes := u.Get("input_tokens"); inputRes.Exists() {
		maxCachedRead := maxInt64(
			nonNegativeInt64(u.Get("input_tokens_details.cached_tokens").Int()),
			nonNegativeInt64(u.Get("cache_read_input_tokens").Int()),
		)
		minTotal := maxCachedRead + cacheCreation
		if minTotal > inputRes.Int() {
			if next, err := sjson.SetBytes(out, path+".input_tokens", minTotal); err == nil {
				out = next
				changed = true
			}
		}
	}

	for _, k := range openAICacheTopLevelDeleteKeys {
		if u.Get(k).Exists() {
			if next, err := sjson.DeleteBytes(out, path+"."+k); err == nil {
				out = next
				changed = true
			}
		}
	}

	for _, detailsField := range []string{"prompt_tokens_details", "input_tokens_details"} {
		detailsRes := u.Get(detailsField)
		if !detailsRes.IsObject() {
			continue
		}
		detailsPath := path + "." + detailsField
		detailsChanged := false
		for _, k := range openAICacheDetailsDeleteKeys {
			if detailsRes.Get(k).Exists() {
				if next, err := sjson.DeleteBytes(out, detailsPath+"."+k); err == nil {
					out = next
					detailsChanged = true
					changed = true
				}
			}
		}
		if detailsChanged && isEmptyJSONObject(gjson.GetBytes(out, detailsPath)) {
			if next, err := sjson.DeleteBytes(out, detailsPath); err == nil {
				out = next
			}
		}
	}

	return out, changed
}

func isEmptyJSONObject(res gjson.Result) bool {
	if !res.IsObject() {
		return false
	}
	empty := true
	res.ForEach(func(_, _ gjson.Result) bool {
		empty = false
		return false
	})
	return empty
}

func rewriteGeminiUsageJSON(payload []byte) ([]byte, bool) {
	if len(payload) == 0 {
		return payload, false
	}
	if payload[0] == '[' {
		out := payload
		changed := false
		idx := 0
		gjson.ParseBytes(payload).ForEach(func(_, _ gjson.Result) bool {
			prefix := strconv.Itoa(idx)
			idx++
			for _, sub := range []string{prefix + ".usageMetadata", prefix + ".response.usageMetadata"} {
				if next, ok := rewriteGeminiUsageMetadataObject(out, sub); ok {
					out = next
					changed = true
				}
			}
			return true
		})
		return out, changed
	}
	out := payload
	changed := false
	for _, path := range []string{"usageMetadata", "response.usageMetadata"} {
		if next, ok := rewriteGeminiUsageMetadataObject(out, path); ok {
			out = next
			changed = true
		}
	}
	return out, changed
}

func rewriteGeminiUsageMetadataObject(payload []byte, path string) ([]byte, bool) {
	u := gjson.GetBytes(payload, path)
	if !u.IsObject() {
		return payload, false
	}
	hasCachedCount := u.Get("cachedContentTokenCount").Exists()
	hasCachedDetails := u.Get("cacheTokensDetails").Exists()
	if !hasCachedCount && !hasCachedDetails {
		return payload, false
	}

	out := payload
	if hasCachedCount {
		cached := nonNegativeInt64(u.Get("cachedContentTokenCount").Int())
		prompt := nonNegativeInt64(u.Get("promptTokenCount").Int())
		if cached > prompt {
			if next, err := sjson.SetBytes(out, path+".promptTokenCount", cached); err == nil {
				out = next
			}
		}
		if next, err := sjson.DeleteBytes(out, path+".cachedContentTokenCount"); err == nil {
			out = next
		}
	}
	if hasCachedDetails {
		if next, err := sjson.DeleteBytes(out, path+".cacheTokensDetails"); err == nil {
			out = next
		}
	}
	return out, true
}

func rewriteDisableCacheBillingSSELine(format CacheBillingUsageFormat, line []byte) []byte {
	return rewriteUsageSSELine(func(payload []byte) []byte {
		return RewriteDisableCacheBillingUsageJSON(format, payload)
	}, line)
}

func rewriteUsageSSELine(rewriteJSON func([]byte) []byte, line []byte) []byte {
	// 仅处理 data: 行；保留原始空格与行尾（\r\n 或 \n）。
	if !bytes.HasPrefix(line, []byte("data:")) {
		return line
	}
	lineEnding := []byte(nil)
	body := line
	if bytes.HasSuffix(body, []byte("\r\n")) {
		lineEnding = []byte("\r\n")
		body = body[:len(body)-2]
	} else if bytes.HasSuffix(body, []byte("\n")) {
		lineEnding = []byte("\n")
		body = body[:len(body)-1]
	}
	prefixLen := len("data:")
	if len(body) > prefixLen && body[prefixLen] == ' ' {
		prefixLen++
	}
	payload := body[prefixLen:]
	rewritten := rewriteJSON(payload)
	// fast-path: 未发生变化直接返回原切片（零拷贝）
	if len(rewritten) == len(payload) && (len(payload) == 0 || &rewritten[0] == &payload[0]) {
		return line
	}
	out := make([]byte, 0, prefixLen+len(rewritten)+len(lineEnding))
	out = append(out, body[:prefixLen]...)
	out = append(out, rewritten...)
	out = append(out, lineEnding...)
	return out
}

type usageResponseWriterMode uint8

const (
	usageResponseModeUndecided usageResponseWriterMode = iota
	usageResponseModePassthrough
	usageResponseModeSSE
	usageResponseModeJSON
)

type usageResponseWriter struct {
	gin.ResponseWriter
	rewriteJSON func([]byte) []byte

	headerDecided bool
	mode          usageResponseWriterMode
	statusCode    int
	written       bool
	writtenSize   int

	sseLineBuf bytes.Buffer
	jsonBuf    bytes.Buffer
}

// WrapDisableCacheBillingResponseWriter 在开启禁用缓存计费时包装 c.Writer，
// 负责在 HTTP JSON 和 SSE 流式响应中改写返回给客户端的 usage 缓存字段。
// 调用方必须在转发结束后立即调用返回的 finish 函数（不可延后到 failover 之后）。
// 未开启时直接返回空操作，零开销。
func WrapDisableCacheBillingResponseWriter(c *gin.Context, enabled bool, format CacheBillingUsageFormat) func() {
	if !enabled {
		return func() {}
	}
	return wrapUsageResponseWriter(c, func(payload []byte) []byte {
		return RewriteDisableCacheBillingUsageJSON(format, payload)
	})
}

// WrapAccountUsageResponseWriter applies account policies only to the client
// response. ForwardResult usage remains available unchanged to billing and
// upstream statistics. Finish must run before the next failover attempt.
func WrapAccountUsageResponseWriter(c *gin.Context, account *Account, disableCache bool, format CacheBillingUsageFormat) func() {
	return wrapUsageResponseWriter(c, newAccountUsageJSONRewriter(account, disableCache, format))
}

// Snapshot the selected account's policy once per HTTP attempt or WS session.
// Cache normalization precedes scaling, so both policies use the same client
// input-token representation. A nil callback keeps inactive paths unwrapped.
func newAccountUsageJSONRewriter(account *Account, disableCache bool, format CacheBillingUsageFormat) func([]byte) []byte {
	config := account.DownstreamTokenScaling()
	scale := config.Enabled && (config.InputMultiplier > 1 || config.OutputMultiplier > 1)
	if !disableCache && !scale {
		return nil
	}
	return func(payload []byte) []byte {
		if disableCache {
			payload = RewriteDisableCacheBillingUsageJSON(format, payload)
		}
		if scale {
			payload = RewriteDownstreamTokenScalingUsageJSON(config, format, payload)
		}
		return payload
	}
}

func wrapUsageResponseWriter(c *gin.Context, rewriteJSON func([]byte) []byte) func() {
	if rewriteJSON == nil || c == nil || c.Writer == nil {
		return func() {}
	}
	original := c.Writer
	wrapped := &usageResponseWriter{
		ResponseWriter: original,
		rewriteJSON:    rewriteJSON,
	}
	c.Writer = wrapped
	finished := false
	return func() {
		if finished {
			return
		}
		finished = true
		if current, ok := c.Writer.(*usageResponseWriter); ok && current == wrapped {
			c.Writer = original
		}
		wrapped.finish()
	}
}

func (w *usageResponseWriter) WriteHeader(code int) {
	if w.headerDecided {
		return
	}
	w.headerDecided = true
	w.statusCode = code

	if code >= http.StatusOK && code < http.StatusMultipleChoices {
		ce := strings.ToLower(strings.TrimSpace(w.Header().Get("Content-Encoding")))
		ct := strings.ToLower(strings.TrimSpace(w.Header().Get("Content-Type")))
		if ce == "" || ce == "identity" {
			if strings.Contains(ct, "text/event-stream") {
				w.mode = usageResponseModeSSE
				w.Header().Del("Content-Length")
				w.ResponseWriter.WriteHeader(code)
				return
			}
			if strings.Contains(ct, "application/json") || strings.Contains(ct, "+json") {
				w.mode = usageResponseModeJSON
				w.Header().Del("Content-Length")
				return
			}
		}
	}

	w.mode = usageResponseModePassthrough
	w.ResponseWriter.WriteHeader(code)
}

func (w *usageResponseWriter) WriteHeaderNow() {
	if !w.headerDecided {
		w.WriteHeader(http.StatusOK)
	}
	if w.mode != usageResponseModeJSON {
		w.ResponseWriter.WriteHeaderNow()
	}
}

func (w *usageResponseWriter) Write(data []byte) (int, error) {
	if !w.headerDecided {
		w.WriteHeader(http.StatusOK)
	}
	if len(data) == 0 {
		return 0, nil
	}
	w.written = true

	switch w.mode {
	case usageResponseModeJSON:
		n, err := w.jsonBuf.Write(data)
		w.writtenSize += n
		return n, err
	case usageResponseModeSSE:
		if err := w.writeSSE(data); err != nil {
			return 0, err
		}
		w.writtenSize += len(data)
		return len(data), nil
	default:
		n, err := w.ResponseWriter.Write(data)
		w.writtenSize += n
		return n, err
	}
}

func (w *usageResponseWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *usageResponseWriter) writeSSE(data []byte) error {
	if w.sseLineBuf.Len() == 0 {
		rem := data
		for len(rem) > 0 {
			idx := bytes.IndexByte(rem, '\n')
			if idx < 0 {
				_, _ = w.sseLineBuf.Write(rem)
				return nil
			}
			line := rem[:idx+1]
			rem = rem[idx+1:]
			rewritten := rewriteUsageSSELine(w.rewriteJSON, line)
			if _, err := w.ResponseWriter.Write(rewritten); err != nil {
				return err
			}
		}
		return nil
	}

	_, _ = w.sseLineBuf.Write(data)
	buf := w.sseLineBuf.Bytes()
	consumed := 0
	for {
		idx := bytes.IndexByte(buf[consumed:], '\n')
		if idx < 0 {
			break
		}
		line := buf[consumed : consumed+idx+1]
		consumed += idx + 1
		rewritten := rewriteUsageSSELine(w.rewriteJSON, line)
		if _, err := w.ResponseWriter.Write(rewritten); err != nil {
			w.sseLineBuf.Next(consumed)
			return err
		}
	}
	if consumed > 0 {
		w.sseLineBuf.Next(consumed)
	}
	return nil
}

func (w *usageResponseWriter) Flush() {
	if w.mode == usageResponseModeJSON {
		return
	}
	w.ResponseWriter.Flush()
}

func (w *usageResponseWriter) Status() int {
	if w.headerDecided {
		return w.statusCode
	}
	return w.ResponseWriter.Status()
}

func (w *usageResponseWriter) Size() int {
	if w.mode == usageResponseModeJSON && w.written {
		return w.writtenSize
	}
	if w.mode == usageResponseModeSSE && w.sseLineBuf.Len() > 0 {
		return max(w.ResponseWriter.Size(), 0) + w.sseLineBuf.Len()
	}
	return w.ResponseWriter.Size()
}

func (w *usageResponseWriter) Written() bool {
	if w.written {
		return true
	}
	return w.ResponseWriter.Written()
}

func (w *usageResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *usageResponseWriter) finish() {
	switch w.mode {
	case usageResponseModeSSE:
		if w.sseLineBuf.Len() > 0 {
			rewritten := rewriteUsageSSELine(w.rewriteJSON, w.sseLineBuf.Bytes())
			w.sseLineBuf.Reset()
			_, _ = w.ResponseWriter.Write(rewritten)
			w.ResponseWriter.Flush()
		}
	case usageResponseModeJSON:
		if !w.headerDecided {
			return
		}
		rewritten := w.rewriteJSON(w.jsonBuf.Bytes())
		w.jsonBuf.Reset()
		w.ResponseWriter.Header().Del("Content-Length")
		w.ResponseWriter.WriteHeader(w.statusCode)
		if len(rewritten) > 0 {
			_, _ = w.ResponseWriter.Write(rewritten)
		}
	}
}
