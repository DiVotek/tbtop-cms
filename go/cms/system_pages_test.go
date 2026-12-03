package cms

import (
	"strings"
	"testing"
)

// A host system page needs a valid, unique key and a registered layout; one
// with a built-in key replaces that page in place, an error page staying
// unindexed and without a URL.
func TestHostSystemPagesAreChecked(t *testing.T) {
	for name, c := range map[string]struct {
		pages []SystemPage
		want  string
	}{
		"a bad key":         {[]SystemPage{{Key: "Cart"}}, `key "Cart" must match`},
		"a duplicate":       {[]SystemPage{{Key: "cart"}, {Key: "cart"}}, "[cart] is already registered"},
		"an unknown layout": {[]SystemPage{{Key: "cart", Layout: "checkout"}}, "names layout [checkout]"},
	} {
		if _, err := build(Config{SystemPages: c.pages}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}

	c, err := build(Config{SystemPages: []SystemPage{{Key: "cart", Name: "Cart"}, {Key: "error_4xx", Name: "Lost"}}})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, p := range c.systemPages {
		keys = append(keys, p.Key)
	}
	if strings.Join(keys, ",") != "home,error_4xx,error_5xx,cart" {
		t.Errorf("keys = %v", keys)
	}
	if lost := c.systemPages[1]; lost.Name != "Lost" || lost.errorClass != "4xx" || !lost.NoURL || !lost.NoIndex || lost.Type != "page" {
		t.Errorf("error_4xx = %+v", lost)
	}
}

// A system page whose type needs a parent cannot be created: doctor names it.
func TestASystemPageUnderAParentIsInvalid(t *testing.T) {
	c, err := build(Config{PageTypes: DefaultPageTypes(), SystemPages: []SystemPage{{Key: "news", Type: "article"}, {Key: "shop", Type: "store"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.InvalidSystemPages(), "; "); got != "news → article; shop → store" {
		t.Errorf("invalid = %q", got)
	}
}
