package cms

import (
	"fmt"

	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

// PageType is a kind of page: its key on tbtop_pages.type and the type fields
// stored on pages.fields and resolved into page.fields.
//
// Optional: [Labeled], [InLayout], [SchemaTyped], [PageTypeResolver],
// [PageTypeMarkdown], [SeoDescribed], [Nesting], [Subtype], [ChildSubtyped], [ArchiveType].
type PageType interface {
	Key() string
	// Fields are the type fields; nil for none.
	Fields(s *admin.S) []admin.Node
}

// InLayout names the layout (a Layout key) a page type renders in.
type InLayout interface{ Layout() string }

// SchemaTyped lists the schema.org types a page of this type may be; the
// first is the default (a page picks another in seo.schema.type).
type SchemaTyped interface{ SchemaTypes() []string }

// PageTypeResolver computes page.fields itself from the stored values,
// already in the page's locale. Default: every field by its kind. Like a
// block's Resolve, ResolveFields is found when the cms starts and may be
// typed: func(rc *cms.ResolveContext, in YourFields) (YourPageFields, error),
// YourFields a struct or cms.Input; a struct result types page.fields in
// pages.generated.ts, a map leaves them open.
type PageTypeResolver interface {
	ResolveFields(rc *ResolveContext, in Input) (map[string]any, error)
}

const resolveFieldsSignature = "func(rc *cms.ResolveContext, in YourFields) (YourPageFields, error), YourFields a struct or cms.Input"

// PageTypeMarkdown is the type's part of a page's markdown twin, after the
// blocks; ok false adds nothing.
type PageTypeMarkdown interface {
	Markdown(mc *MarkdownContext) (md string, ok bool)
}

// BreadcrumbParented names the page a page's breadcrumbs go up through when
// that is not its parent in the tree: a shop's product page sits at the
// root for a short URL, and its trail goes home → its category → the
// product. The trail then goes on from that page the usual way (its
// parent, or what its own type names); pages that are not live are left
// out of the trail, not the walk. ok false keeps the parent. The page may be
// the request's or one of its ancestors; rc.Request() may be nil (the page
// editor's SEO checks).
type BreadcrumbParented interface {
	BreadcrumbParent(rc *ResolveContext, page *PageRow) (pageID int64, ok bool, err error)
}

// SeoDescribed writes the meta description of a page whose editor wrote none
// (a product's, from its name and price). It runs on the site and in the page
// editor: rc.Source() is the page's object, rc.Page and rc.Request() may be nil.
// The SEO report, the checklist and the pages list count such a page as
// described without calling it (that would load every page's object), so it
// should always write a text: a "" gets the site's default and a warning in
// the log.
type SeoDescribed interface {
	SeoDescription(rc *ResolveContext, page *PageRow) (string, error)
}

// seoDescribed is the page's type that writes its meta description, the
// subtype before its base; nil without one.
func (c *CMS) seoDescribed(page *PageRow) SeoDescribed {
	var out SeoDescribed
	for _, t := range c.typesOf(page) {
		if d, ok := t.pageType.(SeoDescribed); ok {
			out = d
		}
	}

	return out
}

type pageTypeEntry struct {
	key      string
	layout   string
	pageType PageType
	// fields is the type's ResolveFields; nil resolves its form.
	fields *blockResolver
}

var defaultSchemaTypes = []string{"WebPage", "AboutPage", "ContactPage", "ItemPage"}

func (e *pageTypeEntry) schemaTypes() []string {
	if t, ok := e.pageType.(SchemaTyped); ok && len(t.SchemaTypes()) > 0 {
		return t.SchemaTypes()
	}

	return defaultSchemaTypes
}

func (e *pageTypeEntry) label() string {
	if l, ok := e.pageType.(Labeled); ok && l.Label() != "" {
		return l.Label()
	}

	return e.key
}

// DefaultPageTypes are the stock page, category and article types, a recipe
// the host lists in Config.PageTypes: the cms registers no page type itself.
//
//	PageTypes: append(cms.DefaultPageTypes(), Landing{}),
//
// To change a stock type (a field, a label, a template), embed it in your own
// type with the same key and list that instead; the embedded type keeps its
// tree rules, schema types and markdown:
//
//	type Page struct{ cms.BasicPage }
//
//	func (Page) Fields(s *admin.S) []admin.Node { return []admin.Node{s.Text("hero_label")} }
//
//	PageTypes: []cms.PageType{Page{}, cms.CategoryType{}, cms.ArticleType{}},
//
// Home and the error pages are pages of the "page" type, so a site lists one
// keyed "page"; without it cms:doctor reports them as invalid system pages.
func DefaultPageTypes() []PageType { return []PageType{BasicPage{}, CategoryType{}, ArticleType{}} }

// BasicPage is the plain page type ("page"): home, the error pages and any
// page outside a category. Part of [DefaultPageTypes].
type BasicPage struct{}

// Key implements [PageType].
func (BasicPage) Key() string { return "page" }

// Fields implements [PageType].
func (BasicPage) Fields(*admin.S) []admin.Node { return nil }

// CategoryType is a section of articles (a blog, news), possibly nested.
// Part of [DefaultPageTypes].
type CategoryType struct{}

// Key implements [PageType].
func (CategoryType) Key() string { return "category" }

// Fields implements [PageType].
func (CategoryType) Fields(*admin.S) []admin.Node { return nil }

// SchemaTypes implements [SchemaTyped].
func (CategoryType) SchemaTypes() []string { return []string{"CollectionPage"} }

// Markdown is "## In this section" with the live, indexable children.
func (CategoryType) Markdown(mc *MarkdownContext) (string, bool) { return ChildrenMarkdown(mc) }

// ChildrenMarkdown is "## In this section" with the page's live, indexable
// children, up to the llms.txt per-type limit; ok false without one. A type
// with [Nesting] children and no [PageTypeMarkdown] gets it on its own; a type
// with its own Markdown can add it.
func ChildrenMarkdown(mc *MarkdownContext) (string, bool) {
	var items []string
	for _, child := range mc.Children(mc.PerType) {
		if item, ok := mc.PageItem(&child); ok {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return "", false
	}

	return mc.Heading(lang.T(mc.Context(), mc.Locale(), "llms.markdown.children"), 2) + "\n\n" + mc.List(items), true
}

// ArticleType is a post under a category. Part of [DefaultPageTypes].
type ArticleType struct{}

// Key implements [PageType].
func (ArticleType) Key() string { return "article" }

// Fields implements [PageType].
func (ArticleType) Fields(*admin.S) []admin.Node { return nil }

// SchemaTypes implements [SchemaTyped].
func (ArticleType) SchemaTypes() []string {
	return []string{"Article", "NewsArticle", "BlogPosting"}
}

// Subtype makes a page type a subtype of another registered type, its base
// (a "service" under "article"). A page stores the base in type and the
// subtype's key in subtype; tree rules are always the base's. The page gets
// the base's fields, then the subtype's; the subtype's layout, schema types
// and markdown win over the base's. Optional on a [PageType].
type Subtype interface{ Base() string }

// ChildSubtyped names the subtype a new article under a page of this type
// gets when none is picked (a "Services" category's children are services).
// Read from the parent's subtype first, then its base; only a subtype of
// the article type applies. Optional on a [PageType].
type ChildSubtyped interface{ ChildSubtype() string }

// ListedInAll keeps a type's pages out of the pages list's All tab when it
// answers false (tags under a "Tags" category would crowd it). Such a
// subtype gets a tab of its own; its base's tab leaves it out too. A page's
// own type decides: its subtype when registered, else its base. Optional on
// a [PageType]: without it the pages are listed.
type ListedInAll interface{ ListedInAll() bool }

// PluralLabeled names a type's tab on the pages list ("Products"), through
// the host's dictionary as [Labeled]. Optional on a [PageType]: without it
// the tab shows the type's label.
type PluralLabeled interface{ PluralLabel() string }

// SystemOnly says whether a type is only for its [SystemPage] (a cart), whose
// second page an editor makes would do nothing; such a type is kept out of the
// admin's type selects. Optional on a [PageType]: without it a type that a
// system page names is system-only, except "page". A type shared with regular
// pages (a "blog" system page of type "category") answers false.
type SystemOnly interface{ SystemOnly() bool }

// systemOnly is whether the type key is only for its system page.
func (c *CMS) systemOnly(key string) bool {
	if e, ok := c.pageTypes[key]; ok {
		if o, ok := e.pageType.(SystemOnly); ok {
			return o.SystemOnly()
		}
	}
	if key == "page" {
		return false
	}
	for _, p := range c.systemPages {
		if p.Type == key {
			return true
		}
	}

	return false
}

// unlistedInAll are the registered type keys whose ListedInAll is false.
func (c *CMS) unlistedInAll() []string {
	var out []string
	for _, key := range c.typeOrder {
		if l, ok := c.pageTypes[key].pageType.(ListedInAll); ok && !l.ListedInAll() {
			out = append(out, key)
		}
	}

	return out
}

// base is the type this one is a subtype of, its own key for a base type.
func (e *pageTypeEntry) base() string {
	if s, ok := e.pageType.(Subtype); ok && s.Base() != "" {
		return s.Base()
	}

	return e.key
}

func (e *pageTypeEntry) isSubtype() bool { return e.base() != e.key }

// subtypesOf are the registered subtypes of base, in registration order.
func (c *CMS) subtypesOf(base string) []*pageTypeEntry {
	var out []*pageTypeEntry
	for _, key := range c.typeOrder {
		if e := c.pageTypes[key]; e.isSubtype() && e.base() == base {
			out = append(out, e)
		}
	}

	return out
}

// baseTypeOrder are the registered base types, in registration order.
func (c *CMS) baseTypeOrder() []string {
	var out []string
	for _, key := range c.typeOrder {
		if !c.pageTypes[key].isSubtype() {
			out = append(out, key)
		}
	}

	return out
}

// typesOf are the registered types a page is made of: its base, then its
// subtype; each only when registered, since both columns outlive a registration.
func (c *CMS) typesOf(page *PageRow) []*pageTypeEntry {
	var out []*pageTypeEntry
	if e, ok := c.pageTypes[page.Type]; ok {
		out = append(out, e)
	}
	if sub := page.subtype(); sub != "" {
		if e, ok := c.pageTypes[sub]; ok {
			out = append(out, e)
		}
	}

	return out
}

// mostSpecific is the page's subtype when registered, else its base type.
func (c *CMS) mostSpecific(page *PageRow) (*pageTypeEntry, bool) {
	types := c.typesOf(page)
	if len(types) == 0 {
		return nil, false
	}

	return types[len(types)-1], true
}

// checkSubtypes refuses a subtype whose base is not registered or is itself a
// subtype.
func (c *CMS) checkSubtypes() error {
	for _, key := range c.typeOrder {
		e := c.pageTypes[key]
		if !e.isSubtype() {
			continue
		}
		base, ok := c.pageTypes[e.base()]
		if !ok || base.isSubtype() {
			return fmt.Errorf("Page type [%s] is a subtype of [%s], which is not a registered base type", key, e.base())
		}
	}

	return nil
}

// pageLayout is the layout the page's types name, the subtype's winning; "" for the Shell alone.
func (c *CMS) pageLayout(page *PageRow) string {
	key := c.systemPageLayout(page)
	if key != "" {
		return key
	}
	for _, e := range c.typesOf(page) {
		if e.layout != "" {
			key = e.layout
		}
	}

	return key
}

// pageMarkdown is the type that adds to the page's markdown twin, the
// subtype's winning; nil when neither does.
func (c *CMS) pageMarkdown(page *PageRow) PageTypeMarkdown {
	var out PageTypeMarkdown
	for _, e := range c.typesOf(page) {
		if m, ok := e.pageType.(PageTypeMarkdown); ok {
			out = m
		}
	}

	return out
}

// childType is the type the API gives a page created under a category: the
// ChildSubtype its types declare (the subtype's winning) when registered, else
// article.
func (c *CMS) childType(page *PageRow) string {
	declared := ""
	for _, e := range c.typesOf(page) {
		if d, ok := e.pageType.(ChildSubtyped); ok && d.ChildSubtype() != "" {
			declared = d.ChildSubtype()
		}
	}
	if _, ok := c.pageTypes[declared]; ok {
		return declared
	}

	return articleType
}
