package cms

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* The layouts list, a layout's page (a card per block area, then the
layout's own fields) and an area's page (its blocks in the page editor's
block tabs). A port of PHP LayoutPage, LayoutEditPage and LayoutAreaEditPage
(no audit). */

// layoutArea is a layout's block list field.
type layoutArea struct{ name, label string }

// areas are the layout's block list fields.
func areas(l Layout) []layoutArea {
	var out []layoutArea
	for _, f := range formFields(l.Fields(admin.NewS(nil))) {
		if f.FieldKind() != BlocksKind {
			continue
		}
		label := access(f).LabelText()
		if label == "" {
			label = titleCase(f.FieldName())
		}
		out = append(out, layoutArea{f.FieldName(), label})
	}

	return out
}

// titleCase: header_links → Header links.
func titleCase(name string) string {
	text := []rune(strings.ReplaceAll(name, "_", " "))
	if len(text) > 0 {
		text[0] = unicode.ToUpper(text[0])
	}

	return string(text)
}

func areaSlot(layout, area string) string { return layout + "." + area }

// wrappedTypes are the labels of the page types a layout wraps.
func (c *CMS) wrappedTypes(ctx *admin.Ctx, key string) []string {
	var out []string
	for _, t := range c.typeOrder {
		if entry := c.pageTypes[t]; entry.layout == key {
			out = append(out, c.typeLabel(ctx, t))
		}
	}
	for _, p := range c.systemPages {
		if p.Layout == key {
			out = append(out, p.Name)
		}
	}

	return out
}

// usedBy says which pages a layout wraps: the shell every page, any other the
// page types and system pages naming it.
func (c *CMS) usedBy(ctx *admin.Ctx, key string, list bool) string {
	if key == ShellKey {
		return tr(ctx, "layout.used_by_all")
	}
	types := c.wrappedTypes(ctx, key)
	switch {
	case len(types) == 0:
		return tr(ctx, "layout.port.no_page_type_uses_it")
	case list:
		return strings.Join(types, ", ")
	}

	return tr(ctx, "layout.port.wraps", "types", strings.Join(types, ", "))
}

// lastSave is the last save of a layout's own values or any of its areas.
func lastSave(rows []LayoutRow, key string) *time.Time {
	var last *time.Time
	for _, row := range rows {
		if row.Slot != key && !strings.HasPrefix(row.Slot, key+".") {
			continue
		}
		if row.UpdatedAt != nil && (last == nil || row.UpdatedAt.After(*last)) {
			last = row.UpdatedAt
		}
	}

	return last
}

func (c *CMS) layoutsPage() *admin.Page {
	return &admin.Page{
		Path: "cms/layouts", Name: "cms.layouts", Title: "Layouts", TitleFn: trFn("nav.items.layout"),
		Nav: &admin.NavEntry{Label: "Layouts", LabelFn: navFn("nav.items.layout"), Group: "Design", Icon: "panels-top-left", Order: 40},
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			stored, err := c.store.layouts(ctx)
			if err != nil {
				return nil, err
			}
			var rows []admin.Row
			for i, key := range c.layoutOrder {
				l := c.layouts[key]
				row := admin.Row{
					"id": i + 1, "layout_key": key, "label": ctx.Text(l.Label()), "used_by": c.usedBy(ctx.Ctx, key, true),
					"areas": len(areas(l)), "updated_at": nil,
				}
				if at := lastSave(stored, key); at != nil {
					row["updated_at"] = at.UTC().Format(time.RFC3339)
				}
				rows = append(rows, row)
			}
			table := s.Table("layouts").
				Driver(rowsDriver{}).
				Query(func(*admin.Ctx) (any, error) { return rows, nil }).
				Columns(
					admin.Col("label").Label(tr(ctx.Ctx, "layout.columns.layout")).Emphasized(),
					admin.Col("used_by").Label(tr(ctx.Ctx, "layout.columns.used_by")).Wrap(),
					admin.Col("areas").Label(tr(ctx.Ctx, "layout.port.areas")),
					admin.Col("updated_at").Label(tr(ctx.Ctx, "layout.columns.updated")).Datetime("Y-m-d H:i").Muted(),
				).
				RecordURL(func(row admin.Row) string { return ctx.URL("cms.layouts.edit", row["layout_key"]) })

			return s.Stack(muted(s, tr(ctx.Ctx, "layout.port.what_wraps_a_page_filled")), table), nil
		},
	}
}

