// Package lang holds the cms UI strings: the PHP package's resources/lang,
// copied to {locale}.json by go/bin/sync-lang, looked up as "file.key.sub"
// (PHP's "tbtop-cms::file.key.sub"). laravel-go has no translator, so this is
// a small one: [T], [With] and [Choice]. A missing key falls back to en, then
// to the key itself.
package lang

import (
	"embed"
	"encoding/json"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Fallback is the locale every lookup falls back to.
const Fallback = "en"

//go:embed *.json
var files embed.FS

var catalogs = sync.OnceValue(func() map[string]map[string]any {
	out := map[string]map[string]any{}
	entries, _ := files.ReadDir(".")
	for _, e := range entries {
		locale := strings.TrimSuffix(e.Name(), ".json")
		if locale == "go" {
			continue
		}
		out[locale] = read(e.Name())
	}
	// Strings only the Go port has, merged over the synced catalogs:
	// {locale: {file: {...}}}.
	for locale, extra := range read("go.json") {
		if m, ok := extra.(map[string]any); ok {
			if out[locale] == nil {
				out[locale] = map[string]any{}
			}
			merge(out[locale], m)
		}
	}

	return out
})

func read(name string) map[string]any {
	raw, err := files.ReadFile(path.Clean(name))
	if err != nil {
		panic("tbtop-cms lang: " + err.Error())
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		panic("tbtop-cms lang: " + name + ": " + err.Error())
	}

	return m
}

func merge(into, from map[string]any) {
	for key, value := range from {
		if sub, ok := value.(map[string]any); ok {
			if target, ok := into[key].(map[string]any); ok {
				merge(target, sub)

				continue
			}
		}
		into[key] = value
	}
}

// Locales are the locales with bundled strings, sorted.
func Locales() []string {
	var out []string
	for locale := range catalogs() {
		out = append(out, locale)
	}
	slices.Sort(out)

	return out
}

// Bundled is locale when it has bundled strings, else Fallback.
func Bundled(locale string) string {
	if _, ok := catalogs()[locale]; ok {
		return locale
	}

	return Fallback
}

func lookup(locale, key string) (string, bool) {
	var node any = catalogs()[locale]
	for _, part := range strings.Split(key, ".") {
		m, ok := node.(map[string]any)
		if !ok {
			return "", false
		}
		node = m[part]
	}
	s, ok := node.(string)

	return s, ok
}

// Has reports whether locale (or the fallback) has a string for key.
func Has(locale, key string) bool {
	_, ok := line(locale, key)

	return ok
}

func line(locale, key string) (string, bool) {
	if s, ok := lookup(locale, key); ok {
		return s, true
	}

	return lookup(Fallback, key)
}

// T is the string for key in locale ("pages.actions.save"); the key itself
// when no locale has it.
func T(locale, key string) string {
	if s, ok := line(locale, key); ok {
		return s
	}

	return key
}

// With is T with Laravel's :name placeholders filled from pairs
// (name, value, name, value...): :Name capitalizes, :NAME upper-cases.
func With(locale, key string, pairs ...string) string {
	return Fill(T(locale, key), pairs...)
}

// Choice is Laravel's trans_choice: the plural form of key for count (forms
// split by |; the first whose {n} / [a,b] condition matches, else the one the
// locale's plural rule picks), :count filled in with the other pairs.
func Choice(locale, key string, count int64, pairs ...string) string {
	raw, ok := line(locale, key)
	if !ok {
		return key
	}

	return Pick(raw, locale, count, pairs...)
}

// Pick is trans_choice on a line of another package's own dictionary
// ("one item|:count items|:count items"): the form for count in locale's
// plural rule, or the first whose {n} / [a,b] condition matches, :count
// filled in with the other pairs.
//
//	lang.Pick(shopLine, "uk", 3) // "3 товари"
func Pick(raw, locale string, count int64, pairs ...string) string {
	forms := strings.Split(raw, "|")
	for i := range forms {
		forms[i] = strings.TrimSpace(forms[i])
	}
	form := ""
	found := false
	for _, f := range forms {
		if matches, rest, ok := interval(f); ok && matches(count) {
			form, found = rest, true

			break
		}
	}
	if !found {
		plain := make([]string, len(forms))
		for i, f := range forms {
			plain[i] = f
			if _, rest, ok := interval(f); ok {
				plain[i] = rest
			}
		}
		idx := pluralIndex(locale, count)
		if idx >= len(plain) {
			idx = len(plain) - 1
		}
		form = plain[idx]
	}

	return Fill(form, append([]string{"count", strconv.FormatInt(count, 10)}, pairs...)...)
}

func interval(form string) (func(int64) bool, string, bool) {
	if form == "" || (form[0] != '{' && form[0] != '[') {
		return nil, "", false
	}
	closer := byte('}')
	if form[0] == '[' {
		closer = ']'
	}
	end := strings.IndexByte(form, closer)
	if end < 0 {
		return nil, "", false
	}
	inside, rest := form[1:end], strings.TrimLeft(form[end+1:], " \t")
	if form[0] == '{' {
		var set []int64
		for _, n := range strings.Split(inside, ",") {
			if v, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
				set = append(set, v)
			}
		}

		return func(n int64) bool { return slices.Contains(set, n) }, rest, true
	}
	lowText, highText, ok := strings.Cut(inside, ",")
	if !ok {
		return nil, "", false
	}
	bound := func(text string) (int64, bool) {
		v, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)

		return v, err == nil
	}
	low, hasLow := bound(lowText)
	high, hasHigh := bound(highText)

	return func(n int64) bool { return (!hasLow || n >= low) && (!hasHigh || n <= high) }, rest, true
}

// pluralIndex is Laravel's MessageSelector rule for the bundled locales.
func pluralIndex(locale string, n int64) int {
	if n < 0 {
		n = -n
	}
	switch locale {
	case "uk", "ru", "be":
		m10, m100 := n%10, n%100
		switch {
		case m10 == 1 && m100 != 11:
			return 0
		case m10 >= 2 && m10 <= 4 && (m100 < 12 || m100 > 14):
			return 1
		}

		return 2
	}
	if n != 1 {
		return 1
	}

	return 0
}

// Fill fills :name placeholders from pairs, longest names first so :count
// never eats :counter.
func Fill(line string, pairs ...string) string {
	type pair struct{ name, value string }
	var list []pair
	for i := 0; i+1 < len(pairs); i += 2 {
		list = append(list, pair{pairs[i], pairs[i+1]})
	}
	slices.SortStableFunc(list, func(a, b pair) int { return len(b.name) - len(a.name) })
	for _, p := range list {
		line = strings.ReplaceAll(line, ":"+strings.ToUpper(p.name), strings.ToUpper(p.value))
		line = strings.ReplaceAll(line, ":"+capitalize(p.name), capitalize(p.value))
		line = strings.ReplaceAll(line, ":"+p.name, p.value)
	}

	return line
}

func capitalize(text string) string {
	r, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}

	return string(unicode.ToUpper(r)) + text[size:]
}
