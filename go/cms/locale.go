package cms

import (
	"slices"
	"sort"
)

// Locales are the locale being rendered, its fallback (the default locale)
// and every configured locale.
type Locales struct {
	Locale   string
	Fallback string
	All      []string
}

// Pick is the value in Locale, else in Fallback, skipping blanks; else
// whatever is stored there.
func (l Locales) Pick(m map[string]any) any {
	for _, candidate := range []string{l.Locale, l.Fallback} {
		if v, ok := m[candidate]; ok && !IsBlank(v) {
			return v
		}
	}
	for _, candidate := range []string{l.Locale, l.Fallback} {
		if v, ok := m[candidate]; ok && v != nil {
			return v
		}
	}

	return nil
}

// Flatten flattens every locale map in data to one locale. translatable
// lists the dotted paths that are translatable; nil treats every map keyed
// only by locales as one. A port of PHP LocaleFlattener.
func (l Locales) Flatten(data map[string]any, translatable []string) map[string]any {
	all := translatable == nil
	out, _ := l.walk(data, translatable, "", all).(map[string]any)
	if out == nil {
		return map[string]any{}
	}

	return out
}

func (l Locales) walk(data any, paths []string, path string, translatable bool) any {
	switch v := data.(type) {
	case []any:
		if len(v) == 0 {
			return v
		}
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = l.walk(item, paths, path, translatable)
		}

		return out
	case map[string]any:
		if len(v) == 0 {
			return v
		}
		if l.isLocaleMap(v, translatable) {
			return l.Pick(v)
		}
		out := make(map[string]any, len(v))
		for key, value := range v {
			child := key
			if path != "" {
				child = path + "." + key
			}
			out[key] = l.walk(value, paths, child, slices.Contains(paths, child))
		}

		return out
	}

	return data
}

func (l Locales) isLocaleMap(m map[string]any, translatable bool) bool {
	if translatable {
		if _, ok := m[l.Locale]; ok {
			return true
		}
		if _, ok := m[l.Fallback]; ok {
			return true
		}
	}
	for k := range m {
		if !slices.Contains(l.All, k) {
			return false
		}
	}

	return true
}

// text is a translatable column's value in Locale, else Fallback; "" when blank.
func (l Locales) text(m map[string]any) (string, bool) {
	for _, candidate := range []string{l.Locale, l.Fallback} {
		if v, ok := m[candidate]; ok && !IsBlank(v) {
			s, ok := v.(string)

			return s, ok
		}
	}

	return "", false
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	return keys
}
