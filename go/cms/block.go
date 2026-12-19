package cms

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/str"
)

// Block is a block kind: a form for the editor. Without a Resolve method its
// props are the form's fields, each resolved by its kind.
//
//	type Faq struct{}
//
//	func (Faq) Kind() string { return "faq" }
//
//	func (Faq) Form(s *admin.S) []admin.Node {
//		return []admin.Node{s.Text("heading").Translatable()}
//	}
//
// A block that computes its own props has a Resolve method, found when the
// cms starts:
//
//	func (Spotlight) Resolve(rc *cms.ResolveContext, in SpotlightFields) (SpotlightProps, error)
//
// in is the block's stored values (already in the page's locale) decoded into
// your struct by its json tags, each tag naming a field of the form; take
// [Input] instead for a form built at runtime. The props are what the React
// component gets; nil or an empty list leaves the block out of the page (and
// its markdown and schema), an error leaves it out with a warning. Resolve
// runs concurrently with the page's other blocks: guard any state they share.
// A misspelled method (Reslove) is not an error: the block resolves its
// fields by kind.
//
// Other optional interfaces: [Labeled], [Described], [Categorized],
// [SchemaBlock], [MarkdownBlock], and a form block through an embedded [Accepts].
type Block interface {
	// Kind is the block's key in stored content and the React component's
	// name. It is stored in every page, so renaming it orphans their blocks.
	Kind() string
	// Form is the editor form. Without Resolve it also decides the props.
	Form(s *admin.S) []admin.Node
}

// Labeled names a block (a page type, a field type) in the admin. Without it
// a block shows its kind as words: productSpotlight is
// "Product Spotlight"; a page type shows its key.
type Labeled interface{ Label() string }

// Described adds a line under a block's name in the picker.
type Described interface{ Description() string }

// Categorized groups a block in the picker by its key; content, forms,
// media, shop, navigation and layout are titled in the cms's own words,
// any other key through the host dictionary.
type Categorized interface{ Category() string }

// SchemaBlock adds the block's schema.org node to the page's seo.jsonLd, from
// its resolved props. nil adds nothing. Build it with [Obj] so its keys keep
// their order.
type SchemaBlock interface {
	Schema(props Props, sc SchemaContext) any
}

// MarkdownBlock is the block in the page's markdown twin, from its resolved
// props. ok false keeps the default (the text of its translatable fields); ""
// leaves the block out. Use the mc helpers so stored text cannot break the
// markup; a block's heading is H2.
type MarkdownBlock interface {
	Markdown(props Props, mc *MarkdownContext) (md string, ok bool)
}

// SchemaContext is what a schema node is built from, a page's [SchemaType] and
// a block's [SchemaBlock] alike: the same values as the page's seo head.
type SchemaContext struct {
	// URL is the page's canonical URL (mainEntityOfPage).
	URL    string
	Locale string
	// Page is the page being rendered.
	Page *PageRow
	// Name is the page's heading, else its name, else og:title.
	Name string
	// Description is og:description: the page's own, else its meta description.
	Description string
	// Image is the og:image, absolute; "" for none.
	Image string
	// Published is published_at (ISO 8601) while the page is live, else "";
	// Modified is updated_at, or published_at when a scheduled publish came
	// later.
	Published, Modified string
	// Author and Publisher are the site identity, @id-linked to its node; nil
	// without one.
	Author, Publisher *Object
	// Fields are the page's resolved page.fields.
	Fields map[string]any
	// Blocks are the page's resolved blocks, in order.
	Blocks []PageBlock
	// Source is the page's source object ([SourceBacked]); nil off one.
	Source any

	rc *ResolveContext
}

// PageBlock is a resolved block of the page.
type PageBlock struct {
	Kind  string
	Props Props
}

// Props are a block's resolved props.
type Props map[string]any

// String is a prop as text; "" when missing or not a string.
func (p Props) String(key string) string { return asString(p[key]) }

// Map is a prop as an object; nil when missing or not one.
func (p Props) Map(key string) map[string]any { return asMap(p[key]) }

// Input is a block's stored values, already flattened to the page's locale.
type Input map[string]any

// Text is a field as text (see PHPString): "" when missing or not a scalar.
func (in Input) Text(key string) string {
	s, _ := PHPString(in[key])

	return s
}

// Strings is a list field's text items (a repeater of strings, a multiple
// select), blanks dropped. Empty when missing or not a list.
func (in Input) Strings(key string) []string {
	items, _ := in[key].([]any)
	var out []string
	for _, item := range items {
		if s, ok := PHPString(item); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}

	return out
}

// Bind decodes the values into dst, a pointer to your own struct (json tags).
func (in Input) Bind(dst any) error {
	raw, err := json.Marshal(map[string]any(in))
	if err != nil {
		return err
	}

	return json.Unmarshal(raw, dst)
}

// blockEntry is a registered block: the host's value and what the cms reads off it.
type blockEntry struct {
	kind  string
	block Block
	// resolver is the block's Resolve, bound at registration; nil resolves
	// the form's fields.
	resolver *blockResolver
	form     *formSpec
	// formName is the block's FormName when it is a NamedForm.
	formName string
	// live is a live component's build; nil for a host block.
	live *liveBuild
}

func newBlockEntry(b Block) (*blockEntry, error) {
	entry := &blockEntry{block: b, kind: b.Kind()}
	resolver, err := findResolver(b, entry.kind)
	if err != nil {
		return nil, err
	}
	if resolver != nil {
		if err := resolver.checkFields(entry.fieldNames()); err != nil {
			return nil, fmt.Errorf("block [%s]: %w", entry.kind, err)
		}
	}
	entry.resolver = resolver
	if f, ok := entry.block.(formBlock); ok {
		entry.form = f.formSpec()
	}
	if err := checkFormHooks(b, entry.kind, entry.form); err != nil {
		return nil, err
	}

	return entry, nil
}

func (e *blockEntry) label() string {
	if l, ok := e.block.(Labeled); ok && l.Label() != "" {
		return l.Label()
	}

	return str.Headline(e.kind)
}

func (e *blockEntry) fields(s *admin.S) []admin.Node { return e.block.Form(s) }
