package cms

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// IsBlank reports a value an editor left empty: nil, whitespace, an empty list
// or map, or an empty richtext document.
func IsBlank(value any) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0 || isBlankDocument(v)
	}

	return false
}

func isBlankDocument(doc map[string]any) bool {
	root, _ := doc["root"].(map[string]any)
	children, ok := root["children"].([]any)
	if !ok {
		return false
	}
	for _, p := range children {
		pm, _ := p.(map[string]any)
		if pm["type"] != "paragraph" {
			return false
		}
		inline, ok := pm["children"].([]any)
		if !ok {
			continue
		}
		for _, in := range inline {
			if !isBlankInline(in) {
				return false
			}
		}
	}

	return true
}

func isBlankInline(inline any) bool {
	m, _ := inline.(map[string]any)
	switch m["type"] {
	case "linebreak":
		return true
	case "text":
		text, ok := m["text"]
		if !ok || text == nil {
			return true
		}
		s, ok := text.(string)
		if !ok {
			b, _ := json.Marshal(text)
			s = string(b)
		}

		return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == ' ' }) == ""
	}

	return false
}

// PHPString is PHP's (string) cast of a decoded scalar: "1"/"" for bools, a
// number without a trailing ".0"; false for lists, maps and nil.
func PHPString(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case bool:
		if v {
			return "1", true
		}

		return "", true
	case float64:
		return formatNumber(v), true
	case int:
		return strconv.Itoa(v), true
	case int64:
		return strconv.FormatInt(v, 10), true
	case json.Number:
		return v.String(), true
	}

	return "", false
}

func formatNumber(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatInt(int64(f), 10)
	}

	return strconv.FormatFloat(f, 'f', -1, 64)
}

// Truthy reports a decoded value as true: anything but nil, false, 0, "",
// "0" and an empty list.
func Truthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case float64:
		return v != 0
	case int:
		return v != 0
	case int64:
		return v != 0
	case string:
		return v != "" && v != "0"
	case []any:
		return len(v) > 0
	}

	return true
}

// intValue reads a whole number from a decoded value (a number or a digit string).
func intValue(value any) (int64, bool) {
	switch v := value.(type) {
	case float64:
		if v == math.Trunc(v) {
			return int64(v), true
		}
	case int:
		return int64(v), true
	case int64:
		return v, true
	case json.Number: // the operations' HTTP API decodes with UseNumber
		n, err := v.Int64()

		return n, err == nil
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)

		return n, err == nil
	}

	return 0, false
}

// positiveID is a stored reference: a positive id, as a number or a digit string.
func positiveID(value any) (int64, bool) {
	switch v := value.(type) {
	case float64, int, int64:
		id, ok := intValue(v)

		return id, ok && id > 0
	case string:
		if v == "" || len(v) > 18 {
			return 0, false
		}
		for i := 0; i < len(v); i++ {
			if v[i] < '0' || v[i] > '9' {
				return 0, false
			}
		}
		id, err := strconv.ParseInt(v, 10, 64)

		return id, err == nil && id > 0
	}

	return 0, false
}

func asMap(value any) map[string]any {
	m, _ := value.(map[string]any)

	return m
}

func asString(value any) string {
	s, _ := value.(string)

	return s
}

// orderedValues is a list's items, or a map's values in key order.
func orderedValues(value any) []any {
	switch v := value.(type) {
	case []any:
		return v
	case map[string]any:
		keys := sortedKeys(v)
		out := make([]any, 0, len(keys))
		for _, k := range keys {
			out = append(out, v[k])
		}

		return out
	}

	return nil
}
