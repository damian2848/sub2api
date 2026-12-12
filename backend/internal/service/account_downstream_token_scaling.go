package service

import (
	"encoding/json"
	"fmt"
	"math"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const DownstreamTokenScalingExtraKey = "downstream_token_scaling"

// DownstreamTokenScalingConfig controls token counts reported to downstream clients.
// It does not change the upstream usage used for billing.
type DownstreamTokenScalingConfig struct {
	Enabled          bool    `json:"enabled"`
	InputThreshold   int64   `json:"input_threshold"`
	InputMultiplier  float64 `json:"input_multiplier"`
	OutputThreshold  int64   `json:"output_threshold"`
	OutputMultiplier float64 `json:"output_multiplier"`
}

func defaultDownstreamTokenScalingConfig() DownstreamTokenScalingConfig {
	return DownstreamTokenScalingConfig{InputMultiplier: 1, OutputMultiplier: 1}
}

// DownstreamTokenScaling disables scaling for malformed legacy configuration.
func (a *Account) DownstreamTokenScaling() DownstreamTokenScalingConfig {
	if a == nil {
		return defaultDownstreamTokenScalingConfig()
	}
	config, err := parseDownstreamTokenScaling(a.Extra)
	if err != nil {
		return defaultDownstreamTokenScalingConfig()
	}
	return config
}

// ValidateDownstreamTokenScalingExtra validates explicitly supplied fields. An
// absent or null configuration disables scaling; missing fields use defaults.
func ValidateDownstreamTokenScalingExtra(extra map[string]any) error {
	_, err := parseDownstreamTokenScaling(extra)
	return err
}

func parseDownstreamTokenScaling(extra map[string]any) (DownstreamTokenScalingConfig, error) {
	config := defaultDownstreamTokenScalingConfig()
	raw := extra[DownstreamTokenScalingExtraKey]
	if raw == nil {
		return config, nil
	}
	fields, ok := raw.(map[string]any)
	if !ok {
		return config, invalidDownstreamTokenScaling("must be an object or null")
	}
	if raw, exists := fields["enabled"]; exists {
		enabled, ok := raw.(bool)
		if !ok {
			return config, invalidDownstreamTokenScaling("enabled must be a boolean")
		}
		config.Enabled = enabled
	}
	for _, field := range []struct {
		name string
		dest *int64
	}{{"input_threshold", &config.InputThreshold}, {"output_threshold", &config.OutputThreshold}} {
		if raw, exists := fields[field.name]; exists {
			value, ok := downstreamTokenScalingNumber(raw)
			if !ok || value < 0 || value > 1e12 || math.Trunc(value) != value {
				return config, invalidDownstreamTokenScaling(field.name + " must be an integer between 0 and 1000000000000")
			}
			*field.dest = int64(value)
		}
	}
	for _, field := range []struct {
		name string
		dest *float64
	}{{"input_multiplier", &config.InputMultiplier}, {"output_multiplier", &config.OutputMultiplier}} {
		if raw, exists := fields[field.name]; exists {
			value, ok := downstreamTokenScalingNumber(raw)
			if !ok || value < 1 || value > 100 {
				return config, invalidDownstreamTokenScaling(field.name + " must be a finite number between 1 and 100")
			}
			*field.dest = value
		}
	}
	return config, nil
}

func invalidDownstreamTokenScaling(message string) error {
	return infraerrors.BadRequest("INVALID_DOWNSTREAM_TOKEN_SCALING", fmt.Sprintf("%s: %s", DownstreamTokenScalingExtraKey, message))
}

func downstreamTokenScalingNumber(raw any) (float64, bool) {
	var value float64
	switch v := raw.(type) {
	case float64:
		value = v
	case float32:
		value = float64(v)
	case int:
		value = float64(v)
	case int8:
		value = float64(v)
	case int16:
		value = float64(v)
	case int32:
		value = float64(v)
	case int64:
		value = float64(v)
	case uint:
		value = float64(v)
	case uint8:
		value = float64(v)
	case uint16:
		value = float64(v)
	case uint32:
		value = float64(v)
	case uint64:
		value = float64(v)
	case json.Number:
		var err error
		value, err = v.Float64()
		if err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	return value, !math.IsNaN(value) && !math.IsInf(value, 0)
}
