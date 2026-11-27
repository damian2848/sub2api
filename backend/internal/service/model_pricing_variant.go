package service

import (
	"strconv"
	"strings"
)

// pricingVariantSuffixes lists reasoning/thinking/tier suffixes that select
// inference depth or routing tier on a root model rather than a separately
// priced model family. Longer suffixes come before shorter ones that share a
// tail (e.g. "-extra-high" before "-high").
var pricingVariantSuffixes = []string{
	"-extra-high",
	"-extrahigh",
	"-xhigh",
	"-high",
	"-medium",
	"-low",
	"-minimal",
	"-none",
	"-tiered",
	"-thinking",
}

// bedrockAnthropicPrefixes lists AWS Bedrock inference-profile / vendor prefixes
// that wrap an underlying Anthropic Claude model ID.
var bedrockAnthropicPrefixes = []string{
	"us.anthropic.",
	"eu.anthropic.",
	"apac.anthropic.",
	"jp.anthropic.",
	"global.anthropic.",
	"anthropic.",
}

// bareVendorModelNames guards suffix stripping from collapsing a two-part
// model name down to a bare vendor/family token (e.g. "gemini-high" -> "gemini",
// "jev-latest" -> "jev", "grok-latest" -> "grok").
var bareVendorModelNames = map[string]struct{}{
	"anthropic": {},
	"claude":    {},
	"deepseek":  {},
	"gemini":    {},
	"glm":       {},
	"google":    {},
	"gpt":       {},
	"grok":      {},
	"jev":       {},
	"kimi":      {},
	"minimax":   {},
	"openai":    {},
	"qwen":      {},
	"xai":       {},
}

func stripPricingModelPathPrefix(model string) string {
	model = strings.TrimSpace(model)
	model = strings.TrimLeft(model, "/")
	model = strings.TrimPrefix(model, "models/")
	model = strings.TrimPrefix(model, "publishers/google/models/")
	model = strings.TrimPrefix(model, "publishers/anthropic/models/")

	if idx := strings.LastIndex(model, "/publishers/google/models/"); idx != -1 {
		model = model[idx+len("/publishers/google/models/"):]
	} else if idx := strings.LastIndex(model, "/publishers/anthropic/models/"); idx != -1 {
		model = model[idx+len("/publishers/anthropic/models/"):]
	} else if idx := strings.LastIndex(model, "/models/"); idx != -1 {
		model = model[idx+len("/models/"):]
	}

	model = strings.TrimLeft(model, "/")
	if idx := strings.LastIndex(model, "/"); idx != -1 {
		model = model[idx+1:]
	}
	model = strings.TrimSpace(model)
	lower := strings.ToLower(model)
	for _, prefix := range bedrockAnthropicPrefixes {
		if strings.HasPrefix(lower, prefix) && len(model) > len(prefix) {
			model = model[len(prefix):]
			break
		}
	}
	return strings.TrimSpace(model)
}

func isValidPricingRootModel(base string) bool {
	base = strings.TrimSpace(base)
	if base == "" {
		return false
	}
	_, isBareVendor := bareVendorModelNames[base]
	return !isBareVendor
}

func isValidDateParts(year, month, day int) bool {
	return year >= 2020 && year <= 2099 && month >= 1 && month <= 12 && day >= 1 && day <= 31
}