// layoutParam is the layout the layout route param names.
func (c *CMS) layoutParam(ctx *admin.PageCtx) (string, Layout, error) {
	key := ctx.Params["layout"]
	l, ok := c.layouts[key]
	if !ok {
		return "", nil, notFoundError(tr(ctx.Ctx, "layout.port.no_such_layout"))
	}

	return key, l, nil
}

func (c *CMS) layoutEditPage() *admin.Page {
	return &admin.Page{
		Path: "cms/layouts/{layout}", Name: "cms.layouts.edit", Title: "Edit layout",
		Breadcrumbs: func(ctx *admin.PageCtx) []admin.Crumb {
			return []admin.Crumb{{Label: tr(ctx.Ctx, "nav.items.layout"), URL: ctx.URL("cms.layouts")}, {Label: ctx.Params["layout"]}}
		},
		View: c.layoutEditor,
	}
}

func (c *CMS) layoutEditor(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	key, layout, err := c.layoutParam(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := c.store.layouts(ctx)
	if err != nil {
		return nil, err
	}
	parts := []admin.Node{heading(s, ctx.Text(layout.Label())), muted(s, c.usedBy(ctx.Ctx, key, false))}
	var cards []admin.Node
	for _, area := range areas(layout) {
		count := 0
		for _, row := range rows {
			if row.Slot == areaSlot(key, area.name) {
				count = len(blockRows(asList(decodeJSON(row.RawContent))))
			}
		}
		summary := tr(ctx.Ctx, "layout.empty")
		if count > 0 {
			summary = choice(ctx.Ctx, "layout.blocks_count", count)
		}
		edit := s.Action("areaEdit_" + area.name).Label(tr(ctx.Ctx, "layout.port.edit_blocks")).Icon("pencil").
			URL(ctx.URL("cms.layouts.area", key, area.name))
		cards = append(cards, s.Section(muted(s, summary), s.ActionsRow(edit)).Title(area.label))
	}
	if len(cards) > 0 {
		parts = append(parts, s.Section(s.Grid(admin.Cols(2), cards...).Gap(4)).Title(tr(ctx.Ctx, "layout.columns.areas")))
	}
	var own []admin.Node
	for _, n := range layout.Fields(s) {
		if f, ok := n.(admin.Field); ok && f.FieldKind() == BlocksKind {
			continue
		}
		own = append(own, n)
	}
	if len(formFields(own)) > 0 {
		form, err := c.layoutDataForm(s, ctx, key, own, rows)
		if err != nil {
			return nil, err
		}
		parts = append(parts, s.Section(form).Title(tr(ctx.Ctx, "layout.port.fields")))
	}

	return s.Stack(parts...), nil
}

// layoutDataForm edits the layout's own values (block lists left out), stored
// under the layout's key.
func (c *CMS) layoutDataForm(s *admin.S, ctx *admin.PageCtx, key string, own []admin.Node, rows []LayoutRow) (admin.Node, error) {
	var stored map[string]any
	for _, row := range rows {
		if row.Slot == key {
			stored = asMap(decodeJSON(row.RawData))
		}
	}
	fields := formFields(own)
	record := map[string]any{}
	var names []string
	for _, f := range fields {
		name := f.FieldName()
		names = append(names, name)
		if v, ok := stored[name]; ok {
			record[name] = v
		} else {
			record[name] = access(f).DefaultValue()
		}
		if access(f).LabelText() == "" {
			setOption(f, "label", titleCase(name))
		}
	}
	ec, err := c.editorContext(ctx.Ctx)
	if err != nil {
		return nil, err
	}
	own = c.renamedForm(own, func(name string) string { return name }, ec)
	reload := ctx.URL("cms.layouts.edit", key)
	save := s.Action("save").Label(tr(ctx.Ctx, "layout.actions.save")).Color(admin.ColorPrimary).Submit()

	return s.Form("layoutFields", append(own, s.ActionsRow(save))...).Record(record).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			data := cloneMap(stored)
			for _, name := range names {
				data[name] = in[name]
			}
			if err := c.store.saveLayout(actx, key, layoutData, data); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "common.port.saved")).Redirect(reload), nil
		}), nil
}

