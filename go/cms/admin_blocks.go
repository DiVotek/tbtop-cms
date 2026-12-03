package cms

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/str"
)

/* The block editor shared by the page editor and a layout area: one tab per
stored block, its fields renamed block_{id}_{field}, plus an "Add block" tab.
A shared block's tab has no fields: it links to the shared block and can
detach it; an inline block can be made shared. A reference whose shared block
is gone gets a tab that can only remove it. A port of PHP PageEditBlockTabs
without the problem-blocks modal and starter blocks. */

// blockRows are the stored envelope rows ({id, kind, active, sort, data}) in
// display order.
func blockRows(content []any) []map[string]any {
	var rows []map[string]any
	for _, raw := range content {
		if row := asMap(raw); row != nil {
			rows = append(rows, row)
		}
	}
	slices.SortStableFunc(rows, func(a, b map[string]any) int { return cmp.Compare(rowSort(a), rowSort(b)) })

	return rows
}

func rowSort(row map[string]any) int64 {
	if n, ok := intValue(row["sort"]); ok {
		return n
	}

	return math.MaxInt64
}

func rowID(row map[string]any) string   { return asString(row["id"]) }
func rowKind(row map[string]any) string { return asString(row["kind"]) }

func blockKey(id, field string) string { return "block_" + id + "_" + field }

// blockFieldNames are the names a block's form submits.
func (e *blockEntry) fieldNames() []string {
	var out []string
	for _, f := range formFields(e.fields(admin.NewS(nil))) {
		out = append(out, f.FieldName())
	}

	return out
}

// blocksRecord are the block_{id}_* values of every editable row.
func (c *CMS) blocksRecord(rows []map[string]any) map[string]any {
	values := map[string]any{}
	for index, row := range rows {
		entry, ok := c.blocks[rowKind(row)]
		if !ok {
			continue
		}
		id := rowID(row)
		values[blockKey(id, "active")] = row["active"] != false
		if sort, ok := row["sort"]; ok {
			values[blockKey(id, "sort")] = sort
		} else {
			values[blockKey(id, "sort")] = index
		}
		if _, shared := sharedRef(row); shared {
			continue
		}
		data := asMap(row["data"])
		for _, name := range entry.fieldNames() {
			if v, ok := data[name]; ok {
				values[blockKey(id, name)] = v
			}
		}
	}

	return values
}

// applyBlocks are the rows with the submitted values written in. A row of an
// unregistered kind keeps its stored values: dropping a block type must not
// make its pages unsavable.
func (c *CMS) applyBlocks(rows []map[string]any, form map[string]any) []any {
	out := make([]any, 0, len(rows))
	for _, stored := range rows {
		entry, ok := c.blocks[rowKind(stored)]
		if !ok {
			out = append(out, stored)

			continue
		}
		row := cloneMap(stored)
		id := rowID(row)
		if active, ok := form[blockKey(id, "active")]; ok {
			b, isBool := active.(bool)
			row["active"] = !isBool || b
		}
		if sort, ok := intValue(form[blockKey(id, "sort")]); ok {
			row["sort"] = sort
		}
		if _, shared := sharedRef(row); !shared {
			data := cloneMap(asMap(row["data"]))
			for _, name := range entry.fieldNames() {
				if v, ok := form[blockKey(id, name)]; ok {
					data[name] = v
				}
			}
			row["data"] = data
		}
		out = append(out, row)
	}

	return out
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}

	return out
}

// newBlockRow is a new, empty block of kind after the last one.
func newBlockRow(kind string, rows []any) map[string]any {
	last := int64(-1)
	for _, raw := range rows {
		if n, ok := intValue(asMap(raw)["sort"]); ok && n > last {
			last = n
		}
	}

	return map[string]any{
		"id": strings.ToLower(str.ULID()), "kind": kind, "active": true, "sort": last + 1, "data": map[string]any{},
	}
}

// blockTarget is what the block tabs edit: a page, or a layout's block list
// field stored in the tbtop_layouts row slot.
type blockTarget struct {
	page    *PageRow
	slot    string
	label   string
	content []any
}

// blockEditor is what the save, add and remove handlers share: they all
// write the target and reload.
type blockEditor struct {
	c      *CMS
	target blockTarget
	reload string
}

// blockChange is a change to the block list on top of the submitted values.
type blockChange struct {
	op     string // add, addShared, remove, detach, share
	kind   string
	shared int64
	id     string
}

func (e *blockEditor) targetName(ctx *admin.Ctx) string {
	if e.target.page == nil {
		return e.target.label
	}
	if name := e.target.page.NameIn(ctx.Locale); name != "" {
		return name
	}

	return "page"
}

