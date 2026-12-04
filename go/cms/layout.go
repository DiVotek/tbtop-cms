package cms

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// ShellKey is the layout that wraps every page.
const ShellKey = "shell"

// Layout is what wraps a page, filled once for every page that uses it.
// cms.Blocks("banner") among its fields adds a block list.
//
// Optional: [LayoutCaching], and a ResolveData method found by reflection
// when the cms starts:
//
//	func (Header) ResolveData(rc *cms.ResolveContext, in HeaderFields) (HeaderData, error)
//
// in is a struct of the layout's fields (or cms.Input), out the data the
// site gets: a struct, or a map with string keys. cms:blocks:types types
// page.layout.data and cms.shell.data from it, so a renamed field breaks the
// frontend build. Without it every field resolves by its kind. A block list
// field is added to the data after ResolveData, as a render spec.
type Layout interface {
	Key() string
	Label() string
	Fields(s *admin.S) []admin.Node
}

// LayoutCaching opts a layout out of the cache with Cache() false: it is
// then resolved on every request instead of once per locale, so
// ResolveData may read the visitor (a cart, the signed-in user). Leave the
// cache on for anything the same for every visitor.
type LayoutCaching interface{ Cache() bool }

const resolveDataSignature = "func(rc *cms.ResolveContext, in YourFields) (YourData, error), YourFields a struct or cms.Input, YourData a struct or a map with string keys"

// findLayoutResolver is the layout's ResolveData, checked: its input fields
// are the layout's, its output a struct or a string-keyed map.
func findLayoutResolver(l Layout) (*blockResolver, error) {
	label := "layout [" + l.Key() + "]"
	r, err := findTypedMethod(l, "ResolveData", label, resolveDataSignature)
	if err != nil || r == nil {
		return r, err
	}
	if !objectType(r.Out) {
		return nil, fmt.Errorf("%s: ResolveData returns %s, want %s", label, r.Out, resolveDataSignature)
	}
	if err := r.checkFields(fieldNamesOf(l.Fields(admin.NewS(nil)))); err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}

	return r, nil
}

// objectType is a type encoding/json writes as an object: a struct (not a
// time) or a map with string keys, through pointers.
func objectType(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Struct:
		return t != reflect.TypeFor[time.Time]()
	case reflect.Map:
		return t.Key().Kind() == reflect.String
	}

	return false
}

// DefaultShell has header and footer links and a copyright line. A host
// layout keyed "shell" replaces it.
type DefaultShell struct{}

func (DefaultShell) Key() string   { return ShellKey }
func (DefaultShell) Label() string { return "Shell" }

func (DefaultShell) Fields(s *admin.S) []admin.Node {
	links := func(name, label string) admin.Field {
		return s.Repeater(name).Label(label).Fields(Field[Link](s, "link").Label("Link"))
	}

	return []admin.Node{
		links("header_links", "Header links"),
		links("footer_links", "Footer links"),
		s.Text("copyright").Label("Copyright").Translatable(),
	}
}

// layoutForSite is {key, data} as the site gets it, each block list field as
// a render spec.
func (c *CMS) layoutForSite(rc *ResolveContext, key string, rows []LayoutRow) any {
	layout, ok := c.layouts[key]
	if !ok {
		return nil
	}
	data, blockFields := c.resolveLayout(rc, key, layout, rows)
	for _, field := range blockFields {
		blocks, _ := data[field].([]resolvedBlock)
		data[field] = assembleSpec(blocks, c.cfg.RootKind)
	}

	return map[string]any{"key": key, "data": data}
}

// layoutBlockLists are the layout's block list fields as resolved block
// lists, keyed by field: PHP's legacy cms.layout.
func (c *CMS) layoutBlockLists(rc *ResolveContext, key string, rows []LayoutRow) any {
	layout, ok := c.layouts[key]
	if !ok {
		return []any{}
	}
	data, blockFields := c.resolveLayout(rc, key, layout, rows)
	if len(blockFields) == 0 {
		return []any{}
	}
	out := map[string]any{}
	for _, field := range blockFields {
		blocks, _ := data[field].([]resolvedBlock)
		out[field] = resolvedBlockList(blocks)
	}

	return out
}

