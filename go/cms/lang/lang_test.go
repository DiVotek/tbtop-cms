package lang

import (
	"context"
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

// Pick is trans_choice on another package's line: Laravel's plural rule of
// the locale, or an explicit {n} / [a,b] form first.
func TestPickIsTransChoice(t *testing.T) {
	uk := ":count товар|:count товари|:count товарів"
	for count, want := range map[int64]string{1: "1 товар", 3: "3 товари", 5: "5 товарів", 11: "11 товарів", 21: "21 товар", 22: "22 товари", 112: "112 товарів"} {
		if got := Pick(uk, "uk", count); got != want {
			t.Errorf("uk %d = %q, want %q", count, got, want)
		}
	}
	en := "{0} No items|[1,1] One item|[2,*] :count items for :name"
	for count, want := range map[int64]string{0: "No items", 1: "One item", 7: "7 items for Ada"} {
		if got := Pick(en, "en", count, "name", "Ada"); got != want {
			t.Errorf("en %d = %q, want %q", count, got, want)
		}
	}
}

// Polish has three forms: one, few (2-4 but not 12-14) and many.
func TestPickHasThePolishRule(t *testing.T) {
	pl := ":count produkt|:count produkty|:count produktów"
	for count, want := range map[int64]string{1: "1 produkt", 2: "2 produkty", 4: "4 produkty", 5: "5 produktów", 12: "12 produktów", 14: "14 produktów", 22: "22 produkty", 25: "25 produktów", 112: "112 produktów"} {
		if got := Pick(pl, "pl", count); got != want {
			t.Errorf("pl %d = %q, want %q", count, got, want)
		}
	}
	if got := Pick(":count produkt|:count produkty|:count produktów", "pl-PL", 3); got != "3 produkty" {
		t.Errorf("pl-PL 3 = %q, want the Polish rule", got)
	}
}

// Check names every tbtop-cms:: line of a host's files that is no cms string;
// other lines are the host's own.
func TestCheckNamesAnUnknownCmsKey(t *testing.T) {
	host := fstest.MapFS{
		"pl.json": {Data: []byte(`{"tbtop-cms::forms.submit_failed": "Nie udało się.", "tbtop-cms::forms.typo": "x", "Dashboard": "Pulpit"}`)},
	}
	err := Check(host)
	if err == nil || !strings.Contains(err.Error(), `pl.json: "tbtop-cms::forms.typo" is not a string of tbtop-cms`) || strings.Contains(err.Error(), "submit_failed") {
		t.Fatalf("Check = %v", err)
	}
	if err := Check(fstest.MapFS{"uk.json": {Data: []byte(`{"tbtop-cms::forms.submit_failed": "x"}`)}}); err != nil {
		t.Fatal(err)
	}
}

// Files are the bundled strings as flat tbtop-cms:: lines; without an application
// a lookup reads them, its missing keys en's.
func TestFilesAreTheBundledStrings(t *testing.T) {
	raw, err := fs.ReadFile(Files(), "uk.json")
	if err != nil {
		t.Fatal(err)
	}
	var lines map[string]string
	if err := json.Unmarshal(raw, &lines); err != nil {
		t.Fatal(err)
	}
	if lines["tbtop-cms::forms.submit_failed"] != T(nil, "uk", "forms.submit_failed") || lines["tbtop-cms::forms.submit_failed"] == "" {
		t.Errorf("uk.json forms.submit_failed = %q", lines["tbtop-cms::forms.submit_failed"])
	}
	if got := T(context.Background(), "pl", "forms.contact.submit"); got != "Send" {
		t.Errorf("pl without an application = %q, want en's", got)
	}
	if got := T(nil, "uk", "forms.typo"); got != "forms.typo" {
		t.Errorf("an unknown key = %q", got)
	}
}
