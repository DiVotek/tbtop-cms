package cms

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

/* Collections in the admin: one page with a tab per collection (the built-ins
first), each an entries table (drag to reorder, click to edit, delete per row,
a Deleted tab to restore from or delete for good) and an "Add" modal; an entry's page, saved with optimistic locking; and POST
{admin}/entry-search, the collection field's picker. */

// collectionTabs is the tabs block's name: ?tab[collections]=key opens one.
const collectionTabs = "collections"

// entrySearchLimit is how many entries one search offers.
const entrySearchLimit = 20

func entriesTableName(key string) string { return "entries_" + strings.ReplaceAll(key, "-", "_") }

func (c *CMS) collectionsPage() *admin.Page {
	return &admin.Page{
		Path: "cms/collections", Name: "cms.collections", Title: "Collections", TitleFn: trFn("collections.title"),
		Nav:  &admin.NavEntry{Label: "Collections", LabelFn: navFn("nav.items.collections"), Group: "Content", Icon: "library", Order: 50},
		View: c.collectionsView,
	}
}

// collectionListURL is the Collections page with key's tab open.
func collectionListURL(ctx *admin.Ctx, key string) string {
	return ctx.URL("cms.collections") + "?" + url.Values{"tab[" + collectionTabs + "]": {key}}.Encode()
}

func (c *CMS) collectionsView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	ec, err := c.editorContext(ctx.Ctx)
	if err != nil {
		return nil, err
	}
	open := ctx.Request.URL.Query().Get("tab[" + collectionTabs + "]")
	var tabs []*admin.TabSpec
	for _, key := range c.collectionKeys {
		col := c.collections[key]
		tab := s.Tab(collectionLabel(ctx.Ctx, col, false)).Name(key).Children(
			s.Flex(s.Spacer(), c.createEntryAction(s, ctx.Ctx, col, ec)).Justify("end"),
			c.entriesTable(s, ctx.Ctx, col),
		)
		if key == open {
			tab = tab.Active()
		}
		tabs = append(tabs, tab)
	}

	return s.Tabs(tabs...).Name(collectionTabs), nil
}

func (c *CMS) entriesTable(s *admin.S, ctx *admin.Ctx, col Collection) *admin.TableBuilder {
	key, name := col.Key(), entriesTableName(col.Key())

	return s.Table(name).
		Source(admin.TableSource{Table: tableEntries}).
		Query(func(*admin.Ctx) (any, error) { return db.Table(tableEntries).WhereEq("collection", key), nil }).
		Columns(
			admin.Col("title").Label(tr(ctx, "collections.columns.title")).Emphasized().
				FormatUsing(func(v any, row admin.Row) any {
					if s := asString(v); s != "" {
						return s
					}

					return "#" + admin.ToString(row["id"])
				}),
			admin.Col("status").Label(tr(ctx, "collections.fields.status")).Badge(admin.Badges{
				EntryPublished: {Label: tr(ctx, "common.published"), Color: admin.ColorSuccess},
				EntryDraft:     {Label: tr(ctx, "common.draft"), Color: admin.ColorGray},
			}),
			admin.Col("updated_at").Label(tr(ctx, "collections.columns.updated_at")).Datetime(),
			// Off by default: projected so the row actions tell trashed rows apart.
			admin.Col("deleted_at").Label(tr(ctx, "collections.columns.deleted_at")).Datetime().Toggleable(true, true),
		).
		// The first tab is the one rows are dragged in.
		Tabs(
			admin.NewTab("all").Label(tr(ctx, "collections.tabs.all")).
				Query(func(_ *admin.Ctx, q any) (any, error) { return q.(*db.Query).WhereNull("deleted_at"), nil }),
			admin.NewTab("deleted").Label(tr(ctx, "common.deleted")).Count().Description(tr(ctx, "collections.tabs.deleted_description")).
				Query(func(_ *admin.Ctx, q any) (any, error) { return q.(*db.Query).WhereNotNull("deleted_at"), nil }),
		).
		Selects("id").
		Searchable("title").
		Reorderable("sort_order", c.reorderEntries(key)).
		RecordURL(func(row admin.Row) string {
			if row["deleted_at"] != nil {
				return ""
			}

			return ctx.URL("cms.collections.edit", key, row["id"])
		}).
		RowActions(
			c.deleteEntryAction(s, ctx, key, name),
			c.restoreEntryAction(s, ctx, key, name),
			c.forceDeleteEntryAction(s, ctx, key, name),
		).
		EmptyState(tr(ctx, "collections.empty.title"), tr(ctx, "collections.empty.description"), "library")
}

