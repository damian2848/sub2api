package service

import (
	"strings"

	"github.com/tidwall/gjson"
)

var (
	// modelReasoningTierSuffixes 标记已经显式指定思考/推理档位后缀的模型名。
	// 带这些后缀的模型请求应尊重用户指定的档位，不再按请求体中的推理强度改写。
	modelReasoningTierSuffixes = []string{
		"-none",
		"-minimal",
		"-low",
		"-medium",
		"-high",
		"-xhigh",
		"-max",
		"-tiered",
	}

	// modelReasoningEffortSuffixSet 仅包含表示具体推理强度的后缀（不含 -tiered 等路由别名）。
	// 当裸模型的显式映射目标属于该集合（如 gemini-4-neon -> gemini-4-neon-medium）时，
	// 该映射代表“未指定推理强度时的默认档位”，若请求显式携带推理强度则优先路由到对应档位变体。
	modelReasoningEffortSuffixSet = map[string]struct{}{
		"none":    {},
		"minimal": {},
		"low":     {},
		"medium":  {},
		"high":    {},
		"xhigh":   {},
		"max":     {},
	}
)

// hasModelReasoningTierSuffix 判断模型名是否已经带有推理/思考档位后缀。
func hasModelReasoningTierSuffix(model string) bool {
	name := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(model), "models/")))
	for _, suffix := range modelReasoningTierSuffixes {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

// isReasoningEffortVariantTarget 判断 target 是否是 baseModel 的具体推理强度变体
// （例如 gemini-4-neon-medium 之于 gemini-4-neon）。
// 对 -tiered、-thinking、-mapped 或跨模型别名（如 gemini-pro-agent）返回 false。
func isReasoningEffortVariantTarget(target, baseModel string) bool {
	baseLower := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(baseModel), "models/")))
	targetLower := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(target), "models/")))
	if baseLower == "" || targetLower == "" {
		return false
	}
	suffix, ok := strings.CutPrefix(targetLower, baseLower+"-")
	if !ok || suffix == "" {
		return false
	}
	_, isEffort := modelReasoningEffortSuffixSet[suffix]
	return isEffort
}

// normalizeReasoningEffortForModelVariant 将用户请求的推理强度归一为标准档位键。
// 未指定、动态或无法识别的值返回空字符串。
func normalizeReasoningEffortForModelVariant(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "none":
		return "none"
	case "minimal":
		return "minimal"
	case "low":
		return "low"
	case "medium":
		return "medium"
	case "high":
		return "high"
	case "xhigh", "x-high", "extra_high", "extra-high":
		return "xhigh"
	case "max":
		return "max"
	default:
		return ""
	}
}

// reasoningEffortVariantFallbackOrder 返回在账号 model_mapping 中查找档位变体的优先级顺序。
// allowCrossDirection 为 true（裸模型本身映射到默认档位变体或未配置裸名）时允许就近跨档降级；
// allowCrossDirection 为 false（裸模型映射到自身）时仅允许同方向匹配/降级，避免把 low 升档为 high。
func reasoningEffortVariantFallbackOrder(effort string, allowCrossDirection bool) []string {
	if allowCrossDirection {
		switch effort {
		case "none":
			return []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}
		case "minimal":
			return []string{"minimal", "low", "none", "medium", "high", "xhigh", "max"}
		case "low":
			return []string{"low", "minimal", "none", "medium", "high", "xhigh", "max"}
		case "medium":
			return []string{"medium", "high", "low", "xhigh", "max", "minimal", "none"}
		case "high":
			return []string{"high", "medium", "xhigh", "max", "low", "minimal", "none"}
		case "xhigh":
			return []string{"xhigh", "max", "high", "medium", "low", "minimal", "none"}
		case "max":
			return []string{"max", "xhigh", "high", "medium", "low", "minimal", "none"}
		default:
			return nil
		}
	}

	switch effort {
	case "none":
		return []string{"none", "minimal", "low"}
	case "minimal":
		return []string{"minimal", "low", "none"}
	case "low":
		return []string{"low", "minimal"}
	case "medium":
		return []string{"medium"}
	case "high":
		return []string{"high"}
	case "xhigh":
		return []string{"xhigh", "high"}
	case "max":
		return []string{"max", "xhigh", "high"}
	default:
		return nil
	}
}

