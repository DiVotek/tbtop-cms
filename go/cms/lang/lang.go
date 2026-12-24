// Package lang holds the cms UI strings, one {locale}.json per language
// ({file: {key: ...}}), looked up as "file.key.sub" in laravel-go's
// translations (go.laravel.com/lang) under the [Prefix] "tbtop-cms::". The cms
// registers its files with app.Translations, so a host words a cms string,
// or adds a language, in its own lang/{locale}.json:
//
//	{"tbtop-cms::forms.submit_failed": "Nie udało się wysłać formularza."}
//
// A lookup reads the host's line in the locale, else the cms's, else
// APP_FALLBACK_LOCALE's, else en's, else the key itself. [T], [With] and
// [Choice] take the context whose application holds the translations;
// one without an application reads only the cms's own files.
package lang

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing/fstest"
	"unicode"
	"unicode/utf8"

	"github.com/DiVotek/tbtop/packages/go/admin"
	fwlang "go.laravel.com/lang"
)

// Fallback is the locale every lookup falls back to.
const Fallback = "en"

// Prefix starts every cms key in an application's translation files.
const Prefix = "tbtop-cms::"

// AdminPrefix starts a key of the admin's own catalog
// ("tbtop-admin::action.save"): the cms shows the admin's words for the
// actions and states every page shares instead of keeping its own.
const AdminPrefix = "tbtop-admin::"

//go:embed *.json
var files embed.FS

var catalogs = sync.OnceValue(func() map[string]map[string]any {
	out := map[string]map[string]any{}
	entries, _ := files.ReadDir(".")
	for _, e := range entries {
		out[strings.TrimSuffix(e.Name(), ".json")] = read(e.Name())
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

// Files are the cms's strings as laravel-go translation files, one
// {locale}.json of "tbtop-cms::file.key" lines each: what the cms registers with
// app.Translations.
func Files() fs.FS {
	return translationFiles()
}

var translationFiles = sync.OnceValue(func() fs.FS {
	out := fstest.MapFS{}
	for locale, catalog := range catalogs() {
		flat := map[string]string{}
		flatten(catalog, "", flat)
		raw, err := json.Marshal(flat)
		if err != nil {
			panic("tbtop-cms lang: " + err.Error())
		}
		out[locale+".json"] = &fstest.MapFile{Data: raw}
	}

	return out
})

func flatten(node map[string]any, prefix string, out map[string]string) {
	for key, value := range node {
		switch v := value.(type) {
		case string:
			out[Prefix+prefix+key] = v
		case map[string]any:
			flatten(v, prefix+key+".", out)
		}
	}
}

// Check reports every "tbtop-cms::" line of an application's translation files
// (lang/*.json, the fs.FS given to laravel.Options.Translations) whose key
// is no cms string, naming its file: a host's test catches a typo the
// translations would show as the cms's own text.
//
//	func TestTranslations(t *testing.T) {
//		if err := cmslang.Check(lang.Files); err != nil {
//			t.Fatal(err)
//		}
//	}
func Check(fsys fs.FS) error {
	return CheckPrefix(fsys, Prefix, func(key string) bool {
		_, ok := bundled(Fallback, key)

		return ok
	})
}

// CheckPrefix is [Check] for another package's prefix ("ecom::"): known
// says whether a key, without the prefix, is one of its strings.
func CheckPrefix(fsys fs.FS, prefix string, known func(key string) bool) error {
	names, err := fs.Glob(fsys, "*.json")
	if err != nil {
		return err
	}
	var errs []error
	for _, name := range names {
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		var lines map[string]any
		if err := json.Unmarshal(raw, &lines); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		for _, key := range slices.Sorted(maps.Keys(lines)) {
			if rest, ok := strings.CutPrefix(key, prefix); ok && !known(rest) {
				errs = append(errs, fmt.Errorf("%s: %q is not a string of %s", name, key, strings.TrimSuffix(prefix, "::")))
			}
		}
	}

	return errors.Join(errs...)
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

// Translated is text in locale from the application ctx carries: the host's
// line, else a package's, else APP_FALLBACK_LOCALE's. ok is false when no
// file has it, or ctx carries no application.
func Translated(ctx context.Context, locale, text string) (line string, ok bool) {
	if ctx == nil {
		return "", false
	}
	defer func() {
		// lang.Get panics on a context without an application
		if recover() != nil {
			line, ok = "", false
		}
	}()
	line = fwlang.Get(fwlang.WithLocale(ctx, locale), text)

	return line, line != text
}

// Has reports whether locale (or the fallback) has a string for key.
func Has(ctx context.Context, locale, key string) bool {
	_, ok := lookup(ctx, locale, key)

	return ok
}

func lookup(ctx context.Context, locale, key string) (string, bool) {
	if rest, ok := strings.CutPrefix(key, AdminPrefix); ok {
		if s, ok := Translated(ctx, locale, key); ok {
			return s, true
		}
		// no application: the admin's embedded catalog
		s := (&admin.Ctx{Locale: locale}).Trans(rest)

		return s, s != rest
	}
	if _, known := bundled(Fallback, key); !known {
		return "", false
	}
	if s, ok := Translated(ctx, locale, Prefix+key); ok {
		return s, true
	}
	if s, ok := bundled(locale, key); ok {
		return s, true
	}

	return bundled(Fallback, key)
}

// T is the string for key in locale ("pages.actions.publish", or the
// admin's "tbtop-admin::action.save"); the key itself
// when no locale has it.
func T(ctx context.Context, locale, key string) string {
	if s, ok := lookup(ctx, locale, key); ok {
		return s
	}

	return key
}

// With is T with Laravel's :name placeholders filled from pairs
// (name, value, name, value...): :Name capitalizes, :NAME upper-cases.
func With(ctx context.Context, locale, key string, pairs ...string) string {
	return Fill(T(ctx, locale, key), pairs...)
}

// Choice is Laravel's trans_choice: the plural form of key for count (forms
// split by |; the first whose {n} / [a,b] condition matches, else the one the
// locale's plural rule picks), :count filled in with the other pairs.
func Choice(ctx context.Context, locale, key string, count int64, pairs ...string) string {
	raw, ok := lookup(ctx, locale, key)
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