// reorderEntries writes each id's index to sort_order, as the admin's own
// reorder does, and moves the content version so the site follows.
func (c *CMS) reorderEntries(key string) admin.ReorderUsing {
	return func(actx *admin.ActionCtx, ids []any, _ any) (*admin.Effects, error) {
		err := db.Transaction(actx, func(ctx context.Context) error {
			for index, id := range ids {
				if _, err := db.Table(tableEntries).WhereEq("collection", key).WhereEq("id", id).WhereNull("deleted_at").
					Update(ctx, db.Values{"sort_order": index}); err != nil {
					return err
				}
			}

			return c.store.bumped(ctx, nil)
		})

		return nil, err
	}
}

func (c *CMS) deleteEntryAction(s *admin.S, ctx *admin.Ctx, key, table string) *admin.ActionBuilder {
	return RowDelete(s, ctx, table+"Delete", tr(ctx, "tbtop-admin::action.delete"),
		tr(ctx, "collections.actions.delete_title"), tr(ctx, "collections.actions.delete_confirm"),
		entryRowHandler(c.store.trashEntry, key, table, "collections.actions.deleted")).
		HiddenIf(admin.CondNotEmpty("deleted_at"))
}

func (c *CMS) restoreEntryAction(s *admin.S, ctx *admin.Ctx, key, table string) *admin.ActionBuilder {
	return RowButton(s.Action(table+"Restore"), "rotate-ccw", tr(ctx, "tbtop-admin::action.restore")).
		Handle(entryRowHandler(c.store.restoreEntry, key, table, "collections.actions.restored"), admin.NeedRow).
		HiddenIf(admin.CondEmpty("deleted_at"))
}

func (c *CMS) forceDeleteEntryAction(s *admin.S, ctx *admin.Ctx, key, table string) *admin.ActionBuilder {
	return RowDelete(s, ctx, table+"ForceDelete", tr(ctx, "tbtop-admin::action.force_delete"),
		tr(ctx, "tbtop-admin::force_delete.confirm.title"), tr(ctx, "tbtop-admin::force_delete.confirm.body"),
		entryRowHandler(c.store.forceDeleteEntry, key, table, "collections.actions.force_deleted")).
		HiddenIf(admin.CondEmpty("deleted_at"))
}

// entryRowHandler runs move on the clicked entry of the table's collection (a
// row of another one is not touched through it) and says done.
func entryRowHandler(move func(ctx context.Context, key string, id int64) (bool, error), key, table, done string) admin.ActionHandler {
	return func(actx *admin.ActionCtx) (admin.Outcome, error) {
		id, ok := clickedID(actx)
		if !ok {
			return nil, notFoundError(tr(actx.Ctx, "collections.port.no_entry"))
		}
		moved, err := move(actx, key, id)
		if err != nil {
			return nil, err
		}
		if !moved {
			return nil, notFoundError(tr(actx.Ctx, "collections.port.no_entry"))
		}

		return admin.NewEffects().Notify(tr(actx.Ctx, done)).RefreshTable(table), nil
	}
}

// entryFields are the collection's fields as the editor shows them (the
// built-ins' labels in the admin's locale), then the status select.
func (c *CMS) entryFields(s *admin.S, ctx *admin.Ctx, col Collection, ec *EditorContext) []admin.Node {
	nodes := col.Fields(s)
	builtIn := isBuiltInCollection(col.Key())
	for _, f := range formFields(nodes) {
		if key := "collections." + col.Key() + ".fields." + f.FieldName(); builtIn && hasUIString(ctx, key) {
			callFluent(f, "Label", tr(ctx, key))
		}
	}
	nodes = c.renamedForm(nodes, func(name string) string { return name }, ec)

	return append(nodes, s.Select("status").Label(tr(ctx, "collections.fields.status")).Required().Options(
		admin.Opt(EntryPublished, tr(ctx, "common.published")),
		admin.Opt(EntryDraft, tr(ctx, "common.draft")),
	).Rules("in:"+EntryDraft+","+EntryPublished))
}