// lookupExactModelMappingValue 在映射表中精确查找候选模型键（不使用通配符，避免凭空伪造变体）。
func lookupExactModelMappingValue(mapping map[string]string, candidate string) (string, bool) {
	if val, ok := mapping[candidate]; ok && strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val), true
	}
	lower := strings.ToLower(candidate)
	if lower != candidate {
		if val, ok := mapping[lower]; ok && strings.TrimSpace(val) != "" {
			return strings.TrimSpace(val), true
		}
	}
	return "", false
}

// ResolveMappedModelForReasoningEffort 在 ResolveMappedModel 基础上，对未带档位后缀的裸模型请求，
// 当请求显式指定了推理强度且账号映射表配置了对应档位变体时，优先映射到匹配的档位变体。
//
// 行为约束：
//  1. 已带档位后缀的模型（如 gemini-4-neon-medium）始终尊重原映射，不被推理强度覆盖。
//  2. 未指定推理强度时，沿用裸模型在映射表中的默认配置（如 gemini-4-neon -> gemini-4-neon-medium）。
//  3. 裸模型映射到非档位别名（如 gemini-3.8-flash -> gemini-3.8-flash-tiered、
//     gemini-3.1-pro -> gemini-pro-agent）时尊重显式别名，不被覆盖。
//  4. 裸模型映射到自身或其默认档位变体（如 gemini-4-neon -> gemini-4-neon-medium），
//     或仅配置了带后缀变体时，按用户请求的推理强度精确查找对应档位变体。
func (a *Account) ResolveMappedModelForReasoningEffort(requestedModel, reasoningEffort string) (string, bool) {
	if a == nil {
		return requestedModel, false
	}
	effort := normalizeReasoningEffortForModelVariant(reasoningEffort)
	if effort == "" {
		return a.ResolveMappedModel(requestedModel)
	}
	baseModel := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(requestedModel), "models/"))
	if baseModel == "" || hasModelReasoningTierSuffix(baseModel) {
		return a.ResolveMappedModel(requestedModel)
	}

	mapping := a.GetModelMapping()
	if len(mapping) == 0 {
		return a.ResolveMappedModel(requestedModel)
	}

	mapped, modelMatched := resolveRequestedModelInMapping(mapping, baseModel)
	lookupBase := baseModel
	if !modelMatched {
		if normalized := normalizeRequestedModelForLookup(a.Platform, baseModel); normalized != baseModel {
			if normMapped, normMatched := resolveRequestedModelInMapping(mapping, normalized); normMatched {
				mapped = normMapped
				modelMatched = true
				lookupBase = normalized
			}
		}
	}

	trimmedMapped := strings.TrimSpace(mapped)
	allowCrossDirection := true
	if modelMatched {
		isSelf := strings.EqualFold(trimmedMapped, lookupBase)
		isTierDefault := isReasoningEffortVariantTarget(trimmedMapped, lookupBase)
		if !isSelf && !isTierDefault {
			return mapped, true
		}
		allowCrossDirection = isTierDefault
	}

	order := reasoningEffortVariantFallbackOrder(effort, allowCrossDirection)
	for _, tier := range order {
		candidate := lookupBase + "-" + tier
		if target, ok := lookupExactModelMappingValue(mapping, candidate); ok {
			return target, true
		}
		if modelMatched && strings.EqualFold(trimmedMapped, candidate) {
			return trimmedMapped, true
		}
	}

	return a.ResolveMappedModel(requestedModel)
}

