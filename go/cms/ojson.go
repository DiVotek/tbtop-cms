package cms

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Object is a JSON object that keeps its keys in insertion order: what
// JSON-LD nodes and other output read by people or agents are built from.
// A plain map serializes its keys sorted.
type Object struct {
	keys   []string
	values map[string]any
}

// Obj builds an Object from key, value pairs: Obj("@type", "WebPage", "name", name).
func Obj(pairs ...any) *Object {
	o := &Object{values: make(map[string]any, len(pairs)/2)}
	for i := 0; i+1 < len(pairs); i += 2 {
		o.Set(pairs[i].(string), pairs[i+1])
	}

	return o
}

// Set adds key at the end, or replaces its value in place.
func (o *Object) Set(key string, value any) *Object {
	if o.values == nil {
		o.values = map[string]any{}
	}
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value

	return o
}

// Get is the value at key.
func (o *Object) Get(key string) (any, bool) {
	v, ok := o.values[key]

	return v, ok
}

// Keys are the keys in order.
func (o *Object) Keys() []string { return o.keys }

// Len is the number of keys.
func (o *Object) Len() int { return len(o.keys) }

// MarshalJSON writes the keys in order, without HTML escaping.
func (o *Object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, key := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := marshal(key)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		v, err := marshal(o.values[key])
		if err != nil {
			return nil, err
		}
		b.Write(v)
	}
	b.WriteByte('}')

	return b.Bytes(), nil
}

// marshal is json.Marshal without HTML escaping and without the trailing newline.
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}

	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// prettyJSON is PHP's json_encode with JSON_PRETTY_PRINT, JSON_UNESCAPED_SLASHES
// and JSON_UNESCAPED_UNICODE: four-space indent.
func prettyJSON(v any) string {
	compact, err := marshal(v)
	if err != nil {
		return ""
	}
	var b bytes.Buffer
	if err := json.Indent(&b, compact, "", "    "); err != nil {
		return ""
	}

	return b.String()
}

// jsonString is a JSON string literal of s (YAML reads it as a quoted scalar).
func jsonString(s string) string {
	b, _ := marshal(s)

	return string(b)
}

// toJSONValue turns any value into decoded JSON (maps, slices, strings,
// float64, bool, nil) through a JSON round trip; *Object becomes a map.
func toJSONValue(v any) (any, error) {
	switch v.(type) {
	case nil, string, bool, float64, map[string]any, []any:
		return v, nil
	}
	raw, err := marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	err = json.Unmarshal(raw, &out)

	return out, err
}

// decodeJSON decodes a stored JSON text; nil for blank or broken text.
func decodeJSON(raw *string) any {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	var out any
	if err := json.Unmarshal([]byte(*raw), &out); err != nil {
		return nil
	}

	return out
}
