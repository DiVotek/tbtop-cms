package cms

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// Block is a block kind: a form for the editor. Without a resolver its props
// are the form's fields, each resolved by its kind.
//
//	type Faq struct{}
//
//	func (Faq) Kind() string { return "faq" }
//
//	func (Faq) Form(s *admin.S) []admin.Node {
//		return []any{s.Text("heading").Translatable()}
//	}
//
// A block that computes its own props implements [BlockResolver] and is
// registered wrapped: cms.WithResolve(Gallery{}). Other optional interfaces:
// [Labeled], [Described], [Categorized], [SchemaBlock], [MarkdownBlock], and
// a form block through an embedded [Accepts].
type Block interface {
	// Kind is the block's key in stored content and the React component's name.
	Kind() string
	// Form is the editor form. Without a resolver it also decides the props.
	Form(s *admin.S) []admin.Node
}

// BlockResolver is a block with its own props: the stored values (already in
// the page's locale) become what its React component gets. Register it with
// [WithResolve].
type BlockResolver interface {
	Block
	Resolve(rc *ResolveContext, in Input) (any, error)
}

// WithResolve registers a block that resolves its own props. The wrapper
// checks at compile time that Resolve has the right signature, which a plain
// optional interface would not.
func WithResolve[B BlockResolver](block B) Block {
	return resolving{BlockResolver: block}
}

type resolving struct{ BlockResolver }

func (r resolving) unwrap() Block { return r.BlockResolver }

// Labeled names a block (a page type, a field type) in the admin; the kind otherwise.
type Labeled interface{ Label() string }

// Described adds a line under a block's name in the picker.
type Described interface{ Description() string }

// Categorized groups a block in the picker.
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

// SchemaContext is what a block's schema node may need of the page.
type SchemaContext struct {
	// URL is the page's canonical URL (mainEntityOfPage).
	URL    string
	Locale string
}

// Props are a block's resolved props.
type Props map[string]any

// String is a prop as text; "" when missing or not a string.
func (p Props) String(key string) string { return asString(p[key]) }

// Map is a prop as an object; nil when missing or not one.
func (p Props) Map(key string) map[string]any { return asMap(p[key]) }

// Input is a block's stored values, already flattened to the page's locale.
type Input map[string]any

// Text is a field as text, the way PHP casts it: "" when missing or not a scalar.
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
	// resolver is set for a block registered with WithResolve.
	resolver BlockResolver
	form     *formSpec
}

func newBlockEntry(b Block) (*blockEntry, error) {
	entry := &blockEntry{block: b}
	if r, ok := b.(resolving); ok {
		entry.resolver = r.BlockResolver
		entry.block = r.unwrap()
	} else if _, ok := b.(BlockResolver); ok {
		return nil, fmt.Errorf("block [%s] has a Resolve method: register it as cms.WithResolve(%T{})", b.Kind(), b)
	} else if hasMethod(b, "Resolve") {
		return nil, fmt.Errorf("block [%s] has a Resolve method that is not func(*cms.ResolveContext, cms.Input) (any, error)", b.Kind())
	}
	entry.kind = entry.block.Kind()
	if f, ok := entry.block.(formBlock); ok {
		entry.form = f.formSpec()
	}

	return entry, nil
}

func hasMethod(v any, name string) bool {
	_, ok := reflect.TypeOf(v).MethodByName(name)

	return ok
}

func (e *blockEntry) label() string {
	if l, ok := e.block.(Labeled); ok && l.Label() != "" {
		return l.Label()
	}

	return e.kind
}

func (e *blockEntry) fields(s *admin.S) []admin.Node { return e.block.Form(s) }