// stripTrailingDateSuffix removes a trailing snapshot date suffix:
//   - "-YYYY-MM-DD" (e.g. "gpt-5.4-2026-03-05" -> "gpt-5.4")
//   - "-YYYYMMDD" (e.g. "claude-opus-4-6-20260205" -> "claude-opus-4-6")
//   - "-MM-DD" immediately after "-preview" (e.g. "gemini-2.5-pro-preview-06-05" -> "gemini-2.5-pro-preview")
func stripTrailingDateSuffix(model string) (string, bool) {
	// "-YYYY-MM-DD" (11 chars)
	if len(model) > 11 && model[len(model)-11] == '-' && model[len(model)-6] == '-' && model[len(model)-3] == '-' {
		yStr := model[len(model)-10 : len(model)-6]
		mStr := model[len(model)-5 : len(model)-3]
		dStr := model[len(model)-2:]
		if y, err1 := strconv.Atoi(yStr); err1 == nil {
			if m, err2 := strconv.Atoi(mStr); err2 == nil {
				if d, err3 := strconv.Atoi(dStr); err3 == nil && isValidDateParts(y, m, d) {
					base := model[:len(model)-11]
					if isValidPricingRootModel(base) {
						return base, true
					}
				}
			}
		}
	}

	// "-YYYYMMDD" (9 chars)
	if len(model) > 9 && model[len(model)-9] == '-' {
		dateStr := model[len(model)-8:]
		if isNumeric(dateStr) {
			y, _ := strconv.Atoi(dateStr[:4])
			m, _ := strconv.Atoi(dateStr[4:6])
			d, _ := strconv.Atoi(dateStr[6:8])
			if isValidDateParts(y, m, d) {
				base := model[:len(model)-9]
				if isValidPricingRootModel(base) {
					return base, true
				}
			}
		}
	}

	// "-preview-MM-DD" -> "-preview" (6 trailing chars "-MM-DD")
	if len(model) > 6 && model[len(model)-6] == '-' && model[len(model)-3] == '-' {
		base := model[:len(model)-6]
		if strings.HasSuffix(base, "-preview") && isValidPricingRootModel(base) {
			mStr := model[len(model)-5 : len(model)-3]
			dStr := model[len(model)-2:]
			if m, err1 := strconv.Atoi(mStr); err1 == nil {
				if d, err2 := strconv.Atoi(dStr); err2 == nil && m >= 1 && m <= 12 && d >= 1 && d <= 31 {
					return base, true
				}
			}
		}
	}

	return model, false
}

// stripBedrockClaudeVersionSuffix removes trailing Bedrock version tags like
// "-v1:0" or "-v1" on Claude model IDs.
func stripBedrockClaudeVersionSuffix(model string) (string, bool) {
	if !strings.HasPrefix(model, "claude-") {
		return model, false
	}
	idx := strings.LastIndex(model, "-v")
	if idx <= 0 || idx+2 >= len(model) {
		return model, false
	}
	rest := model[idx+2:]
	if colon := strings.IndexByte(rest, ':'); colon != -1 {
		if colon == 0 || colon+1 >= len(rest) || !isNumeric(rest[:colon]) || !isNumeric(rest[colon+1:]) {
			return model, false
		}
	} else if !isNumeric(rest) {
		return model, false
	}
	base := model[:idx]
	if isValidPricingRootModel(base) {
		return base, true
	}
	return model, false
}

