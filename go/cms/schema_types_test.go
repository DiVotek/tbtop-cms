package cms

import (
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms/mdtext"
)

type publicationType struct{}

func (publicationType) Key() string                  { return "publication" }
func (publicationType) Fields(*admin.S) []admin.Node { return nil }
func (publicationType) SchemaTypes() []string        { return []string{"Article", "Publication"} }

type publicationSchema struct{ WebPageSchema }

// The cms registers no page type: the stock ones are a recipe the host lists.
func TestNoPageTypeIsRegisteredByTheCms(t *testing.T) {
	c, err := build(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.typeOrder) != 0 {
		t.Errorf("types = %v, want none", c.typeOrder)
	}
	c, err = build(Config{PageTypes: DefaultPageTypes()})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.typeOrder, ","); got != "page,category,article" {
		t.Errorf("types = %s", got)
	}
}

// A page type listing a schema type no one registers fails the start (PHP
// only warns in doctor and publishes the next known key).
func TestAnUnknownSchemaKeyFailsTheStart(t *testing.T) {
	_, err := build(Config{PageTypes: []PageType{publicationType{}}})
	if err == nil || !strings.Contains(err.Error(), "Page type [publication] lists schema type [Publication], which is not registered") {
		t.Fatalf("err = %v", err)
	}
	if _, err := build(Config{PageTypes: []PageType{publicationType{}}, SchemaTypes: []SchemaType{publicationSchema{"Publication"}}}); err != nil {
		t.Fatal(err)
	}
}

// A host schema type with a stock key replaces it; twice among the host's
// own is refused, as an empty key is.
func TestHostSchemaTypesReplaceAStockOneButNotEachOther(t *testing.T) {
	c, err := build(Config{SchemaTypes: []SchemaType{publicationSchema{"Article"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.schemaTypes["Article"].(publicationSchema); !ok {
		t.Errorf("Article = %T", c.schemaTypes["Article"])
	}
	for _, types := range [][]SchemaType{
		{publicationSchema{"Publication"}, WebPageSchema("Publication")},
		{WebPageSchema(" ")},
	} {
		if _, err := build(Config{SchemaTypes: types}); err == nil {
			t.Errorf("%v: no error", types)
		}
	}
}

func TestAbsoluteIsLaravelsURLTo(t *testing.T) {
	for in, want := range map[string]string{
		"/kejsy/acme/":       "https://a.test/kejsy/acme",
		"kejsy":              "https://a.test/kejsy",
		"/":                  "https://a.test",
		"/search?q=a/b":      "https://a.test/search?q=a/b",
		"#top":               "#top",
		"//cdn.test/x":       "//cdn.test/x",
		"https://b.test/":    "https://b.test/",
		"mailto:hi@a.test":   "mailto:hi@a.test",
		"tel:+380":           "tel:+380",
		"ftp://files.test/f": "ftp://files.test/f",
		" /padded ":          "https://a.test/padded",
	} {
		if got := mdtext.Absolute(in, "https://a.test"); got != want {
			t.Errorf("Absolute(%q) = %q, want %q", in, got, want)
		}
	}
	if got := mdtext.Absolute("/x", ""); got != "/x" {
		t.Errorf("no base: %q", got)
	}
}
