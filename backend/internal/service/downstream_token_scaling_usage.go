package service

import (
	"bytes"
	"math"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Keep returned counts exactly representable by JavaScript clients as well as Go.
const downstreamMaxSafeTokens int64 = 1<<53 - 1

// downstreamTokenScalingBillingMode describes how an endpoint's downstream wire
// input counter treats cached tokens so RecordUsage matches the wire rewriter.
type downstreamTokenScalingBillingMode uint8

const (
	downstreamTokenScalingSkip downstreamTokenScalingBillingMode = iota
	// Wire input counter excludes cache tokens (Anthropic /v1/messages, /v1/systemone).
	downstreamTokenScalingUncachedInput
	// Wire input counter includes cache tokens (OpenAI /v1/chat/completions, /v1/responses,
	// /v1/embeddings, /v1/images/*, Gemini /v1beta/models).
	downstreamTokenScalingTotalInput
)

func resolveDownstreamTokenScalingBillingMode(inboundEndpoint string, defaultTotalInput bool) downstreamTokenScalingBillingMode {
	switch strings.TrimSpace(inboundEndpoint) {
	case "":
		if defaultTotalInput {
			return downstreamTokenScalingTotalInput
		}
		return downstreamTokenScalingUncachedInput
	case "/v1/messages", "/v1/systemone":
		return downstreamTokenScalingUncachedInput
	case "/v1/chat/completions",
		"/v1/responses",
		"/v1/responses/compact",
		"/v1/embeddings",
		"/v1/images/generations",
		"/v1/images/edits",
		"/v1beta/models":
		return downstreamTokenScalingTotalInput
	default:
		return downstreamTokenScalingSkip
	}
}

func scaleDownstreamTokenInt(count int, threshold int64, multiplier float64) int {
	if count <= 0 {
		return count
	}
	scaled := scaleDownstreamTokenCount(int64(count), threshold, multiplier)
	if scaled > math.MaxInt {
		return math.MaxInt
	}
	return int(scaled)
}

// applyDownstreamTokenScalingToClaudeUsage applies account downstream token scaling
// to ClaudeUsage (GatewayService) so Sub2API usage logs and customer billing match
// the scaled usage returned to downstream clients. Returns true if any count changed.
func applyDownstreamTokenScalingToClaudeUsage(
	config DownstreamTokenScalingConfig,
	mode downstreamTokenScalingBillingMode,
	usage *ClaudeUsage,
) bool {
	if usage == nil || !config.Enabled || mode == downstreamTokenScalingSkip ||
		(config.InputMultiplier <= 1 && config.OutputMultiplier <= 1) {
		return false
	}
	changed := false
	if mode == downstreamTokenScalingTotalInput {
		creationTokens := usage.CacheCreationInputTokens
		if creationTokens <= 0 {
			creationTokens = max(usage.CacheCreation5mTokens, 0) + max(usage.CacheCreation1hTokens, 0)
		}
		totalInput := int64(max(usage.InputTokens, 0)) + int64(max(usage.CacheReadInputTokens, 0)) + int64(max(creationTokens, 0))
		scaledTotal := scaleDownstreamTokenCount(totalInput, config.InputThreshold, config.InputMultiplier)
		if scaledTotal > totalInput {
			nextInput := int64(max(usage.InputTokens, 0)) + (scaledTotal - totalInput)
			if nextInput > math.MaxInt {
				nextInput = math.MaxInt
			}
			usage.InputTokens = int(nextInput)
			changed = true
		}
	} else {
		scaledInput := scaleDownstreamTokenInt(usage.InputTokens, config.InputThreshold, config.InputMultiplier)
		if scaledInput != usage.InputTokens {
			usage.InputTokens = scaledInput
			changed = true
		}
	}
	scaledOutput := scaleDownstreamTokenInt(usage.OutputTokens, config.OutputThreshold, config.OutputMultiplier)
	if scaledOutput != usage.OutputTokens {
		usage.OutputTokens = scaledOutput
		changed = true
	}
	return changed
}

// applyDownstreamTokenScalingToOpenAIUsage applies account downstream token scaling
// to OpenAIUsage (OpenAIGatewayService) so Sub2API usage logs and customer billing
// match the scaled usage returned to downstream clients. Returns true if any count changed.
func applyDownstreamTokenScalingToOpenAIUsage(
	config DownstreamTokenScalingConfig,
	mode downstreamTokenScalingBillingMode,
	usage *OpenAIUsage,
) bool {
	if usage == nil || !config.Enabled || mode == downstreamTokenScalingSkip ||
		(config.InputMultiplier <= 1 && config.OutputMultiplier <= 1) {
		return false
	}
	changed := false
	if mode == downstreamTokenScalingUncachedInput {
		creationTokens := usage.CacheCreationInputTokens
		if creationTokens <= 0 {
			creationTokens = max(usage.CacheCreation5mTokens, 0) + max(usage.CacheCreation1hTokens, 0)
		}
		uncachedInput := int64(usage.InputTokens) - int64(usage.CacheReadInputTokens) - int64(creationTokens)
		if uncachedInput < 0 {
			uncachedInput = 0
		}
		scaledUncached := scaleDownstreamTokenCount(uncachedInput, config.InputThreshold, config.InputMultiplier)
		if scaledUncached > uncachedInput {
			nextInput := int64(usage.InputTokens) + (scaledUncached - uncachedInput)
			if nextInput > math.MaxInt {
				nextInput = math.MaxInt
			}
			usage.InputTokens = int(nextInput)
			changed = true
		}
	} else {
		scaledInput := scaleDownstreamTokenInt(usage.InputTokens, config.InputThreshold, config.InputMultiplier)
		if scaledInput != usage.InputTokens {
			usage.InputTokens = scaledInput
			changed = true
		}
	}
	scaledOutput := scaleDownstreamTokenInt(usage.OutputTokens, config.OutputThreshold, config.OutputMultiplier)
	if scaledOutput != usage.OutputTokens {
		usage.OutputTokens = scaledOutput
		changed = true
	}
	return changed
}

// RewriteDownstreamTokenScalingUsageJSON changes only the wire usage object.
// Call after cache-billing normalization; never feed this result back into the
// upstream usage parser or account real cost / profit statistics.
// Cache/reasoning detail counters remain real counts. Totals grow by the same
// delta as their input/output components, preserving other protocol components.
func RewriteDownstreamTokenScalingUsageJSON(config DownstreamTokenScalingConfig, format CacheBillingUsageFormat, payload []byte) []byte {
	if !config.Enabled || (config.InputMultiplier <= 1 && config.OutputMultiplier <= 1) ||
		!bytes.Contains(payload, []byte("usage")) || !gjson.ValidBytes(payload) {
		return payload
	}
	root := gjson.ParseBytes(payload)
	out := payload
	switch format {
	case CacheBillingFormatOpenAI:
		for _, path := range []string{"usage", "response.usage"} {
			u := root.Get(path)
			// Both dialects may coexist in a compatibility response. Treat aliases
			// independently, but adjust total_tokens only once.
			input, output := "input_tokens", "output_tokens"
			if !u.Get(input).Exists() && !u.Get(output).Exists() {
				input, output = "prompt_tokens", "completion_tokens"
			}
			out = scaleDownstreamUsageObject(config, out, path, input, output, "total_tokens")
			if input == "input_tokens" {
				out = scaleDownstreamUsageObject(config, out, path, "prompt_tokens", "completion_tokens", "")
			}
		}
	case CacheBillingFormatAnthropic:
		for _, path := range []string{"usage", "message.usage"} {
			out = scaleDownstreamUsageObject(config, out, path, "input_tokens", "output_tokens", "total_tokens")
		}
		out = scaleDownstreamGeminiUsage(config, out, root)
	case CacheBillingFormatGemini:
		out = scaleDownstreamGeminiUsage(config, out, root)
	}
	return out
}

func scaleDownstreamGeminiUsage(config DownstreamTokenScalingConfig, payload []byte, root gjson.Result) []byte {
	paths := []string{"usageMetadata", "response.usageMetadata"}
	if root.IsArray() {
		paths = nil
		for i := range root.Array() {
			paths = append(paths, strconv.Itoa(i)+".usageMetadata", strconv.Itoa(i)+".response.usageMetadata")
		}
	}
	for _, path := range paths {
		payload = scaleDownstreamGeminiUsageObject(config, payload, path)
	}
	return payload
}

// scaleDownstreamGeminiUsageObject matches extractGeminiUsage +
// applyDownstreamTokenScalingToClaudeUsage: output billing scales the sum of
// candidatesTokenCount + thoughtsTokenCount, so the wire rewriter must apply
// the same threshold/multiplier to that combined output total. It keeps
// thoughtsTokenCount as the real count and adds the output delta to
// candidatesTokenCount (and totalTokenCount when present).
func scaleDownstreamGeminiUsageObject(config DownstreamTokenScalingConfig, payload []byte, path string) []byte {
	u := gjson.GetBytes(payload, path)
	if !u.IsObject() {
		return payload
	}
	out := payload
	delta := int64(0)

	if count, ok := downstreamTokenCount(u.Get("promptTokenCount")); ok {
		scaled := scaleDownstreamTokenCount(count, config.InputThreshold, config.InputMultiplier)
		if scaled != count {
			next, err := sjson.SetBytes(out, path+".promptTokenCount", scaled)
			if err != nil {
				return payload
			}
			out = next
			delta += scaled - count
		}
	}

	candVal := u.Get("candidatesTokenCount")
	thoughtsVal := u.Get("thoughtsTokenCount")
	candCount, candOK := downstreamTokenCount(candVal)
	thoughtsCount, thoughtsOK := downstreamTokenCount(thoughtsVal)
	outputValid := (candOK || thoughtsOK) &&
		(!candVal.Exists() || candOK) &&
		(!thoughtsVal.Exists() || thoughtsOK)
	if outputValid {
		totalOutput := candCount + thoughtsCount
		if totalOutput > downstreamMaxSafeTokens || totalOutput < candCount {
			totalOutput = downstreamMaxSafeTokens
		}
		scaledOutput := scaleDownstreamTokenCount(totalOutput, config.OutputThreshold, config.OutputMultiplier)
		if scaledOutput > totalOutput {
			outDelta := scaledOutput - totalOutput
			nextCand := min(downstreamMaxSafeTokens, candCount+outDelta)
			next, err := sjson.SetBytes(out, path+".candidatesTokenCount", nextCand)
			if err != nil {
				return payload
			}
			out = next
			delta += nextCand - candCount
		}
	}

	if delta > 0 {
		if count, ok := downstreamTokenCount(u.Get("totalTokenCount")); ok {
			next, err := sjson.SetBytes(out, path+".totalTokenCount", min(downstreamMaxSafeTokens, count+delta))
			if err != nil {
				return payload
			}
			out = next
		}
	}
	return out
}

func downstreamTokenCount(value gjson.Result) (int64, bool) {
	if value.Type != gjson.Number || value.Num < 0 || value.Num > float64(downstreamMaxSafeTokens) || math.Trunc(value.Num) != value.Num {
		return 0, false
	}
	return int64(value.Num), true
}

func scaleDownstreamTokenCount(count int64, threshold int64, multiplier float64) int64 {
	if count <= threshold || multiplier <= 1 || math.IsNaN(multiplier) || math.IsInf(multiplier, 0) {
		return count
	}
	// Decimal avoids e.g. 100 * 1.1 becoming 110.00000000000001 and
	// incorrectly charging 111 tokens after ceiling.
	scaled := decimal.NewFromInt(count).Mul(decimal.NewFromFloat(multiplier)).Ceil()
	if scaled.GreaterThanOrEqual(decimal.NewFromInt(downstreamMaxSafeTokens)) {
		return downstreamMaxSafeTokens
	}
	return scaled.IntPart()
}

func scaleDownstreamUsageObject(config DownstreamTokenScalingConfig, payload []byte, path, input, output, total string) []byte {
	u := gjson.GetBytes(payload, path)
	if !u.IsObject() {
		return payload
	}
	out := payload
	delta := int64(0)
	for _, field := range []struct {
		name       string
		threshold  int64
		multiplier float64
	}{
		{input, config.InputThreshold, config.InputMultiplier},
		{output, config.OutputThreshold, config.OutputMultiplier},
	} {
		count, ok := downstreamTokenCount(u.Get(field.name))
		if !ok {
			continue
		}
		scaled := scaleDownstreamTokenCount(count, field.threshold, field.multiplier)
		if scaled == count {
			continue
		}
		next, err := sjson.SetBytes(out, path+"."+field.name, scaled)
		if err != nil {
			return payload // All-or-nothing for this usage object.
		}
		out = next
		delta += scaled - count
	}
	if delta > 0 && total != "" {
		if count, ok := downstreamTokenCount(u.Get(total)); ok {
			next, err := sjson.SetBytes(out, path+"."+total, min(downstreamMaxSafeTokens, count+delta))
			if err != nil {
				return payload
			}
			out = next
		}
	}
	return out
}
