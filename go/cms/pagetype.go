package cms

import (
	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

// PageType is a kind of page: its key on tbtop_pages.type and the type fields
// stored on pages.fields and resolved into page.fields.
//
// Optional: [Labeled], [InLayout], [SchemaTyped], [PageTypeResolver],
// [PageTypeMarkdown].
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
// already in the page's locale. Default: every field by its kind.
type PageTypeResolver interface {
	ResolveFields(rc *ResolveContext, in Input) (map[string]any, error)
}

// PageTypeMarkdown is the type's part of a page's markdown twin, after the
// blocks; ok false adds nothing.
type PageTypeMarkdown interface {
	Markdown(mc *MarkdownContext) (md string, ok bool)
}

type pageTypeEntry struct {
	key      string
	layout   string
	pageType PageType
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

func builtInPageTypes() []PageType { return []PageType{BasicPage{}, CategoryType{}, ArticleType{}} }

// BasicPage is the plain page type every site has.
type BasicPage struct{}

func (BasicPage) Key() string                  { return "page" }
func (BasicPage) Fields(*admin.S) []admin.Node { return nil }

// CategoryType is a section of articles (a blog, news), possibly nested.
type CategoryType struct{}

func (CategoryType) Key() string                  { return "category" }
func (CategoryType) Fields(*admin.S) []admin.Node { return nil }
func (CategoryType) SchemaTypes() []string        { return []string{"CollectionPage"} }

// Markdown is "## In this section" with the live, indexable children.
func (CategoryType) Markdown(mc *MarkdownContext) (string, bool) {
	var items []string
	for _, child := range mc.Children(mc.PerType) {
		if item, ok := mc.PageItem(&child); ok {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return "", false
	}

	return mc.Heading(lang.T(mc.Locale(), "llms.markdown.children"), 2) + "\n\n" + mc.List(items), true
}

// ArticleType is a post under a category.
type ArticleType struct{}

func (ArticleType) Key() string                  { return "article" }
func (ArticleType) Fields(*admin.S) []admin.Node { return nil }
func (ArticleType) SchemaTypes() []string {
	return []string{"Article", "NewsArticle", "BlogPosting"}
}
