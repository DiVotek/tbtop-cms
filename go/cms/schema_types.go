package cms

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"go.laravel.com/str"
)

/* The schema.org types a page may publish in its JSON-LD, a port of PHP
SchemaTypeRegistry: Config.SchemaTypes, every one the site has, starting from
the stock DefaultSchemaTypes (WebPage, AboutPage, ContactPage, ItemPage,
Article, NewsArticle, BlogPosting, CollectionPage). A page type lists the keys
it may be ([SchemaTyped]); the page's pick in seo.schema.type, else the first,
builds the page's node(s). Unlike PHP, which skips an unknown key and names it
in doctor, a page type listing a key no schema type registers fails the start,
and so does a key registered twice. */

// SchemaType is a schema.org type a page publishes. Key names it in a page
// type's SchemaTypes and in seo.schema.type; Build is the page's node(s), in
// order, built with [Obj] so their keys keep their order. More than one node
// adds them all (an article and its FAQPage).
//
// Optional: [Labeled] (its name in the editor's schema select, else the
// stock translation, else the key as a headline) and [SchemaOpenGraph].
//
// To change a stock type, embed it in your own type and list that in
// Config.SchemaTypes in place of the stock one (a key twice fails the start):
//
//	type FaqArticle struct{ cms.ArticleSchema }
//
//	func (a FaqArticle) Build(sc cms.SchemaContext) []any {
//		nodes := a.ArticleSchema.Build(sc)
//		if faq := faqPage(sc.Fields["faq"]); faq != nil {
//			nodes = append(nodes, faq)
//		}
//		return nodes
//	}
//
//	SchemaTypes: cms.ReplaceSchemaType(cms.DefaultSchemaTypes(), FaqArticle{"Article"}),
type SchemaType interface {
	Key() string
	Build(sc SchemaContext) []any
}

// SchemaOpenGraph is the type's Open Graph facts (og:type and the article
// times); without it a page of the type is og:type website. Optional on a
// [SchemaType].
type SchemaOpenGraph interface {
	OpenGraph(sc SchemaContext) OpenGraph
}

// OpenGraph is what a schema type puts in the seo prop's og fields; "" is
// none (null).
type OpenGraph struct {
	Type                        string
	PublishedTime, ModifiedTime string
	Author                      string
}

// WebPageSchema is a page node of its own @type and nothing more: the stock
// WebPage, AboutPage, ContactPage and ItemPage.
type WebPageSchema string

// Key implements [SchemaType].
func (s WebPageSchema) Key() string { return string(s) }

// Build implements [SchemaType].
func (s WebPageSchema) Build(sc SchemaContext) []any { return []any{sc.BaseNode(string(s))} }

// ArticleSchema is an article node of its own @type (the stock Article,
// NewsArticle and BlogPosting): headline (at most 110 characters, cut at a
// word), mainEntityOfPage, the site identity as author and publisher, and
// og:type article.
type ArticleSchema string

// Key implements [SchemaType].
func (s ArticleSchema) Key() string { return string(s) }

// Build implements [SchemaType].
func (s ArticleSchema) Build(sc SchemaContext) []any {
	node := sc.BaseNode(string(s))
	node.Set("headline", headline(sc.Name))
	node.Set("mainEntityOfPage", Obj("@type", "WebPage", "@id", sc.URL))
	if sc.Author != nil {
		node.Set("author", sc.Author)
	}
	if sc.Publisher != nil {
		node.Set("publisher", sc.Publisher)
	}

	return []any{node}
}

// OpenGraph implements [SchemaOpenGraph].
func (ArticleSchema) OpenGraph(sc SchemaContext) OpenGraph {
	og := OpenGraph{Type: "article", PublishedTime: sc.Published, ModifiedTime: sc.Modified}
	if sc.Author != nil {
		name, _ := sc.Author.Get("name")
		og.Author, _ = name.(string)
	}

	return og
}

// CollectionPageSchema is the stock CollectionPage: a page node whose hasPart
// lists the page's live, indexable children (at most 100).
type CollectionPageSchema struct{}

// Key implements [SchemaType].
func (CollectionPageSchema) Key() string { return "CollectionPage" }

// Build implements [SchemaType].
func (CollectionPageSchema) Build(sc SchemaContext) []any {
	node := sc.BaseNode("CollectionPage")
	if sc.rc != nil && sc.Page != nil {
		if parts := sc.rc.site.collectionParts(sc.rc, sc.Page); len(parts) > 0 {
			node.Set("hasPart", parts)
		}
	}

	return []any{node}
}

// DefaultSchemaTypes are the stock schema.org types, a recipe for
// Config.SchemaTypes: the stock page types list them.
//
//	SchemaTypes: append(cms.DefaultSchemaTypes(), ServiceSchema{}),
func DefaultSchemaTypes() []SchemaType {
	return []SchemaType{
		WebPageSchema("WebPage"), WebPageSchema("AboutPage"), WebPageSchema("ContactPage"), WebPageSchema("ItemPage"),
		ArticleSchema("Article"), ArticleSchema("NewsArticle"), ArticleSchema("BlogPosting"),
		CollectionPageSchema{},
	}
}