// GetMappedModelForReasoningEffort 获取结合用户请求推理强度映射后的上游模型名。
func (a *Account) GetMappedModelForReasoningEffort(requestedModel, reasoningEffort string) string {
	mapped, _ := a.ResolveMappedModelForReasoningEffort(requestedModel, reasoningEffort)
	return mapped
}

// geminiRequestedReasoningEffortForModelMapping 从 Gemini 原生请求体提取用于模型档位映射的推理强度。
// 优先读取显式 thinkingLevel / thinking_level；若未提供则读取非负 thinkingBudget / thinking_budget。
// 未携带 thinkingConfig 或 thinkingBudget < 0（动态思考）时返回空串，保留账号的裸模型默认映射。
func geminiRequestedReasoningEffortForModelMapping(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	config := gjson.GetBytes(body, "generationConfig")
	if !config.Exists() {
		config = gjson.GetBytes(body, "generation_config")
	}
	if !config.Exists() {
		return ""
	}
	thinking := config.Get("thinkingConfig")
	if !thinking.Exists() {
		thinking = config.Get("thinking_config")
	}
	if !thinking.Exists() {
		return ""
	}

	level := thinking.Get("thinkingLevel")
	if !level.Exists() {
		level = thinking.Get("thinking_level")
	}
	if normalized := normalizeReasoningEffortForModelVariant(level.String()); normalized != "" {
		return normalized
	}

	budgetField := thinking.Get("thinkingBudget")
	if !budgetField.Exists() {
		budgetField = thinking.Get("thinking_budget")
	}
	if !budgetField.Exists() || budgetField.Type != gjson.Number {
		return ""
	}
	budget := budgetField.Float()
	switch {
	case budget < 0:
		return "" // -1 为动态思考，保留默认档位映射
	case budget == 0:
		return "minimal"
	case budget <= geminiThinkingBudgetLowMax:
		return "low"
	case budget <= geminiThinkingBudgetMediumMax:
		return "medium"
	default:
		return "high"
	}
}

// responsesRequestedReasoningEffortForModelMapping 从 OpenAI Responses 请求体提取用于模型档位映射的推理强度。
func responsesRequestedReasoningEffortForModelMapping(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	if raw := strings.TrimSpace(gjson.GetBytes(body, "reasoning.effort").String()); raw != "" {
		return normalizeReasoningEffortForModelVariant(raw)
	}
	if raw := strings.TrimSpace(gjson.GetBytes(body, "reasoning_effort").String()); raw != "" {
		return normalizeReasoningEffortForModelVariant(raw)
	}
	return ""
}

// chatCompletionsRequestedReasoningEffortForModelMapping 从 OpenAI Chat Completions 请求体提取用于模型档位映射的推理强度。
func chatCompletionsRequestedReasoningEffortForModelMapping(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	if raw := strings.TrimSpace(gjson.GetBytes(body, "reasoning.effort").String()); raw != "" {
		return normalizeReasoningEffortForModelVariant(raw)
	}
	if raw := strings.TrimSpace(gjson.GetBytes(body, "reasoning_effort").String()); raw != "" {
		return normalizeReasoningEffortForModelVariant(raw)
	}
	return ""
}

// anthropicRequestedReasoningEffortForModelMapping 从 Anthropic Messages 请求体提取用于模型档位映射的推理强度。
func anthropicRequestedReasoningEffortForModelMapping(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	thinkingType := strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, "thinking.type").String()))
	if thinkingType == "disabled" {
		return "minimal"
	}
	if raw := strings.TrimSpace(gjson.GetBytes(body, "output_config.effort").String()); raw != "" {
		if normalized := normalizeReasoningEffortForModelVariant(raw); normalized != "" {
			return normalized
		}
	}
	if thinkingType == "enabled" {
		budget := gjson.GetBytes(body, "thinking.budget_tokens").Int()
		if budget > 0 {
			switch {
			case budget <= geminiThinkingBudgetLowMax:
				return "low"
			case budget <= geminiThinkingBudgetMediumMax:
				return "medium"
			default:
				return "high"
			}
		}
	}
	return ""
}