// save writes the submitted values and change, then reloads the editor.
func (e *blockEditor) save(ctx *admin.ActionCtx, form map[string]any, change *blockChange) (admin.Outcome, error) {
	content := e.c.applyBlocks(blockRows(e.target.content), form)
	message := tr(ctx.Ctx, "common.port.saved")
	if change != nil {
		var halt admin.Outcome
		var err error
		content, message, halt, err = e.change(ctx, content, change)
		if halt != nil || err != nil {
			return halt, err
		}
	}
	if e.target.page != nil {
		msg, err := e.c.savePageForm(ctx, e.target.page, form, content)
		// A stale form reloads with the latest version, as PHP's answer: the
		// message says the edits were dropped and Revisions has the rest.
		if errors.Is(err, errPageConflict) {
			return admin.NewEffects().Notify(tr(ctx.Ctx, "pages.conflict.message"), "error").Redirect(e.reload), nil
		}
		if err != nil {
			return nil, err
		}
		// Refused: the editor keeps the unsaved edits, PHP's notify-only answer.
		if msg != "" {
			return admin.NewEffects().Notify(msg, "error"), nil
		}
	} else if err := e.c.store.saveLayout(ctx, e.target.slot, layoutContent, content); err != nil {
		return nil, err
	}

	return admin.NewEffects().Notify(message).Redirect(e.reload), nil
}

func findRow(content []any, id string) map[string]any {
	for _, raw := range content {
		if row := asMap(raw); row != nil && rowID(row) == id {
			return row
		}
	}

	return nil
}

func (e *blockEditor) change(ctx *admin.ActionCtx, content []any, ch *blockChange) ([]any, string, admin.Outcome, error) {
	reload := admin.NewEffects().Redirect(e.reload)
	switch ch.op {
	case "add":
		return append(content, newBlockRow(ch.kind, content)), tr(ctx.Ctx, "pages.port.block_added"), nil, nil
	case "remove":
		content = slices.DeleteFunc(content, func(raw any) bool { return rowID(asMap(raw)) == ch.id })

		return content, tr(ctx.Ctx, "pages.port.block_removed"), nil, nil
	case "addShared":
		shared, err := e.c.store.sharedBlock(ctx, ch.shared)
		if err != nil || shared == nil {
			return nil, "", admin.NewEffects().Notify(tr(ctx.Ctx, "pages.port.that_shared_block_is_gone"), "error"), err
		}
		row := newBlockRow(shared.Kind, content)
		delete(row, "data")
		row["shared"] = shared.ID

		return append(content, row), tr(ctx.Ctx, "pages.port.shared_block_placed"), nil, nil
	case "detach":
		row := findRow(content, ch.id)
		if row == nil {
			return nil, "", reload, nil
		}
		data := map[string]any{}
		if ref, ok := sharedRef(row); ok {
			source, err := e.c.store.sharedBlock(ctx, ref)
			if err != nil {
				return nil, "", nil, err
			}
			if source != nil {
				data = source.Data()
			}
		}
		delete(row, "shared")
		row["data"] = data

		return content, tr(ctx.Ctx, "pages.port.detached_this_copy_is_edited"), nil, nil
	case "share":
		row := findRow(content, ch.id)
		if row == nil {
			return nil, "", reload, nil
		}
		kind := rowKind(row)
		name := fmt.Sprintf("%s (%s)", e.c.kindLabel(kind), e.targetName(ctx.Ctx))
		id, err := e.c.store.insertSharedBlock(ctx, name, kind, asMap(row["data"]))
		if err != nil {
			return nil, "", nil, err
		}
		delete(row, "data")
		row["shared"] = id

		return content, tr(ctx.Ctx, "pages.port.shared_edit_it_on_its"), nil, nil
	}

	return content, "", nil, nil
}

// kindLabel is a block kind's label, else the kind.
func (c *CMS) kindLabel(kind string) string {
	if entry, ok := c.blocks[kind]; ok {
		return entry.label()
	}

	return kind
}

// handler is an action that saves the form with change.
func (e *blockEditor) handler(change *blockChange) admin.ActionHandler {
	return func(ctx *admin.ActionCtx) (admin.Outcome, error) { return e.save(ctx, ctx.Form, change) }
}

// tabs are the block tabs of the target's stored blocks and the "Add block" tab.
func (e *blockEditor) tabs(s *admin.S, ctx *admin.PageCtx, ec *EditorContext) ([]*admin.TabSpec, error) {
	shared, err := e.c.store.sharedBlocks(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]SharedBlockRow{}
	for _, b := range shared {
		byID[b.ID] = b
	}
	var tabs []*admin.TabSpec
	for _, row := range blockRows(e.target.content) {
		if tab := e.tab(s, ctx, ec, row, byID); tab != nil {
			tabs = append(tabs, tab)
		}
	}
	add := []admin.Node{s.ActionsRow(e.addActions(s)...)}
	if len(shared) > 0 {
		var actions []*admin.ActionBuilder
		for _, b := range shared {
			actions = append(actions, s.Action(fmt.Sprintf("addShared_%d", b.ID)).Label(b.Name).Icon("copy").
				Handle(e.handler(&blockChange{op: "addShared", shared: b.ID}), admin.NeedForm))
		}
		add = append(add, muted(s, tr(ctx.Ctx, "pages.port.or_place_a_shared_block")), s.ActionsRow(actions...))
	}
	tabs = append(tabs, s.Tab("+ "+tr(ctx.Ctx, "pages.port.add_block")).Name("add_block").Children(add...))

	return tabs, nil
}

