package cms

import (
	"strings"
	"testing"
)

func startError(cfg Config) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg, _ = r.(string)
		}
	}()
	New(cfg)

	return ""
}

func TestHostDictionariesMustHaveTheSameKeys(t *testing.T) {
	msg := startError(Config{Lang: map[string]Lang{
		"uk": {"site.price_from": "від :sum", "site.call": "Дзвінок"},
		"en": {"site.call": "Call"},
	}})
	if !strings.Contains(msg, `"site.price_from"`) || !strings.Contains(msg, `"en"`) {
		t.Fatalf("the start error should name the key and the language, got %q", msg)
	}
	if msg := startError(Config{Lang: map[string]Lang{"en": {"pages.types.page": "Page"}}}); !strings.Contains(msg, `"pages.types.page"`) {
		t.Fatalf("a cms key in the host dictionary should stop the start, got %q", msg)
	}
	if msg := startError(Config{Lang: map[string]Lang{"en": {"a.b": "a.c", "a.c": "C"}}}); !strings.Contains(msg, `"a.b"`) {
		t.Fatalf("a text that is a key should stop the start, got %q", msg)
	}
	if msg := startError(Config{Lang: map[string]Lang{"en": {}, "uk": {}}}); msg != "" {
		t.Fatalf("empty dictionaries are fine, got %q", msg)
	}
	if msg := startError(Config{}); msg != "" {
		t.Fatalf("no dictionaries are fine, got %q", msg)
	}
}

func TestRcTFillsPlaceholdersAndFallsBack(t *testing.T) {
	site := New(Config{Lang: map[string]Lang{
		"uk": {"site.price_from": "від :sum", "site.call": "Дзвінок"},
		"en": {"site.price_from": "from :sum", "site.call": "Call"},
	}})
	rc := func(locale, fallback string) *ResolveContext {
		return &ResolveContext{site: site, Locales: Locales{Locale: locale, Fallback: fallback}}
	}
	for _, tc := range []struct{ locale, fallback, key, want string }{
		{"uk", "en", "site.price_from", "від 100"},
		{"en", "uk", "site.price_from", "from 100"},
		{"de", "uk", "site.price_from", "від 100"}, // a site language without a dictionary
		{"uk", "en", "site.missing", "site.missing"},
		{"uk", "en", "plain text :sum", "plain text 100"},
	} {
		if got := rc(tc.locale, tc.fallback).T(tc.key, "sum", "100"); got != tc.want {
			t.Errorf("%s/%s T(%q) = %q, want %q", tc.locale, tc.fallback, tc.key, got, tc.want)
		}
	}
	if got := site.T("de", "site.call"); got != "Call" {
		t.Errorf("site.T in a locale without a dictionary = %q, want the panel default's", got)
	}
}