func (c *CMS) layoutAreaPage() *admin.Page {
	return &admin.Page{
		Path: "cms/layouts/{layout}/areas/{area}", Name: "cms.layouts.area", Title: "Edit layout area",
		Breadcrumbs: func(ctx *admin.PageCtx) []admin.Crumb {
			return []admin.Crumb{
				{Label: tr(ctx.Ctx, "nav.items.layout"), URL: ctx.URL("cms.layouts")},
				{Label: ctx.Params["layout"], URL: ctx.URL("cms.layouts.edit", ctx.Params["layout"])},
				{Label: ctx.Params["area"]},
			}
		},
		View: c.layoutAreaEditor,
	}
}

func (c *CMS) layoutAreaEditor(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	key, layout, err := c.layoutParam(ctx)
	if err != nil {
		return nil, err
	}
	name := ctx.Params["area"]
	var area *layoutArea
	for _, a := range areas(layout) {
		if a.name == name {
			area = &a
		}
	}
	if area == nil {
		return nil, notFoundError(tr(ctx.Ctx, "layout.port.no_such_area"))
	}
	slot := areaSlot(key, name)
	rows, err := c.store.layouts(ctx)
	if err != nil {
		return nil, err
	}
	var content []any
	for _, row := range rows {
		if row.Slot == slot {
			content = asList(decodeJSON(row.RawContent))
		}
	}
	ec, err := c.editorContext(ctx.Ctx)
	if err != nil {
		return nil, err
	}
	label := fmt.Sprintf("%s · %s", ctx.Text(layout.Label()), ctx.Text(area.label))
	editor := &blockEditor{c: c, target: blockTarget{slot: slot, label: label, content: content}, reload: ctx.URL("cms.layouts.area", key, name)}
	tabs, err := editor.tabs(s, ctx, ec)
	if err != nil {
		return nil, err
	}
	save := s.Action("save").Label(tr(ctx.Ctx, "layout.actions.save")).Color(admin.ColorPrimary).Submit()
	back := s.Action("back").Label(tr(ctx.Ctx, "common.port.back")).URL(ctx.URL("cms.layouts.edit", key))
	var nodes []admin.Node
	if problems := editor.problemsAction(s, ctx.Ctx, "layout"); problems != nil {
		nodes = append(nodes, s.Flex(s.Spacer(), problems))
	}
	nodes = append(nodes, s.Tabs(tabs...), s.ActionsRow(back, save))
	form := s.Form("layoutEditor", nodes...).
		Record(c.blocksRecord(blockRows(content))).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			return editor.save(actx, in, nil)
		})

	return s.Stack(heading(s, label), form), nil
}

// rowsDriver serves a table from rows built in memory ([]admin.Row): no
// search, filters or sort, just the window.
type rowsDriver struct{}

func (rowsDriver) Where(q any, _ admin.Clause) (any, error)                 { return q, nil }
func (rowsDriver) SearchAny(q any, _ []admin.Target, _ string) (any, error) { return q, nil }
func (rowsDriver) OrderBy(q any, _ admin.Target, _ string) (any, error)     { return q, nil }
func (rowsDriver) Count(_ *admin.Ctx, q any) (int, error)                   { return len(q.([]admin.Row)), nil }
func (rowsDriver) Update(*admin.Ctx, any, any, admin.Row) error             { return nil }
func (rowsDriver) KeyName() string                                          { return "id" }

func (rowsDriver) Rows(_ *admin.Ctx, q any, w admin.Window) ([]admin.Row, error) {
	rows := q.([]admin.Row)
	start := min(w.Offset, len(rows))
	end := len(rows)
	if w.Limit > 0 {
		end = min(start+w.Limit, len(rows))
	}

	return rows[start:end], nil
}

func (rowsDriver) Aggregate(*admin.Ctx, any, string, admin.Target) (any, error) { return nil, nil }
