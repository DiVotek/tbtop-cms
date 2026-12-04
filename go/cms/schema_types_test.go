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
	c, err = build(Config{PageTypes: DefaultPageTypes(), SchemaTypes: DefaultSchemaTypes()})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.typeOrder, ","); got != "page,category,article" {
		t.Errorf("types = %s", got)
	}
}

// A page type listing a schema type no one registers fails the start (PHP
// only warns in doctor and publishes the next known key); the cms registers
// none itself, the stock ones are a recipe.
func TestAnUnknownSchemaKeyFailsTheStart(t *testing.T) {
	_, err := build(Config{PageTypes: []PageType{publicationType{}}})
	if err == nil || !strings.Contains(err.Error(), "Page type [publication] lists schema type [Article, Publication], which is not registered") {
		t.Fatalf("err = %v", err)
	}
	_, err = build(Config{PageTypes: []PageType{publicationType{}}, SchemaTypes: DefaultSchemaTypes()})
	if err == nil || !strings.Contains(err.Error(), "lists schema type [Publication]") {
		t.Fatalf("with the stock types: err = %v", err)
	}
	if _, err := build(Config{PageTypes: []PageType{publicationType{}}, SchemaTypes: append(DefaultSchemaTypes(), publicationSchema{"Publication"})}); err != nil {
		t.Fatal(err)
	}
}

// A host swaps a stock type by listing its own in its place; a key listed
// twice fails the start, as an empty key does.
func TestASchemaKeyIsRegisteredOnce(t *testing.T) {
	c, err := build(Config{SchemaTypes: ReplaceSchemaType(DefaultSchemaTypes(), publicationSchema{"Article"})})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.schemaTypes["Article"].(publicationSchema); !ok {
		t.Errorf("Article = %T", c.schemaTypes["Article"])
	}
	for _, types := range [][]SchemaType{
		append(DefaultSchemaTypes(), publicationSchema{"Article"}),
		{publicationSchema{"Publication"}, WebPageSchema("Publication")},
		{WebPageSchema(" ")},
	} {
		if _, err := build(Config{SchemaTypes: types}); err == nil {
			t.Errorf("%v: no error", types)
		}
	}
	if _, err := build(Config{SchemaTypes: append(DefaultSchemaTypes(), publicationSchema{"Article"})}); err == nil || !strings.Contains(err.Error(), "Schema type [Article] is registered twice") {
		t.Errorf("duplicate: %v", err)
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
