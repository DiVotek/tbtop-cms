package lang

import (
	"strings"
	"testing"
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

// A host's Messages add a language the cms does not bundle, its missing
// keys reading en, and refuse a key that is no cms string.
func TestAddAddsALanguage(t *testing.T) {
	if err := Add(Messages{"pl": {"forms.submit_failed": "Nie udało się wysłać formularza.", "forms.typo": "x"}}); err == nil || !strings.Contains(err.Error(), `Messages["pl"]["forms.typo"] is not a tbtop-cms string`) {
		t.Fatalf("Add took an unknown key: %v", err)
	}
	if Bundled("pl") != Fallback {
		t.Fatal("a refused Add added its language")
	}
	if err := Add(Messages{"pl": {"forms.submit_failed": "Nie udało się wysłać formularza."}}); err != nil {
		t.Fatal(err)
	}
	if got := T(Bundled("pl"), "forms.submit_failed"); got != "Nie udało się wysłać formularza." {
		t.Errorf("pl = %q", got)
	}
	if got := T(Bundled("pl"), "forms.contact.submit"); got != "Send" {
		t.Errorf("a key pl lacks = %q, want en's", got)
	}
	if got := T("uk", "forms.submit_failed"); got == "Nie udało się wysłać formularza." {
		t.Error("pl leaked into uk")
	}
}
