package service

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/tidwall/gjson"
)

var thoughtSignatureKeyBytes = []byte("thoughtSignature")

// GeminiNativeAllowsDummyThoughtSignature 判断当前账号最终映射的模型是否允许使用
// Gemini 的 dummy thoughtSignature（Claude 模型不接受该值，需保留原始签名）。
func GeminiNativeAllowsDummyThoughtSignature(account *Account, requestedModel string, body []byte) bool {
	targetModel := resolveGeminiNativeTargetModel(account, requestedModel, body)
	if targetModel == "" {
		targetModel = requestedModel
	}
	return !isClaudeModelName(targetModel)
}

func resolveGeminiNativeTargetModel(account *Account, requestedModel string, body []byte) string {
	if account == nil {
		return requestedModel
	}
	explicitEffort := geminiRequestedReasoningEffortForModelMapping(body)
	if account.Platform == PlatformAntigravity && account.Type != AccountTypeAPIKey {
		trimmed := strings.TrimSpace(strings.TrimPrefix(requestedModel, "models/"))
		if strings.HasPrefix(trimmed, "gemini-") && !hasGeminiThinkingVariantSuffix(trimmed) {
			if mapped, ok := resolveGeminiThinkingVariant(account, requestedModel, body); ok {
				return mapped
			}
		}
		if strings.TrimSpace(explicitEffort) != "" {
			if mapped, matched := account.ResolveMappedModelForReasoningEffort(requestedModel, explicitEffort); matched && strings.TrimSpace(mapped) != "" {
				return mapped
			}
		}
		return mapAntigravityModel(account, requestedModel)
	}
	if account.Type == AccountTypeAPIKey || account.Type == AccountTypeServiceAccount {
		if mapped := account.GetMappedModelForReasoningEffort(requestedModel, explicitEffort); mapped != "" {
			return mapped
		}
	}
	return requestedModel
}

// CleanGeminiNativeThoughtSignatures 从 Gemini 原生 API 请求中替换 thoughtSignature 字段为 dummy 签名，
// 以避免跨账号签名验证错误。
//
// 当粘性会话切换账号时（例如原账号异常、不可调度等），旧账号返回的 thoughtSignature
// 会导致新账号的签名验证失败。通过替换为 dummy 签名，跳过签名验证。
//
// CleanGeminiNativeThoughtSignatures replaces thoughtSignature fields with dummy signature
// in Gemini native API requests to avoid cross-account signature validation errors.
//
// When sticky session switches accounts (e.g., original account becomes unavailable),
// thoughtSignatures from the old account will cause validation failures on the new account.
// By replacing with dummy signature, we skip signature validation.
func CleanGeminiNativeThoughtSignatures(body []byte) []byte {
	if len(body) == 0 || !bytes.Contains(body, thoughtSignatureKeyBytes) {
		return body
	}

	if fast, ok := replaceThoughtSignatureStringsFast(body); ok {
		return fast
	}

	// 解析 JSON（兜底处理包含转义键名或非字符串值的罕见结构）
	var data any
	if err := json.Unmarshal(body, &data); err != nil {
		// 如果解析失败，返回原始 body（可能不是 JSON 或格式不正确）
		return body
	}

	// 递归替换 thoughtSignature 为 dummy 签名
	replaced := replaceThoughtSignaturesRecursive(data)

	// 重新序列化
	result, err := json.Marshal(replaced)
	if err != nil {
		// 如果序列化失败，返回原始 body
		return body
	}

	return result
}

func isJSONSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func scanJSONStringEnd(body []byte, quoteIdx int) (int, bool) {
	for p := quoteIdx + 1; p < len(body); p++ {
		switch body[p] {
		case '\\':
			p++
			if p >= len(body) {
				return 0, false
			}
		case '"':
			return p + 1, true
		}
	}
	return 0, false
}

// replaceThoughtSignatureStringsFast 单遍扫描合法 JSON，仅原地替换对象键名为 "thoughtSignature" 的字符串值，
// 避免对百 KB~MB 级请求体执行 map[string]any 全量反序列化与重序列化。
func replaceThoughtSignatureStringsFast(body []byte) ([]byte, bool) {
	if !gjson.ValidBytes(body) {
		return body, true
	}

	var (
		stack     = make([]bool, 0, 16) // true = object, false = array
		expectKey = false
		out       []byte
		lastCopy  = 0
	)

	for i := 0; i < len(body); {
		b := body[i]
		if isJSONSpace(b) {
			i++
			continue
		}
		switch b {
		case '{':
			stack = append(stack, true)
			expectKey = true
			i++
		case '[':
			stack = append(stack, false)
			expectKey = false
			i++
		case '}', ']':
			if len(stack) == 0 {
				return nil, false
			}
			stack = stack[:len(stack)-1]
			expectKey = false
			i++
		case ',':
			expectKey = len(stack) > 0 && stack[len(stack)-1]
			i++
		case ':':
			expectKey = false
			i++
		case '"':
			end, ok := scanJSONStringEnd(body, i)
			if !ok {
				return nil, false
			}
			if expectKey {
				rawKey := body[i+1 : end-1]
				if bytes.Equal(rawKey, thoughtSignatureKeyBytes) {
					k := end
					for k < len(body) && isJSONSpace(body[k]) {
						k++
					}
					if k >= len(body) || body[k] != ':' {
						return nil, false
					}
					k++
					for k < len(body) && isJSONSpace(body[k]) {
						k++
					}
					if k >= len(body) || body[k] != '"' {
						return nil, false
					}
					valEnd, ok := scanJSONStringEnd(body, k)
					if !ok {
						return nil, false
					}
					if out == nil {
						out = make([]byte, 0, len(body)+128)
					}
					out = append(out, body[lastCopy:k+1]...)
					out = append(out, antigravity.DummyThoughtSignature...)
					lastCopy = valEnd - 1
					i = valEnd
					expectKey = false
					continue
				}
				if bytes.IndexByte(rawKey, '\\') >= 0 {
					return nil, false
				}
				expectKey = false
			}
			i = end
		default:
			expectKey = false
			i++
			for i < len(body) {
				c := body[i]
				if isJSONSpace(c) || c == ',' || c == '}' || c == ']' {
					break
				}
				i++
			}
		}
	}

	if out == nil {
		return body, true
	}
	out = append(out, body[lastCopy:]...)
	return out, true
}

// replaceThoughtSignaturesRecursive 递归遍历数据结构，将所有 thoughtSignature 字段替换为 dummy 签名
func replaceThoughtSignaturesRecursive(data any) any {
	switch v := data.(type) {
	case map[string]any:
		// 创建新的 map，替换 thoughtSignature 为 dummy 签名
		result := make(map[string]any, len(v))
		for key, value := range v {
			// 替换 thoughtSignature 字段为 dummy 签名
			if key == "thoughtSignature" {
				result[key] = antigravity.DummyThoughtSignature
				continue
			}
			// 递归处理嵌套结构
			result[key] = replaceThoughtSignaturesRecursive(value)
		}
		return result

	case []any:
		// 递归处理数组中的每个元素
		result := make([]any, len(v))
		for i, item := range v {
			result[i] = replaceThoughtSignaturesRecursive(item)
		}
		return result

	default:
		// 基本类型（string, number, bool, null）直接返回
		return v
	}
}
