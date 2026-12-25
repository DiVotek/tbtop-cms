package cms

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* The block editor shared by the page editor and a layout area: one tab per
stored block, its fields renamed block_{id}_{field}, plus an "Add block" tab. A
shared block's tab has no fields: it links to the shared block and can detach
it; an inline block can be made shared. A row the site skips (an unregistered
kind, a missing or other-kind shared block) has no tab: Problem blocks lists it. */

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

	// Inactive: the add is saved at once, outside the page's Save,
	// so an empty block must not go live on a published page; the editor
	// switches it on once it is filled in.
	return map[string]any{
		"id": newBlockID(), "kind": kind, "active": false, "sort": last + 1, "data": map[string]any{},
	}
}

// blockTarget is what the block tabs edit: a page, or a layout's block list
// field stored in the tbtop_layouts row slot.
type blockTarget struct {
	// page is the page as the editor shows it: with its draft over it.
	page *PageRow
	// live is the page's stored row; draft its draft, nil for none; drafting
	// that edits go to it.
	live     *PageRow
	draft    *pageDraft
	drafting bool
	slot     string
	label    string
	content  []any
}

// blockEditor is what the save, add and remove handlers share: they all
// write the target and reload.
type blockEditor struct {
	c      *CMS
	target blockTarget
	reload string
	// shared are the shared blocks by id, loaded by tabs.
	shared map[int64]SharedBlockRow
}

