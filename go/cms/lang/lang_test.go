package lang

import "testing"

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
