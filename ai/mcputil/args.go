package mcputil

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

func GetStringArg(args map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := args[key].(string); ok {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func GetTimeArg(args map[string]any, keys ...string) time.Time {
	for _, key := range keys {
		switch value := args[key].(type) {
		case time.Time:
			return value
		case string:
			if value == "" {
				continue
			}
			// Accept both RFC3339 and RFC3339Nano
			if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
				return parsed
			}
			if parsed, err := time.Parse(time.RFC3339, value); err == nil {
				return parsed
			}
		}
	}
	return time.Time{}
}

func AsString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		return string(t)
	case fmt.Stringer:
		return t.String()
	case float64:
		// Common for JSON numbers.
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case uint64:
		return strconv.FormatUint(t, 10)
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return strings.TrimSpace(fmt.Sprintf("%v", t))
	}
}

func AsBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(t))
		return err == nil && b
	default:
		return false
	}
}

func AsBoolOrDefault(args map[string]any, defaultValue bool, keys ...string) bool {
	for _, key := range keys {
		if val, ok := args[key]; ok {
			return AsBool(val)
		}
	}
	return defaultValue
}

func AsInt(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(t))
		if err == nil {
			return i
		}
		return 0
	default:
		return 0
	}
}

func asIntStrict(v any) (int, error) {
	switch t := v.(type) {
	case int:
		return t, nil
	case int64:
		return int(t), nil
	case float64:
		return int(t), nil
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(t))
		if err != nil {
			return 0, err
		}
		return i, nil
	default:
		return 0, fmt.Errorf("expected integer, got %T", v)
	}
}

// AsIntOrDefault returns the first present key in args as a positive integer, or defaultValue when absent.
// Present but invalid or non-positive values return an error (distinct from absent).
func AsIntOrDefault(args map[string]any, defaultValue int, keys ...string) (int, error) {
	for _, key := range keys {
		val, ok := args[key]
		if !ok {
			continue
		}
		parsed, err := asIntStrict(val)
		if err != nil {
			return 0, fmt.Errorf("bad request, cannot parse query parameter %q: %v", key, err)
		}
		if parsed <= 0 {
			return 0, fmt.Errorf("bad request, query parameter %q must be a positive integer", key)
		}
		return parsed, nil
	}
	return defaultValue, nil
}

func GetStringOrDefault(args map[string]any, defaultValue string, keys ...string) string {
	value := GetStringArg(args, keys...)
	if value != "" {
		return value
	}
	return defaultValue
}