// blockChange is a change to the block list on top of the submitted values.
type blockChange struct {
	op     string // add, addShared, remove, move, detach, share
	kind   string
	shared int64
	id     string
	// by is a move's step: -1 up, 1 down.
	by int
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

// save writes the submitted values and change (to the page's draft while its
// edits go there), then reloads the editor.
func (e *blockEditor) save(ctx *admin.ActionCtx, form map[string]any, change *blockChange) (admin.Outcome, error) {
	return e.write(ctx, form, change, false)
}

// publish writes the submitted values to the page itself and drops its draft.
func (e *blockEditor) publish(ctx *admin.ActionCtx, form map[string]any) (admin.Outcome, error) {
	return e.write(ctx, form, nil, true)
}

// write saves the form in one transaction with what change writes: a refused
// save leaves nothing behind.
func (e *blockEditor) write(ctx *admin.ActionCtx, form map[string]any, change *blockChange, publish bool) (admin.Outcome, error) {
	out, err := db.TransactionValue(ctx, func(tx context.Context) (admin.Outcome, error) {
		in, inner := *ctx, *ctx.Ctx
		inner.Context = tx
		in.Ctx = &inner

		return e.writeIn(&in, form, change, publish)
	})
	// A stale form reloads with the latest version: the
	// message says the edits were dropped and Revisions has the rest.
	if errors.Is(err, errPageConflict) {
		return admin.NewEffects().Notify(tr(ctx.Ctx, "pages.conflict.message"), "error").Redirect(e.reload), nil
	}

	return out, err
}

func (e *blockEditor) writeIn(ctx *admin.ActionCtx, form map[string]any, change *blockChange, publish bool) (admin.Outcome, error) {
	content := e.c.applyBlocks(blockRows(e.target.content), form)
	message := tr(ctx.Ctx, "common.port.saved")
	switch {
	case !e.target.drafting:
	case publish:
		message = tr(ctx.Ctx, "pages.drafts.published")
	default:
		message = tr(ctx.Ctx, "pages.drafts.saved")
	}
	if change != nil {
		var halt admin.Outcome
		var err error
		content, message, halt, err = e.change(ctx, content, change)
		if halt != nil || err != nil {
			return halt, err
		}
	}
	if e.target.page != nil {
		if change != nil {
			form = e.structuralForm(form)
		}
		why, err := e.c.savePageForm(ctx, e.target, form, content, publish)
		if err != nil {
			return nil, err
		}
		// Refused: the message sits under its field and the editor keeps the
		// unsaved edits.
		if why.refused() {
			return nil, why.invalid()
		}
	} else if err := e.c.store.saveLayout(ctx, e.target.slot, layoutContent, content); err != nil {
		return nil, err
	}

	return admin.NewEffects().Notify(message).Redirect(e.reload), nil
}

// skipsGate: a structural action (add, remove, detach, share, a problem row's
// delete) saves the form outside Save, so on a published page the form's rules
// run first; a draft cannot leak, so there they do not block. A layout always
// runs them.
func (e *blockEditor) skipsGate() bool {
	return e.target.page != nil && (e.target.drafting || e.target.page.Status != "published")
}

// structuralForm is the form a structural action saves: the stored status,
// so it never publishes or unpublishes (the gate above reads that status);
// a pending status change waits for the validated Save.
func (e *blockEditor) structuralForm(form map[string]any) map[string]any {
	out := cloneMap(form)
	out["status"] = e.target.page.Status

	return out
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
	case "move":
		// The rows in display order trade places; the list is saved in that
		// order, each row's sort its index.
		rows := blockRows(content)
		i := slices.IndexFunc(rows, func(row map[string]any) bool { return rowID(row) == ch.id })
		if i < 0 || i+ch.by < 0 || i+ch.by >= len(rows) {
			return nil, "", reload, nil
		}
		rows[i], rows[i+ch.by] = rows[i+ch.by], rows[i]
		moved := make([]any, len(rows))
		for n, row := range rows {
			row["sort"] = int64(n)
			moved[n] = row
		}

		return moved, tr(ctx.Ctx, "pages.port.block_moved"), nil, nil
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
		if !e.c.mayEditShared(ctx.Ctx) {
			return nil, "", nil, &admin.HTTPError{Status: http.StatusForbidden, Message: "This action is unauthorized."}
		}
		row := findRow(content, ch.id)
		if row == nil {
			return nil, "", reload, nil
		}
		kind := rowKind(row)
		name := fmt.Sprintf("%s (%s)", e.c.kindLabel(ctx.Ctx, kind), e.targetName(ctx.Ctx))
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

// kindLabel is a block kind's label in the admin's locale, else the kind.
func (c *CMS) kindLabel(ctx *admin.Ctx, kind string) string {
	if entry, ok := c.blocks[kind]; ok {
		return entry.stockText(ctx, "label", entry.label())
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
	e.shared = map[int64]SharedBlockRow{}
	for _, b := range shared {
		e.shared[b.ID] = b
	}
	var shown []map[string]any
	for _, row := range blockRows(e.target.content) {
		if _, ok := e.c.blocks[rowKind(row)]; ok && e.c.blockProblem(row, e.shared) == "" {
			shown = append(shown, row)
		}
	}
	var tabs []*admin.TabSpec
	for i, row := range shown {
		tabs = append(tabs, e.tab(s, ctx, ec, row, i > 0, i < len(shown)-1))
	}
	add := []admin.Node{e.c.blockPicker(s, ctx.Ctx, e.addAction(s))}
	if len(shared) > 0 {
		var actions []*admin.ActionBuilder
		for _, b := range shared {
			actions = append(actions, s.Action(fmt.Sprintf("addShared_%d", b.ID)).Label(b.Name).Icon("copy").WithoutValidation(e.skipsGate()).
				Handle(e.handler(&blockChange{op: "addShared", shared: b.ID}), admin.NeedForm))
		}
		add = append(add, muted(s, tr(ctx.Ctx, "pages.port.or_place_a_shared_block")), s.ActionsRow(actions...))
	}
	tabs = append(tabs, s.Tab("+ "+tr(ctx.Ctx, "pages.port.add_block")).Name("add_block").Children(add...))

	return tabs, nil
}

func (e *blockEditor) addAction(s *admin.S) func(kind string) *admin.ActionBuilder {
	return func(kind string) *admin.ActionBuilder {
		return s.Action("addBlock_"+kind).WithoutValidation(e.skipsGate()).
			Handle(e.handler(&blockChange{op: "add", kind: kind}), admin.NeedForm)
	}
}

// tab is one stored row's tab: its fields (renamed, then as their field type
// shows them) or, for a shared one, where it comes from; active and sort, and
// the row's actions. A row the site skips has none: Problem blocks lists it.
// up and down say whether the row has a neighbour to trade places with.
func (e *blockEditor) tab(s *admin.S, ctx *admin.PageCtx, ec *EditorContext, row map[string]any, up, down bool) *admin.TabSpec {
	entry, ok := e.c.blocks[rowKind(row)]
	if !ok {
		return nil
	}
	id := rowID(row)
	ref, isRef := sharedRef(row)
	source := e.shared[ref]
	var body admin.Node
	label := e.c.kindLabel(ctx.Ctx, entry.kind)
	if isRef {
		label += " · " + source.Name
		edit := s.Action("editShared_" + id).Label(tr(ctx.Ctx, "shared-blocks.reference.edit_source")).Icon("pencil").
			URL(ctx.URL("cms.shared-blocks.edit", source.ID))
		actions := []*admin.ActionBuilder{e.detachAction(s, ctx.Ctx, id)}
		if e.c.mayEditShared(ctx.Ctx) {
			actions = append([]*admin.ActionBuilder{edit}, actions...)
		}
		body = s.Stack(
			muted(s, tr(ctx.Ctx, "shared-blocks.reference.info", "name", source.Name)),
			s.ActionsRow(actions...),
		)
	} else {
		nodes := e.c.renamedForm(entry.fields(s), func(name string) string { return blockKey(id, name) }, ec)
		requiredWhileActive(nodes, blockKey(id, "active"))
		body = s.Stack(s.Stack(nodes...))
		if e.c.mayEditShared(ctx.Ctx) {
			body = s.Stack(s.Stack(nodes...), s.ActionsRow(e.shareAction(s, ctx.Ctx, id)))
		}
	}
	tab := s.Tab(label).Name(blockKey(id, "tab")).Children(
		body,
		s.Row(
			s.Boolean(blockKey(id, "active")).Label(tr(ctx.Ctx, "pages.blocks.active")),
			s.Number(blockKey(id, "sort")).Label(tr(ctx.Ctx, "pages.port.sort")),
		),
		s.ActionsRow(e.rowActions(s, ctx.Ctx, id, up, down)...),
	)
	if row["active"] == false {
		tab = tab.Badge("·")
	}

	return tab
}

// requiredWhileActive makes each of the block's own fields required only
// while the block is active (required_unless:{active},false,0, per locale
// too), so an inactive block's empty fields do not block the save; a
// payload that drops the flag still requires them. Repeater rows keep their
// rules: only the field-level rule is gated.
func requiredWhileActive(nodes []admin.Node, active string) {
	for _, f := range formFields(nodes) {
		admin.ReplaceRules(f, func(rules []string) []string {
			for i, r := range rules {
				if r == "required" {
					rules[i] = "required_unless:" + active + ",false,0"
				}
			}

			return rules
		})
	}
}

// renamedForm is a form's nodes with every submitted field renamed and shown
// as its field type wants it in the editor, at any depth.
func (c *CMS) renamedForm(nodes []admin.Node, rename func(string) string, ec *EditorContext) []admin.Node {
	for _, f := range formFields(nodes) {
		admin.Rename(f, rename(f.FieldName()))
	}

	return admin.ReplaceFields(nodes, func(f admin.Field) admin.Field { return c.editorField(f, ec) })
}

func (e *blockEditor) detachAction(s *admin.S, ctx *admin.Ctx, id string) *admin.ActionBuilder {
	return s.Action("detachShared_"+id).Label(tr(ctx, "shared-blocks.reference.detach")).
		Confirm(tr(ctx, "pages.port.detach_this_block"), tr(ctx, "pages.port.this_place_gets_its_own")).
		WithoutValidation(e.skipsGate()).
		Handle(e.handler(&blockChange{op: "detach", id: id}), admin.NeedForm)
}

func (e *blockEditor) shareAction(s *admin.S, ctx *admin.Ctx, id string) *admin.ActionBuilder {
	return s.Action("shareBlock_"+id).Label(tr(ctx, "shared-blocks.share.action")).Icon("copy").
		Color(admin.ColorPrimary).Outlined().
		Confirm(tr(ctx, "shared-blocks.share.title"), tr(ctx, "pages.port.its_content_moves_to_a")).
		WithoutValidation(e.skipsGate()).
		Handle(e.handler(&blockChange{op: "share", id: id}), admin.NeedForm)
}

// rowActions are a block's move up and down (where it has a neighbour) and
// remove.
func (e *blockEditor) rowActions(s *admin.S, ctx *admin.Ctx, id string, up, down bool) []*admin.ActionBuilder {
	var actions []*admin.ActionBuilder
	if up {
		actions = append(actions, e.moveAction(s, ctx, id, -1))
	}
	if down {
		actions = append(actions, e.moveAction(s, ctx, id, 1))
	}

	return append(actions, e.removeAction(s, ctx, id))
}

// moveAction trades the block's place with its neighbour; like the other
// structural actions it saves the form's edits too.
func (e *blockEditor) moveAction(s *admin.S, ctx *admin.Ctx, id string, by int) *admin.ActionBuilder {
	name, label, icon := "moveBlockUp_", "pages.starter_blocks.move_up", "arrow-up"
	if by > 0 {
		name, label, icon = "moveBlockDown_", "pages.starter_blocks.move_down", "arrow-down"
	}

	return s.Action(name+id).Label(tr(ctx, label)).Icon(icon).Outlined().
		WithoutValidation(e.skipsGate()).
		Handle(e.handler(&blockChange{op: "move", id: id, by: by}), admin.NeedForm)
}

func (e *blockEditor) removeAction(s *admin.S, ctx *admin.Ctx, id string) *admin.ActionBuilder {
	return s.Action("removeBlock_"+id).Label(tr(ctx, "pages.blocks.remove")).Color(admin.ColorDanger).
		Confirm(tr(ctx, "pages.port.remove_this_block"), tr(ctx, "pages.port.unsaved_changes_here_are_saved")).
		WithoutValidation(e.skipsGate()).
		Handle(e.handler(&blockChange{op: "remove", id: id}), admin.NeedForm)
}