// stripOnePricingVariantSuffix strips a single trailing variant suffix from a
// lowercased model ID.
func stripOnePricingVariantSuffix(model string) (string, bool) {
	// Claude Code / DeepSeek long-context selector suffix "[1m]".
	// Scoped to Claude & DeepSeek so non-API IDs like "kimi-k3[1m]" stay rejected.
	if base, ok := strings.CutSuffix(model, claudeCodeLongContextModelSuffix); ok &&
		(strings.HasPrefix(base, "claude-") || strings.HasPrefix(base, "deepseek-")) &&
		isValidPricingRootModel(base) {
		return base, true
	}

	// Colon thinking selector (e.g. "claude-sonnet-4-6:thinking").
	if base, ok := strings.CutSuffix(model, ":thinking"); ok && isValidPricingRootModel(base) {
		return base, true
	}

	// Bedrock version suffix (e.g. "claude-opus-4-5-20251101-v1:0").
	if base, ok := stripBedrockClaudeVersionSuffix(model); ok {
		return base, true
	}

	for _, suffix := range pricingVariantSuffixes {
		if base, ok := strings.CutSuffix(model, suffix); ok && isValidPricingRootModel(base) {
			return base, true
		}
	}

	// "-max" is an effort level on Claude/Gemini models, while on other vendors
	// (e.g. qwen3-max) it names a distinct product tier. OpenAI "-max" variants
	// are normalized separately by normalizeKnownOpenAICodexModel.
	if base, ok := strings.CutSuffix(model, "-max"); ok &&
		(strings.HasPrefix(base, "claude-") || strings.HasPrefix(base, "gemini-")) &&
		isValidPricingRootModel(base) {
		return base, true
	}

	// Gemini preview/customtools variants (e.g. "gemini-3.1-pro-preview-customtools"
	// -> "gemini-3.1-pro-preview" -> "gemini-3.1-pro").
	if strings.HasPrefix(model, "gemini-") {
		for _, suffix := range []string{"-customtools", "-preview"} {
			if base, ok := strings.CutSuffix(model, suffix); ok && isValidPricingRootModel(base) {
				return base, true
			}
		}
	}

	// "-latest" aliases on Claude / Gemini / Grok models (bare vendor aliases
	// like "grok-latest" and "jev-latest" are blocked by bareVendorModelNames).
	if base, ok := strings.CutSuffix(model, "-latest"); ok &&
		(strings.HasPrefix(base, "claude-") || strings.HasPrefix(base, "gemini-") || strings.HasPrefix(base, "grok-")) &&
		isValidPricingRootModel(base) {
		return base, true
	}

	// Snapshot date suffix (e.g. "-20260205", "-2026-03-05", "-preview-06-05").
	if base, ok := stripTrailingDateSuffix(model); ok {
		return base, true
	}

	return model, false
}

// stripPricingVariantSuffixes strips chained variant suffixes
// (e.g. "claude-opus-5-5-thinking-high" -> "claude-opus-5-5").
func stripPricingVariantSuffixes(model string) string {
	cur := strings.ToLower(strings.TrimSpace(model))
	for range 5 {
		next, ok := stripOnePricingVariantSuffix(cur)
		if !ok || next == cur {
			break
		}
		cur = next
	}
	return cur
}

// isPricingVariantSuffixAlias reports whether model carries a trailing
// variant suffix whose root model may hold the base rate.
func isPricingVariantSuffixAlias(model string) bool {
	base := strings.ToLower(strings.TrimSpace(model))
	if base == "" {
		return false
	}
	_, ok := stripOnePricingVariantSuffix(base)
	return ok
}

// pricingVariantRootCandidates returns ordered root-model fallback candidates
// for pricing lookups, excluding the literal model itself (callers always try
// exact/literal matching first so explicit per-variant pricing wins).
//
// Order:
//  1. Resource/provider/Bedrock path-stripped name (if prefixed)
//  2. Stepwise variant-stripped names (most specific to root)
//  3. OpenAI/Codex canonical spelling and known base model
func pricingVariantRootCandidates(model string) []string {
	raw := strings.ToLower(strings.TrimSpace(model))
	if raw == "" {
		return nil
	}

	seen := map[string]struct{}{raw: {}}
	var out []string
	add := func(candidate string) {
		candidate = strings.ToLower(strings.TrimSpace(candidate))
		if candidate == "" {
			return
		}
		if _, ok := seen[candidate]; ok {
			return
		}
		seen[candidate] = struct{}{}
		out = append(out, candidate)
	}

	base := stripPricingModelPathPrefix(raw)
	add(base)

	cur := base
	for range 5 {
		next, ok := stripOnePricingVariantSuffix(cur)
		if !ok || next == cur {
			break
		}
		add(next)
		cur = next
	}

	if canonical := canonicalizeOpenAIModelAliasSpelling(base); canonical != "" {
		add(canonical)
	}
	if normalized := normalizeKnownOpenAICodexModel(base); normalized != "" {
		add(normalized)
	}

	return out
}
