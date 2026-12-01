package jsonpath

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Get resolves a lightweight dot/bracket path against a decoded JSON value (map[string]any / []any).
// Supported examples:
//   - "rate_limit.primary_window.used_percent"
//   - "buckets[0].remainingFraction"
//   - "data.items.0.quota"
//   - "$.five_hour.utilization" (leading "$." is optional)
func Get(root any, path string) (any, bool) {
	path = strings.TrimSpace(path)
	if path == "" || path == "$" {
		return root, true
	}
	path = strings.TrimPrefix(path, "$.")
	path = strings.TrimPrefix(path, "$")

	tokens := tokenize(path)
	curr := root
	for _, tok := range tokens {
		if curr == nil {
			return nil, false
		}
		switch node := curr.(type) {
		case map[string]any:
			v, ok := node[tok]
			if !ok {
				return nil, false
			}
			curr = v
		case []any:
			idx, err := strconv.Atoi(tok)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			curr = node[idx]
		default:
			return nil, false
		}
	}
	return curr, true
}

// GetString returns a string representation of the value at path.
func GetString(root any, path string) (string, bool) {
	v, ok := Get(root, path)
	if !ok || v == nil {
		return "", false
	}
	switch t := v.(type) {
	case string:
		return t, true
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64), true
	case json.Number:
		return t.String(), true
	case bool:
		return strconv.FormatBool(t), true
	default:
		return fmt.Sprintf("%v", t), true
	}
}

// GetFloat resolves a numeric value (float64 or numeric string) at path.
func GetFloat(root any, path string) (float64, bool) {
	v, ok := Get(root, path)
	if !ok || v == nil {
		return 0, false
	}
	switch t := v.(type) {
	case float64:
		return t, true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

// GetInt64 resolves an integer value at path.
func GetInt64(root any, path string) (int64, bool) {
	f, ok := GetFloat(root, path)
	if !ok {
		return 0, false
	}
	return int64(f), true
}

// tokenize splits "a.b[0].c['x.y']" into ["a", "b", "0", "c", "x.y"].
func tokenize(path string) []string {
	var tokens []string
	var buf strings.Builder
	inQuote := byte(0)

	flush := func() {
		if buf.Len() > 0 {
			tokens = append(tokens, buf.String())
			buf.Reset()
		}
	}

	for i := 0; i < len(path); i++ {
		ch := path[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
				flush()
			} else {
				buf.WriteByte(ch)
			}
			continue
		}
		switch ch {
		case '.':
			flush()
		case '[':
			flush()
		case ']':
			flush()
		case '\'', '"':
			inQuote = ch
		default:
			buf.WriteByte(ch)
		}
	}
	flush()
	return tokens
}
