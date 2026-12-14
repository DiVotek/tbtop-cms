// Package lang holds the cms UI strings: the PHP package's resources/lang,
// copied to {locale}.json by go/bin/sync-lang, looked up as "file.key.sub".
// laravel-go has no translator, so this is a small one: [T], [With] and
// [Choice]. A missing key falls back to en, then to the key itself.
package lang

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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

// Messages are a host's strings over the bundled ones, by locale and
// dotted key: Messages{"pl": {"forms.submit_failed": "Nie udało się wysłać formularza."}}.
// A locale no file bundles adds a language; its missing keys read en.
type Messages map[string]map[string]string

var (
	overrides   atomic.Pointer[Messages]
	overridesMu sync.Mutex
)

// Add puts messages over the bundled strings for every later lookup in the
// process, as Laravel's Lang::addLines does: the cms's Config.Messages. Each
// call adds to the earlier ones, a key given again takes the later text. It
// refuses a key that is no bundled string, naming it, and adds none then.
func Add(messages Messages) error {
	var errs []string
	for locale, lines := range messages {
		for key := range lines {
			if _, ok := bundled(Fallback, key); !ok {
				errs = append(errs, fmt.Sprintf("Messages[%q][%q] is not a tbtop-cms string", locale, key))
			}
		}
	}
	if len(errs) > 0 {
		slices.Sort(errs)

		return errors.New(strings.Join(errs, "; "))
	}
	if len(messages) == 0 {
		return nil
	}
	overridesMu.Lock()
	defer overridesMu.Unlock()
	next := Messages{}
	for locale, lines := range overridden() {
		next[locale] = maps.Clone(lines)
	}
	for locale, lines := range messages {
		if next[locale] == nil {
			next[locale] = map[string]string{}
		}
		maps.Copy(next[locale], lines)
	}
	overrides.Store(&next)

	return nil
}

func overridden() Messages {
	if m := overrides.Load(); m != nil {
		return *m
	}

	return nil
}

// Locales are the locales with bundled or host strings, sorted.
func Locales() []string {
	var out []string
	for locale := range catalogs() {
		out = append(out, locale)
	}
	for locale := range overridden() {
		if !slices.Contains(out, locale) {
			out = append(out, locale)
		}
	}
	slices.Sort(out)

	return out
}

// Bundled is locale when it has bundled or host strings, else Fallback.
func Bundled(locale string) string {
	if _, ok := catalogs()[locale]; ok {
		return locale
	}
	if _, ok := overridden()[locale]; ok {
		return locale
	}

	return Fallback
}

func lookup(locale, key string) (string, bool) {
	if s, ok := overridden()[locale][key]; ok {
		return s, true
	}

	return bundled(locale, key)
}

func bundled(locale, key string) (string, bool) {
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

// pluralIndex is Laravel's MessageSelector rule of locale (its language
// subtag): one form, two, or the Slavic and Baltic three; any other is en's.
func pluralIndex(locale string, n int64) int {
	if n < 0 {
		n = -n
	}
	base, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(locale), "_", "-"), "-")
	m10, m100 := n%10, n%100
	few := m10 >= 2 && m10 <= 4
	switch base {
	case "az", "id", "ja", "ka", "km", "ko", "ms", "th", "tr", "vi", "zh":
		return 0
	case "am", "fil", "fr", "hi", "hy", "ln", "mg", "ti", "wa":
		return boolIndex(n > 1)
	case "be", "bs", "hr", "ru", "sh", "sr", "uk":
		return threeForms(m10 == 1 && m100 != 11, few && (m100 < 10 || m100 >= 20))
	case "cs", "sk":
		return threeForms(n == 1, n >= 2 && n <= 4)
	case "pl":
		return threeForms(n == 1, few && (m100 < 12 || m100 > 14))
	case "lt":
		return threeForms(m10 == 1 && m100 != 11, m10 >= 2 && (m100 < 10 || m100 >= 20))
	case "lv":
		return threeForms(n == 0, m10 == 1 && m100 != 11)
	case "ro":
		return threeForms(n == 1, n == 0 || (m100 > 0 && m100 < 20))
	case "sl":
		switch m100 {
		case 1:
			return 0
		case 2:
			return 1
		case 3, 4:
			return 2
		}

		return 3
	}

	return boolIndex(n != 1)
}

// threeForms is 0 when one, 1 when few, else 2.
func threeForms(one, few bool) int {
	switch {
	case one:
		return 0
	case few:
		return 1
	}

	return 2
}

func boolIndex(b bool) int {
	if b {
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
