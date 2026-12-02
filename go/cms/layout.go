package cms

import (
	"log/slog"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// ShellKey is the layout that wraps every page.
const ShellKey = "shell"

// Layout is what wraps a page, filled once for every page that uses it.
// cms.Blocks("banner") among its fields adds a block list.
//
// Optional: [LayoutResolver].
type Layout interface {
	Key() string
	Label() string
	Fields(s *admin.S) []admin.Node
}

// LayoutResolver computes the site's data from the stored values (in the
// page's locale, block lists already resolved). Default: every field by its kind.
type LayoutResolver interface {
	ResolveData(rc *ResolveContext, in Input) (map[string]any, error)
}

// DefaultShell has header and footer links and a copyright line. A host
// layout keyed "shell" replaces it.
type DefaultShell struct{}

func (DefaultShell) Key() string   { return ShellKey }
func (DefaultShell) Label() string { return "Shell" }

func (DefaultShell) Fields(s *admin.S) []admin.Node {
	links := func(name, label string) admin.Field {
		return s.Repeater(name).Label(label).Fields(Field[Link](s, "link").(*admin.CustomField).Label("Link"))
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

func (c *CMS) resolveLayout(rc *ResolveContext, key string, layout Layout, rows []LayoutRow) (map[string]any, []string) {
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
	if r, ok := layout.(LayoutResolver); ok {
		resolved, err := r.ResolveData(ctx, Input(input))
		if err != nil || resolved == nil {
			if err != nil {
				slog.WarnContext(rc, "layout.resolve_failed", "layout", key, "error", err)
			}
			resolved = map[string]any{}
		}
		data = resolved
	} else {
		var own []admin.Field
		for _, f := range fields {
			if f.FieldKind() != BlocksKind {
				own = append(own, f)
			}
		}
		data = resolveFields(ctx, own, input)
	}
	for _, field := range blockFields {
		blocks := ctx.resolveBlockList(contents[field])
		// Form blocks post to the page the layout is shown on (rc.Page).
		if rc.Page != nil {
			c.bindActions(blocks, rc.Locales.Locale, rc.Page.ID)
		}
		data[field] = blocks
	}

	return data, blockFields
}

func orEmptyList(list []any) []any {
	if list == nil {
		return []any{}
	}

	return list
}