// entryData is the collection's fields from the form; a field the form did
// not post keeps what is stored.
func entryData(col Collection, form, stored map[string]any) map[string]any {
	data := map[string]any{}
	for _, f := range collectionFields(col) {
		name := f.FieldName()
		if v, ok := form[name]; ok {
			data[name] = v
		} else if v, ok := stored[name]; ok {
			data[name] = v
		}
	}

	return data
}

func entryStatus(form map[string]any) string {
	if form["status"] == EntryPublished {
		return EntryPublished
	}

	return EntryDraft
}

// entryTitle is the title field's value in locale (else fallback, else any
// locale), for the title column: "" when blank.
func entryTitle(col Collection, data map[string]any, locale, fallback string) string {
	value := data[titleField(col)]
	if m, ok := value.(map[string]any); ok {
		value = localizedWithFallback(m, locale, fallback)
		if asString(value) == "" {
			for _, k := range sortedKeys(m) {
				if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
					value = s

					break
				}
			}
		}
	}
	switch v := value.(type) {
	case string:
		return truncateRunes(strings.TrimSpace(v), 255)
	case float64, bool:
		return admin.ToString(v)
	}

	return ""
}

func (c *CMS) createEntryAction(s *admin.S, ctx *admin.Ctx, col Collection, ec *EditorContext) *admin.ActionBuilder {
	suffix := "_" + strings.ReplaceAll(col.Key(), "-", "_")
	title := tr(ctx, "collections.actions.new", "name", collectionLabel(ctx, col, true))
	create := s.Action("entryCreateSave"+suffix).Label(tr(ctx, "tbtop-admin::action.create")).Color(admin.ColorPrimary).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			data := entryData(col, actx.Form, nil)
			id, err := c.store.insertEntry(actx, col.Key(), entryTitle(col, data, ec.Locale, ec.Locale), entryStatus(actx.Form), data)
			if err != nil {
				return nil, err
			}

			return admin.NewEffects().CloseModal().Notify(tr(actx.Ctx, "tbtop-admin::entity.update.success")).
				Redirect(actx.URL("cms.collections.edit", col.Key(), id)), nil
		}, admin.NeedForm)
	form := s.Form("entryCreate"+suffix, append(c.entryFields(s, ctx, col, ec), ModalFooter(s, ctx, "entryCreateCancel"+suffix, create))...).
		Record(map[string]any{"status": EntryPublished})

	return s.Action("entryCreate"+suffix).Label(title).Icon("plus").Color(admin.ColorPrimary).Modal(title, form)
}

func (c *CMS) collectionEntryPage() *admin.Page {
	return &admin.Page{
		Path: "cms/collections/{collection}/{entry}/edit", Name: "cms.collections.edit", Title: "Edit entry", TitleFn: trFn("collections.port.edit_entry"),
		Breadcrumbs: func(ctx *admin.PageCtx) []admin.Crumb {
			key := ctx.Params["collection"]
			label := key
			if col, ok := c.collections[key]; ok {
				label = collectionLabel(ctx.Ctx, col, false)
			}

			return []admin.Crumb{
				{Label: tr(ctx.Ctx, "collections.title"), URL: collectionListURL(ctx.Ctx, key)},
				{Label: label, URL: collectionListURL(ctx.Ctx, key)},
				{Label: "#" + ctx.Params["entry"]},
			}
		},
		View: c.collectionEntryEditor,
	}
}