func (e *blockEditor) addActions(s *admin.S) []*admin.ActionBuilder {
	var out []*admin.ActionBuilder
	for _, kind := range e.c.blockOrder {
		out = append(out, s.Action("addBlock_"+kind).Label(e.c.kindLabel(kind)).Icon("plus").
			Handle(e.handler(&blockChange{op: "add", kind: kind}), admin.NeedForm))
	}

	return out
}

// tab is one stored row's tab: its fields (renamed, then as their field type
// shows them) or, for a shared one, where it comes from; active and sort, and
// the row's actions. nil for a row of an unregistered kind.
func (e *blockEditor) tab(s *admin.S, ctx *admin.PageCtx, ec *EditorContext, row map[string]any, shared map[int64]SharedBlockRow) *admin.TabSpec {
	entry, ok := e.c.blocks[rowKind(row)]
	if !ok {
		return nil
	}
	id := rowID(row)
	ref, isRef := sharedRef(row)
	source, found := shared[ref]
	found = found && source.Kind == rowKind(row)
	if isRef && !found {
		return s.Tab(tr(ctx.Ctx, "pages.port.shared_block_is_missing")).Name(blockKey(id, "tab")).Badge("!").Children(
			muted(s, tr(ctx.Ctx, "pages.port.the_shared_block_this_place")),
			s.ActionsRow(e.removeAction(s, ctx.Ctx, id)),
		)
	}
	var body admin.Node
	label := entry.label()
	if isRef {
		label = entry.label() + " · " + source.Name
		edit := s.Action("editShared_" + id).Label(tr(ctx.Ctx, "shared-blocks.reference.edit_source")).Icon("pencil").
			URL(ctx.URL("cms.shared-blocks.edit", source.ID))
		body = s.Stack(
			muted(s, tr(ctx.Ctx, "shared-blocks.reference.info", "name", source.Name)),
			s.ActionsRow(edit, e.detachAction(s, ctx.Ctx, id)),
		)
	} else {
		nodes := e.c.renamedForm(entry.fields(s), func(name string) string { return blockKey(id, name) }, ec)
		body = s.Stack(s.Stack(nodes...), s.ActionsRow(e.shareAction(s, ctx.Ctx, id)))
	}
	tab := s.Tab(label).Name(blockKey(id, "tab")).Children(
		body,
		s.Row(
			s.Boolean(blockKey(id, "active")).Label(tr(ctx.Ctx, "pages.blocks.active")),
			s.Number(blockKey(id, "sort")).Label(tr(ctx.Ctx, "pages.port.sort")),
		),
		s.ActionsRow(e.removeAction(s, ctx.Ctx, id)),
	)
	if row["active"] == false {
		tab = tab.Badge("·")
	}

	return tab
}

// renamedForm is a form's nodes with every submitted field renamed and shown
// as its field type wants it in the editor.
func (c *CMS) renamedForm(nodes []admin.Node, rename func(string) string, ec *EditorContext) []admin.Node {
	shown := map[admin.Field]admin.Field{}
	for _, f := range formFields(nodes) {
		admin.Rename(f, rename(f.FieldName()))
		shown[f] = c.editorField(f, ec)
	}
	out := make([]admin.Node, len(nodes))
	for i, n := range nodes {
		out[i] = n
		if f, ok := n.(admin.Field); ok && shown[f] != nil {
			out[i] = shown[f]
		}
	}

	return out
}

func (e *blockEditor) detachAction(s *admin.S, ctx *admin.Ctx, id string) *admin.ActionBuilder {
	return s.Action("detachShared_"+id).Label(tr(ctx, "shared-blocks.reference.detach")).
		Confirm(tr(ctx, "pages.port.detach_this_block"), tr(ctx, "pages.port.this_place_gets_its_own")).
		Handle(e.handler(&blockChange{op: "detach", id: id}), admin.NeedForm)
}

func (e *blockEditor) shareAction(s *admin.S, ctx *admin.Ctx, id string) *admin.ActionBuilder {
	return s.Action("shareBlock_"+id).Label(tr(ctx, "shared-blocks.share.action")).Icon("copy").
		Color(admin.ColorPrimary).Outlined().
		Confirm(tr(ctx, "shared-blocks.share.title"), tr(ctx, "pages.port.its_content_moves_to_a")).
		Handle(e.handler(&blockChange{op: "share", id: id}), admin.NeedForm)
}

func (e *blockEditor) removeAction(s *admin.S, ctx *admin.Ctx, id string) *admin.ActionBuilder {
	return s.Action("removeBlock_"+id).Label(tr(ctx, "pages.blocks.remove")).Color(admin.ColorDanger).
		Confirm(tr(ctx, "pages.port.remove_this_block"), tr(ctx, "pages.port.unsaved_changes_here_are_saved")).
		Handle(e.handler(&blockChange{op: "remove", id: id}), admin.NeedForm)
}
