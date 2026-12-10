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

	c, err := build(Config{PageTypes: DefaultPageTypes(), SchemaTypes: DefaultSchemaTypes(), SystemPages: []SystemPage{{Key: "cart", Name: "Cart"}, {Key: "error_4xx", Name: "Lost"}}})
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

// A host system page that cms:system-pages could never create refuses the
// start: its type is not registered or needs a parent, or its subtype is
// not one of that type.
func TestAHostSystemPageNeedsACreatableType(t *testing.T) {
	for name, c := range map[string]struct {
		page SystemPage
		want string
	}{
		"an unknown type":       {SystemPage{Key: "shop", Type: "store"}, "[shop] names page type [store], which is not registered"},
		"a type under a parent": {SystemPage{Key: "news", Type: "article"}, "[news] names page type [article], which needs a parent"},
		"an unknown subtype":    {SystemPage{Key: "home", Subtype: "campaign"}, "[home] names subtype [campaign], which is not a registered subtype of [page]"},
	} {
		if _, err := build(Config{PageTypes: DefaultPageTypes(), SchemaTypes: DefaultSchemaTypes(), SystemPages: []SystemPage{c.page}}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}

// A built-in page whose type is missing still starts: doctor names it, as PHP.
func TestABuiltInSystemPageWithoutItsTypeIsInvalid(t *testing.T) {
	c, err := build(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.InvalidSystemPages(), "; "); got != "home → page; error_4xx → page; error_5xx → page" {
		t.Errorf("invalid = %q", got)
	}
}

type cartType struct{ BasicPage }

func (cartType) Key() string { return "cart" }

type sharedCategory struct{ CategoryType }

func (sharedCategory) SystemOnly() bool { return false }

// A type a system page names is kept for it, except "page" and a type that
// says it is shared; an explicit SystemOnly wins.
func TestASystemPagesTypeIsSystemOnly(t *testing.T) {
	types := append(DefaultPageTypes(), cartType{})
	c, err := build(Config{PageTypes: types, SchemaTypes: DefaultSchemaTypes(), SystemPages: []SystemPage{
		{Key: "cart", Name: "Cart", Type: "cart"},
		{Key: "search", Name: "Search"},
		{Key: "blog", Name: "Blog", Type: "category"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]bool{"cart": true, "page": false, "category": true, "article": false} {
		if got := c.systemOnly(key); got != want {
			t.Errorf("systemOnly(%s) = %v, want %v", key, got, want)
		}
	}

	types[1] = sharedCategory{}
	c, err = build(Config{PageTypes: types, SchemaTypes: DefaultSchemaTypes(), SystemPages: []SystemPage{{Key: "blog", Name: "Blog", Type: "category"}}})
	if err != nil {
		t.Fatal(err)
	}
	if c.systemOnly("category") {
		t.Error("a shared category is system-only")
	}
}