// layoutValues are a layout's resolved data, its block lists apart, as the
// cache keeps them.
type layoutValues struct {
	Data        map[string]any
	Blocks      map[string][]resolvedBlock
	BlockFields []string
}

// resolveLayout is the layout's data in rc's locale, each block list field
// as resolved blocks whose forms post to rc.Page. Cached per layout and
// locale until the content or the live set changes, unless the layout opts
// out with [LayoutCaching] (PHP LayoutResolver::bound); form actions are
// bound after the read, since they differ per page.
func (c *CMS) resolveLayout(rc *ResolveContext, key string, layout Layout, rows []LayoutRow) (map[string]any, []string) {
	compute := func(context.Context) (layoutValues, error) { return c.computeLayout(rc, key, layout, rows), nil }
	var v layoutValues
	if caching, ok := layout.(LayoutCaching); ok && !caching.Cache() {
		v, _ = compute(rc)
	} else {
		var err error
		if v, err = rememberLive(rc, c.store.content, "layout:"+key+":"+rc.Locale(), compute); err != nil {
			slog.WarnContext(rc, "layout.cache_failed", "layout", key, "error", err)
			v, _ = compute(rc)
		}
	}
	data := map[string]any{}
	for k, value := range v.Data {
		data[k] = value
	}
	for _, field := range v.BlockFields {
		blocks := make([]resolvedBlock, len(v.Blocks[field]))
		for i, b := range v.Blocks[field] {
			props := Props{}
			for k, value := range b.Props {
				props[k] = value
			}
			blocks[i] = resolvedBlock{ID: b.ID, Kind: b.Kind, Props: props}
		}
		// Form blocks post to the page the layout is shown on (rc.Page).
		if rc.Page != nil {
			c.bindActions(blocks, rc.Locales.Locale, rc.Page.ID)
		}
		data[field] = blocks
	}

	return data, v.BlockFields
}

// computeLayout resolves the layout for no page.
func (c *CMS) computeLayout(rc *ResolveContext, key string, layout Layout, rows []LayoutRow) layoutValues {
	nodes := layout.Fields(admin.NewS(admin.NewCtx(rc)))
	fields := formFields(nodes)
	var blockFields []string
	stored := map[string]any{}
	for _, r := range rows {
		if r.Slot == key {
			stored = asMap(decodeJSON(r.RawData))
		}
	}
	values := map[string]any{}
	for _, f := range fields {
		if f.FieldKind() == BlocksKind {
			blockFields = append(blockFields, f.FieldName())

			continue
		}
		v, ok := stored[f.FieldName()]
		if !ok {
			v = access(f).DefaultValue()
		}
		values[f.FieldName()] = v
	}
	input := rc.Locales.Flatten(values, translatablePaths(nodes))
	contents := map[string][]any{}
	for _, field := range blockFields {
		for _, r := range rows {
			if r.Slot == key+"."+field {
				contents[field] = asList(decodeJSON(r.RawContent))
			}
		}
		input[field] = orEmptyList(contents[field])
	}
	ctx := rc.forPage(nil)
	var data map[string]any
	if r := c.layoutResolvers[key]; r != nil {
		resolved, err := r.call(ctx, Input(input))
		if err != nil {
			slog.WarnContext(rc, "layout.resolve_failed", "layout", key, "error", err)
		} else if value, err := toJSONValue(resolved); err == nil {
			data, _ = value.(map[string]any)
		}
	} else {
		var own []admin.Field
		for _, f := range fields {
			if f.FieldKind() != BlocksKind {
				own = append(own, f)
			}
		}
		data = resolveFields(ctx, own, input)
	}
	blocks := map[string][]resolvedBlock{}
	for _, field := range blockFields {
		blocks[field] = ctx.resolveBlockList(contents[field])
	}
	if data == nil {
		data = map[string]any{}
	}
	// Through JSON, as the cache keeps it, so a cached and a fresh read match.
	if value, err := toJSONValue(data); err == nil {
		if m, ok := value.(map[string]any); ok {
			data = m
		}
	}

	return layoutValues{Data: data, Blocks: blocks, BlockFields: blockFields}
}

func orEmptyList(list []any) []any {
	if list == nil {
		return []any{}
	}

	return list
}