// ReplaceSchemaType is types with the one of t's key swapped for t, or t
// added when none has it: how a host changes a stock type.
func ReplaceSchemaType(types []SchemaType, t SchemaType) []SchemaType {
	out := make([]SchemaType, 0, len(types)+1)
	replaced := false
	for _, own := range types {
		if own.Key() == t.Key() {
			out = append(out, t)
			replaced = true

			continue
		}
		out = append(out, own)
	}
	if !replaced {
		out = append(out, t)
	}

	return out
}

// fallbackSchemaKey is what a page of an unregistered type publishes: the
// registered WebPage, else the stock one.
const fallbackSchemaKey = "WebPage"

// addSchemaTypes registers the site's schema types: a key twice is refused.
func (c *CMS) addSchemaTypes(types []SchemaType) error {
	c.schemaTypes = map[string]SchemaType{}
	for _, t := range types {
		if err := checkKey("Schema type", t.Key()); err != nil {
			return err
		}
		if _, dup := c.schemaTypes[t.Key()]; dup {
			return fmt.Errorf("Schema type [%s] is registered twice: list one type per key in Config.SchemaTypes (cms.ReplaceSchemaType swaps a stock one)", t.Key())
		}
		c.schemaTypes[t.Key()] = t
	}

	return nil
}

// fallbackSchema is what a page of an unregistered type publishes.
func (c *CMS) fallbackSchema() SchemaType {
	if t, ok := c.schemaTypes[fallbackSchemaKey]; ok {
		return t
	}

	return WebPageSchema(fallbackSchemaKey)
}

// checkSchemaKeys refuses a page type listing a schema type no one
// registers (PHP's doctor unknown_schema_types, refused at start here).
func (c *CMS) checkSchemaKeys() error {
	for _, key := range c.typeOrder {
		e := c.pageTypes[key]
		var unknown []string
		for _, k := range e.schemaTypes() {
			if _, ok := c.schemaTypes[k]; !ok {
				unknown = append(unknown, k)
			}
		}
		if len(unknown) > 0 {
			return fmt.Errorf("Page type [%s] lists schema type [%s], which is not registered: add it to Config.SchemaTypes (the stock ones are cms.DefaultSchemaTypes())", key, strings.Join(unknown, ", "))
		}
	}

	return nil
}

// pageSchema is the schema type the page publishes: seo.schema.type when
// its type lists it, else the type's first; WebPage for an unregistered type.
func (c *CMS) pageSchema(page *PageRow) SchemaType {
	t, ok := c.mostSpecific(page)
	if !ok {
		return c.fallbackSchema()
	}
	allowed := slices.DeleteFunc(slices.Clone(t.schemaTypes()), func(k string) bool {
		_, known := c.schemaTypes[k]

		return !known
	})
	stored, _ := asMap(page.Seo()["schema"])["type"].(string)
	if slices.Contains(allowed, stored) {
		return c.schemaTypes[stored]
	}
	if len(allowed) > 0 {
		return c.schemaTypes[allowed[0]]
	}

	return c.fallbackSchema()
}

// schemaLabel is the schema type's name in the editor's select.
func (c *CMS) schemaLabel(translated func(key string) (string, bool), key string) string {
	if l, ok := c.schemaTypes[key].(Labeled); ok && l.Label() != "" {
		return l.Label()
	}
	if label, ok := translated("pages.schema_type." + key); ok {
		return label
	}

	return str.Headline(key)
}

func openGraphOf(t SchemaType, sc SchemaContext) OpenGraph {
	if g, ok := t.(SchemaOpenGraph); ok {
		return g.OpenGraph(sc)
	}

	return OpenGraph{Type: "website"}
}

// BaseNode is the node every page type starts from (PHP
// SchemaContext::baseNode): @context, @type, name, url, then description,
// image, datePublished and dateModified when set.
func (sc SchemaContext) BaseNode(typ string) *Object {
	node := Obj("@context", "https://schema.org", "@type", typ, "name", sc.Name, "url", sc.URL)
	if sc.Description != "" {
		node.Set("description", sc.Description)
	}
	if sc.Image != "" {
		node.Set("image", sc.Image)
	}
	if sc.Published != "" {
		node.Set("datePublished", sc.Published)
	}
	if sc.Modified != "" {
		node.Set("dateModified", sc.Modified)
	}

	return node
}

// headline is at most 110 characters, cut at a word.
func headline(name string) string {
	const limit = 110
	if utf8.RuneCountInString(name) <= limit {
		return name
	}
	runes := []rune(name)
	cut := string(runes[:limit+1])
	if space := strings.LastIndex(cut, " "); space >= 0 {
		return strings.TrimRight(cut[:space], " \t\n\r")
	}

	return strings.TrimRight(string(runes[:limit]), " \t\n\r")
}

// nilIfEmpty is s, nil when "" (a null in the seo prop).
func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}

	return s
}

// Context is the page's resolve context, for what a node reads beyond the
// page (settings, collections, other pages): rc.Load, rc.PageURL, site.Settings(rc).
func (sc SchemaContext) Context() *ResolveContext { return sc.rc }