func (c *CMS) collectionEntryEditor(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	col, ok := c.collections[ctx.Params["collection"]]
	if !ok {
		return nil, notFoundError(tr(ctx.Ctx, "collections.port.no_collection"))
	}
	id, ok := idParam(ctx, "entry")
	if !ok {
		return nil, notFoundError(tr(ctx.Ctx, "collections.port.no_entry"))
	}
	entry, err := c.store.entry(ctx, id)
	if err != nil {
		return nil, err
	}
	if entry == nil || entry.Collection != col.Key() {
		return nil, notFoundError(tr(ctx.Ctx, "collections.port.no_entry"))
	}
	ec, err := c.editorContext(ctx.Ctx)
	if err != nil {
		return nil, err
	}
	stored := entry.Data()
	record := map[string]any{"status": entry.Status, "lock_version": entry.LockVersion}
	for k, v := range stored {
		record[k] = v
	}
	reload := ctx.URL("cms.collections.edit", col.Key(), id)
	buttons := EditButtons{Save: tr(ctx.Ctx, "tbtop-admin::action.save"), Cancel: collectionListURL(ctx.Ctx, col.Key())}
	children := []admin.Node{s.Number("lock_version").SetMeta("hidden", true)}
	children = append(children, c.entryFields(s, ctx.Ctx, col, ec)...)
	form := EditForm(s, ctx.Ctx, "entryEditor", buttons, children...).Record(record).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			lock, ok := intValue(in["lock_version"])
			if !ok {
				lock = entry.LockVersion
			}
			data := entryData(col, in, stored)
			saved, err := c.store.updateEntry(actx, id, lock, entryTitle(col, data, ec.Locale, ec.Locale), entryStatus(in), data)
			if err != nil {
				return nil, err
			}
			if !saved {
				return admin.NewEffects().Notify(tr(actx.Ctx, "collections.conflict"), "error").Redirect(reload), nil
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "tbtop-admin::entity.update.success")).Redirect(reload), nil
		})
	name := entryTitle(col, stored, ui(ctx.Ctx), ec.Locale)
	if name == "" {
		name = fmt.Sprintf("#%d", id)
	}
	title := tr(ctx.Ctx, "collections.edit_title", "collection", collectionLabel(ctx.Ctx, col, false), "name", name)

	return s.Stack(heading(s, title), form), nil
}

// entrySearch is POST {admin}/entry-search: {collection, search} → the
// first 20 entries by the editor's order whose title holds search;
// {collection, ids} → those entries in the order given. Drafts are offered
// and marked; one in the trash is only looked up by id, marked too. Admins only.
func (c *CMS) entrySearch(r *web.Request) *web.Response {
	userID := auth.ID(r.Context())
	if userID == "" {
		return web.Abort(401)
	}
	if ok, err := c.IsAdmin(r.Context(), userID); err != nil {
		return web.Fail(err)
	} else if !ok {
		return web.Abort(403)
	}
	input, bad := apiInput(r)
	if bad != nil {
		return web.JSON(map[string]any{"options": []any{}})
	}
	key := asString(input["collection"])
	col, ok := c.collections[key]
	if !ok {
		return web.JSON(map[string]any{"options": []any{}})
	}
	languages, err := c.store.languages(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	locale := ""
	for _, l := range languages {
		if l.IsDefault {
			locale = l.Locale
		}
	}
	var rows []EntryRow
	if raw, ok := input["ids"]; ok {
		ids := pageIDs(raw)
		found := []EntryRow{}
		if len(ids) > 0 {
			if found, err = c.store.entriesByID(r.Context(), key, ids); err != nil {
				return web.Fail(err)
			}
		}
		byID := map[int64]EntryRow{}
		for _, row := range found {
			byID[row.ID] = row
		}
		for _, id := range ids {
			if row, ok := byID[id]; ok {
				rows = append(rows, row)
			}
		}
	} else {
		search := ""
		if s, ok := input["search"].(string); ok {
			search = strings.TrimSpace(s)
		} else if v := input["search"]; v != nil {
			search = strings.TrimSpace(admin.ToString(v))
		}
		if rows, err = c.store.searchEntries(r.Context(), key, search, entrySearchLimit); err != nil {
			return web.Fail(err)
		}
	}
	options := []any{}
	for _, row := range rows {
		label := entryTitle(col, row.Data(), locale, locale)
		if label == "" {
			label = fmt.Sprintf("#%d", row.ID)
		}
		options = append(options, map[string]any{
			"value": fmt.Sprintf("%d", row.ID), "label": label, "draft": row.Status != EntryPublished, "deleted": row.DeletedAt != nil,
		})
	}

	return web.JSON(map[string]any{"options": options})
}

func hasUIString(ctx *admin.Ctx, key string) bool { return lang.Has(ctx, ui(ctx), key) }
