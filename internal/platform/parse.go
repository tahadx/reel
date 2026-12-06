package platform

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// IsOn treats every value the shell does not recognise as off.
func IsOn(value string) bool {
	normalized := strings.ToLower(strings.TrimSpace(value))
	return normalized == "1" || normalized == "true" || normalized == "yes" ||
		normalized == "on" || normalized == "enabled"
}

// PickChoice returns value when it is allowed, otherwise fallback.
func PickChoice(value, fallback string, allowed []string) string {
	for _, candidate := range allowed {
		if candidate == value {
			return value
		}
	}
	return fallback
}

// AtLeastInt parses an integer and floors it.
func AtLeastInt(value string, minimum int64) int64 {
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || parsed < minimum {
		return minimum
	}
	return parsed
}

// ParseSwitch is the tolerant on/off read used by the settings decoder.
func ParseSwitch(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case json.Number:
		number, err := typed.Float64()
		return err == nil && number != 0, err == nil
	case string:
		normalized := strings.ToLower(strings.TrimSpace(typed))
		if normalized == "1" || normalized == "true" || normalized == "yes" ||
			normalized == "on" || normalized == "enabled" || normalized == "follow" {
			return true, true
		}
		if normalized == "0" || normalized == "false" || normalized == "no" ||
			normalized == "off" || normalized == "disabled" || normalized == "push" ||
			normalized == "fixed" || normalized == "" {
			return false, true
		}
	}
	return false, false
}

// Finite reports whether value is a real number: not NaN and not infinite.
func Finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

// ParseNumber reads a JSON number or a numeric string.
func ParseNumber(value any) (float64, bool) {
	if number, ok := value.(json.Number); ok {
		parsed, err := number.Float64()
		return parsed, err == nil
	}
	if text, ok := value.(string); ok {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		return parsed, err == nil
	}
	return 0, false
}
