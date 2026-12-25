package cms

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/db"
)

/* The pages list: a tab for the pages people write (and per type, when they
have several), one per source-backed type, one for the system pages and one
for the trash, filters
by parent, status and SEO state, a New modal and the row actions (view on
site, duplicate, restore, delete for good). Rows are in tree order
(admin_pages_order.go). */

// pagesTable is the pages list table's name.
const pagesTable = "cms_pages"

func (c *CMS) pagesIndexPage() *admin.Page {
	return &admin.Page{
		Path: "cms/pages", Name: "cms.pages", Title: "Pages", TitleFn: trFn("pages.title"),
		Nav: &admin.NavEntry{Label: "Pages", LabelFn: navFn("nav.items.pages"), Group: "Content", Icon: "files", Order: 10},
		Breadcrumbs: func(ctx *admin.PageCtx) []admin.Crumb {
			return []admin.Crumb{{Label: tr(ctx.Ctx, "nav.groups.content")}, {Label: tr(ctx.Ctx, "nav.items.pages")}}
		},
		HeaderActions: func(s *admin.S, ctx *admin.PageCtx) []admin.Node {
			return []admin.Node{c.pageCreateAction(s, ctx.Ctx)}
		},
		View: c.pagesList,
	}
}

// pageListData is what the list's cells look up: every page's name in the
// default locale (trashed ones too) and the live pages' default-locale paths.
type pageListData struct {
	names map[int64]string
	paths map[int64]string
	// authors are the names of the users who last updated a page, by user id.
	authors map[string]string
	// drafts are the pages with edits not published yet.
	drafts map[int64]bool
}

func (c *CMS) loadPageListData(ctx context.Context, def string) (pageListData, error) {
	d := pageListData{names: map[int64]string{}, paths: map[int64]string{}}
	rows, err := db.Table(tablePages).Select("id", "name", "updated_by").Get[PageRow](ctx)
	if err != nil {
		return d, err
	}
	var editors []string
	for i := range rows {
		d.names[rows[i].ID] = rows[i].NameIn(def)
		editors = append(editors, derefString(rows[i].UpdatedBy))
	}
	if d.authors, err = c.authorNames(ctx, editors); err != nil {
		return d, err
	}
	edited, err := c.draftIDs(ctx)
	if err != nil {
		return d, err
	}
	d.drafts = map[int64]bool{}
	for _, id := range edited {
		d.drafts[id] = true
	}
	slugs, err := db.Table(tableSlugs).WhereEq("locale", def).Get[SlugRow](ctx)
	for _, s := range slugs {
		d.paths[s.PageID] = s.Path
	}

	return d, err
}

func (c *CMS) pagesList(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	t := func(key string, pairs ...string) string { return tr(ctx.Ctx, key, pairs...) }
	def := ctx.DefaultLocale()
	data, err := c.loadPageListData(ctx, def)
	if err != nil {
		return nil, err
	}
	filterParents, err := c.parentsWithChildren(ctx, def)
	if err != nil {
		return nil, err
	}
	tabs, err := c.pageTabs(ctx.Ctx, t)
	if err != nil {
		return nil, err
	}
	at := now(ctx)
	filters := []admin.Field{
		s.Select("parent_id").Label(t("pages.fields.parent")).Options(filterParents...).
			FilterUsing(func(_ *admin.Ctx, q any, v any) (any, error) {
				return q.(*db.Query).WhereEq("parent_id", asString(v)), nil
			}),
		s.Select("display_state").Label(t("pages.fields.status")).Options(
			admin.Opt("draft", t("pages.status.draft")), admin.Opt("scheduled", t("pages.status.scheduled")),
			admin.Opt("published", t("pages.status.published")), admin.Opt("expired", t("pages.status.expired")),
		).FilterUsing(c.pageStateFilter(func(p *PageRow) string { return displayState(p, now(ctx)) })),
		s.Select("seo_state").Label(t("pages.columns.seo")).Options(
			admin.Opt("fail", t("pages.seo_state.fail")), admin.Opt("warn", t("pages.seo_state.warn")),
			admin.Opt("pass", t("pages.seo_state.pass")),
		).FilterUsing(c.pageStateFilter(c.seoState)),
	}
	edited := t("pages.drafts.edited")
	if c.cfg.Drafts {
		filters = append(filters, s.Select("draft_state").Label(t("pages.drafts.column")).Options(admin.Opt("edited", edited)).
			FilterUsing(func(_ *admin.Ctx, q any, _ any) (any, error) {
				return q.(*db.Query).WhereIn("id", db.Table(tablePageDrafts).Select("page_id")), nil
			}))
	}
	table := s.Table(pagesTable).
		Source(admin.TableSource{Table: tablePages}).
		Query(func(*admin.Ctx) (any, error) { return db.Table(tablePages), nil }).
		Selects("id", "parent_id", "status", "published_at", "unpublish_at", "title", "summary", "is_indexable", "is_system", "system_key", "updated_by").
		Columns(
			admin.Col("name").Label(t("pages.columns.title")).Translatable().Emphasized().Sortable(),
			admin.Col("type").Label(t("pages.fields.type")).Muted().Uppercase().
				FormatUsing(func(v any, _ admin.Row) any { return c.typeLabel(ctx.Ctx, asString(v)) }),
			// Only once a host registers a subtype: before that every row would be blank.
			admin.Col("subtype").Label(t("pages.fields.subtype")).Muted().Uppercase().
				FormatUsing(func(v any, _ admin.Row) any { return c.typeLabel(ctx.Ctx, asString(v)) }).
				Visible(func(*admin.Ctx) bool { return len(c.baseTypeOrder()) < len(c.typeOrder) }),
			admin.Col("parent_name").Label(t("pages.fields.parent")).Muted().Computed().
				FormatUsing(func(_ any, row admin.Row) any {
					if id, ok := positiveID(row["parent_id"]); ok {
						return data.names[id]
					}

					return ""
				}),
			admin.Col("display_state").Label(t("pages.fields.status")).Computed().
				FormatUsing(func(_ any, row admin.Row) any { return t("pages.status." + rowDisplayState(row, at)) }).
				Badge(admin.Badges{
					t("pages.status.published"): {Color: admin.ColorSuccess},
					t("pages.status.draft"):     {Color: admin.ColorWarning},
					t("pages.status.scheduled"): {Color: admin.ColorGray},
					t("pages.status.expired"):   {Color: admin.ColorGray},
				}),
			admin.Col("draft_state").Label(t("pages.drafts.column")).Computed().
				FormatUsing(func(_ any, row admin.Row) any {
					if id, ok := positiveID(row["id"]); ok && data.drafts[id] {
						return edited
					}

					return nil
				}).
				Badge(admin.Badges{edited: {Color: admin.ColorWarning}}).
				Visible(func(*admin.Ctx) bool { return c.cfg.Drafts }),
			admin.Col("seo_state").Label(t("pages.columns.seo")).Computed().Toggleable(true).
				FormatUsing(func(_ any, row admin.Row) any {
					if state := c.seoState(rowPage(row)); state != "" {
						return t("pages.seo_state." + state)
					}

					return nil
				}).
				Badge(admin.Badges{
					t("pages.seo_state.fail"): {Color: admin.ColorDanger},
					t("pages.seo_state.warn"): {Color: admin.ColorWarning},
					t("pages.seo_state.pass"): {Color: admin.ColorSuccess},
				}),
			admin.Col("updated_at").Label(t("pages.columns.updated")).Date(t("pages.date_format")).Muted().Sortable(),
			// Off by default: the status bar and Revisions show authorship on the editor.
			admin.Col("updated_by_name").Label(t("pages.columns.updated_by")).Muted().Computed().Toggleable(true, true).
				FormatUsing(func(_ any, row admin.Row) any { return data.authors[fmt.Sprint(row["updated_by"])] }),
			admin.Col("deleted_at").Label(t("pages.columns.deleted_at")).Date(t("pages.date_format")).Toggleable(true, true),
			// Projected for the view-on-site link's "/{path}"; nil for a page
			// with no slug (an error page, a trashed one).
			admin.Col("path").Label(t("pages.columns.path")).Muted().Computed().Toggleable(true, true).
				FormatUsing(func(_ any, row admin.Row) any {
					id, _ := positiveID(row["id"])
					if path, ok := data.paths[id]; ok {
						return path
					}

					return nil
				}),
			// Off by default; projected for the duplicate action, which a
			// source-backed row does not offer.
			admin.Col("source_backed").Label(t("pages.columns.source_backed")).Computed().Boolean().Toggleable(true, true).
				FormatUsing(func(_ any, row admin.Row) any { return c.isSourceBacked(asString(row["type"])) }).
				Visible(func(*admin.Ctx) bool { return len(c.sourceBackedKeys()) > 0 }),
			// Off by default; projected for the duplicate action, as above.
			admin.Col("system_page").Label(t("pages.columns.system_page")).Computed().Boolean().Toggleable(true, true).
				FormatUsing(func(_ any, row admin.Row) any { return rowPage(row).isService() }),
			admin.Col(pageSortKeyColumn).Computed().Hidden().SortUsing(treeSort),
		).
		Tabs(tabs...).
		Filters(filters...).
		Searchable("name").
		DefaultSort(pageSortKeyColumn, admin.Asc).
		Paginate(25).
		EmptyState(t("pages.empty.title"), t("pages.empty.description"), "files").
		RecordURL(func(row admin.Row) string {
			if row["deleted_at"] != nil {
				return ""
			}

			return ctx.URL("cms.pages.edit", row["id"])
		}).
		RowActions(
			RowButton(s.Action("pageView"), "external-link", t("pages.actions.view_on_site")).
				URL("/{path}").OpenURLInNewTab().
				HiddenIf(admin.CondAny(admin.CondNotEmpty("deleted_at"), admin.CondEq("path", nil))),
			c.pageDuplicateAction(s, ctx.Ctx),
			c.pageRestoreAction(s, ctx.Ctx),
			c.pageForceDeleteAction(s, ctx.Ctx),
		)

	return s.Stack(table), nil
}

// typeLabel is a page type's name for people: its own label (through the
// host's dictionary), else the bundled translation, else its key.
func (c *CMS) typeLabel(ctx *admin.Ctx, key string) string {
	if key == "" {
		return ""
	}
	if e, ok := c.pageTypes[key]; ok {
		if l, ok := e.pageType.(Labeled); ok && l.Label() != "" {
			return ctx.Text(l.Label())
		}
	}
	if label := tr(ctx, "pages.types."+key); label != "pages.types."+key {
		return label
	}

	return key
}

// pageTabs: Pages, the live pages people write; a tab per type of theirs when
// there are several (registered ones in order, then the rest by key); a tab
// per source-backed type a live page has; a tab per unlisted subtype; System;
// Deleted. Pages and a base type's tab leave out the pages of types not
// ListedInAll.
func (c *CMS) pageTabs(adminCtx *admin.Ctx, t translate) ([]*admin.Tab, error) {
	present, err := withoutService(db.Table(tablePages).WhereNull("deleted_at")).Distinct().Pluck[string](adminCtx, "type")
	if err != nil {
		return nil, err
	}
	unlisted := c.unlistedInAll()
	listed := slices.DeleteFunc(slices.Clone(c.typeOrder), func(k string) bool { return slices.Contains(unlisted, k) })
	// keepListedSubtypes drops the pages whose subtype is unlisted.
	keepListedSubtypes := func(q *db.Query) *db.Query {
		if len(unlisted) == 0 {
			return q
		}

		return q.WhereGroup(func(g *db.Query) *db.Query {
			return g.WhereNull("subtype").OrWhereGroup(func(g *db.Query) *db.Query { return g.WhereNotIn("subtype", unlisted) })
		})
	}
	all := func(_ *admin.Ctx, q any) (any, error) {
		live := keepListedSubtypes(withoutService(q.(*db.Query).WhereNull("deleted_at")))
		if backed := c.sourceBackedKeys(); len(backed) > 0 {
			live = live.WhereNotIn("type", backed)
		}
		if len(unlisted) == 0 {
			return live, nil
		}

		// An unlisted base's page stays when its own subtype is listed.
		return live.WhereGroup(func(g *db.Query) *db.Query {
			return g.WhereNotIn("type", unlisted).OrWhereGroup(func(g *db.Query) *db.Query { return g.WhereIn("subtype", listed) })
		}), nil
	}
	tab := func(name, label string) *admin.Tab { return admin.NewTab(name).Label(label).Count() }
	written := func(name, label string) *admin.Tab {
		return tab(name, label).Description(t("pages.tab_description", "tab", label))
	}
	tabs := []*admin.Tab{tab("all", t("pages.tabs.pages")).Query(all)}
	var rest []string
	for _, typ := range present {
		if _, ok := c.pageTypes[typ]; !ok {
			rest = append(rest, typ)
		}
	}
	slices.Sort(rest)
	var types, backed []string
	for _, typ := range append(slices.DeleteFunc(slices.Clone(c.typeOrder), func(k string) bool { return !slices.Contains(present, k) }), rest...) {
		if c.isSourceBacked(typ) {
			backed = append(backed, typ)
		} else {
			types = append(types, typ)
		}
	}
	// With no other written type, the plain pages' tab would repeat Pages.
	if len(types) == 1 && types[0] == (BasicPage{}).Key() {
		types = nil
	}
	ofType := func(typ string) admin.TabQuery {
		return func(_ *admin.Ctx, q any) (any, error) {
			return keepListedSubtypes(withoutService(q.(*db.Query).WhereNull("deleted_at").WhereEq("type", typ))), nil
		}
	}
	for _, typ := range types {
		tabs = append(tabs, written("type_"+typ, c.typeTabLabel(adminCtx, typ)).Query(ofType(typ)))
	}
	for _, typ := range backed {
		tabs = append(tabs, tab("type_"+typ, c.typeTabLabel(adminCtx, typ)).Query(ofType(typ)))
	}
	var subtypes []string
	for _, key := range unlisted {
		if c.pageTypes[key].isSubtype() {
			subtypes = append(subtypes, key)
		}
	}
	if len(subtypes) > 0 {
		presentSubs, err := db.Table(tablePages).WhereNull("deleted_at").WhereIn("subtype", subtypes).Distinct().Pluck[string](adminCtx, "subtype")
		if err != nil {
			return nil, err
		}
		for _, sub := range subtypes {
			if !slices.Contains(presentSubs, sub) {
				continue
			}
			tabs = append(tabs, written("type_"+sub, c.typeTabLabel(adminCtx, sub)).Query(func(_ *admin.Ctx, q any) (any, error) {
				return q.(*db.Query).WhereNull("deleted_at").WhereEq("subtype", sub), nil
			}))
		}
	}
	tabs = append(tabs, tab("system", t("pages.tabs.system")).Description(t("pages.tabs_system_description")).
		Query(func(_ *admin.Ctx, q any) (any, error) {
			return q.(*db.Query).WhereNull("deleted_at").WhereEq("is_system", true).WhereNe("system_key", "home"), nil
		}))
	tabs = append(tabs, admin.NewTab("deleted").Label(t("common.deleted")).Count().
		Description(t("pages.tabs_deleted_description")).
		Query(func(_ *admin.Ctx, q any) (any, error) { return q.(*db.Query).WhereNotNull("deleted_at"), nil }))

	return tabs, nil
}

// withoutService drops the service pages (PageRow.isService).
func withoutService(q *db.Query) *db.Query {
	return q.WhereGroup(func(g *db.Query) *db.Query {
		return g.WhereEq("is_system", false).OrWhereEq("system_key", "home")
	})
}

// typeTabLabel is the type's name over a list of its pages.
func (c *CMS) typeTabLabel(ctx *admin.Ctx, key string) string {
	if e, ok := c.pageTypes[key]; ok {
		if l, ok := e.pageType.(PluralLabeled); ok && l.PluralLabel() != "" {
			return ctx.Text(l.PluralLabel())
		}
	}

	return c.typeLabel(ctx, key)
}

// pageStateFilter keeps the pages whose state (as state reads it) is the
// picked one: worked out here, not in SQL, so every driver agrees.
func (c *CMS) pageStateFilter(state func(p *PageRow) string) admin.FilterFunc {
	return func(actx *admin.Ctx, q any, v any) (any, error) {
		want := asString(v)
		rows, err := db.Table(tablePages).Select("id", "type", "subtype", "status", "published_at", "unpublish_at", "name", "title", "summary", "is_indexable", "is_system", "system_key").Get[PageRow](actx)
		if err != nil {
			return nil, err
		}
		ids := []int64{0}
		for i := range rows {
			if state(&rows[i]) == want {
				ids = append(ids, rows[i].ID)
			}
		}

		return q.(*db.Query).WhereIn("id", ids), nil
	}
}

// seoState is the list's SEO badge: fail with no name and no
// title, warn with no summary (unless its type
// writes the description) or when not indexable, else pass; "" for a
// service page, which search engines need not see.
func (c *CMS) seoState(p *PageRow) string {
	switch {
	case p.isService():
		return ""
	case !hasText(p.Translations("name")) && !hasText(p.Translations("title")):
		return "fail"
	case !hasText(p.Translations("summary")) && c.seoDescribed(p) == nil || !p.IsIndexable:
		return "warn"
	}

	return "pass"
}

func hasText(m map[string]any) bool {
	for _, v := range m {
		if s, ok := v.(string); ok && s != "" {
			return true
		}
	}

	return false
}

// rowPage is a list row as a PageRow, for the state helpers.
func rowPage(row admin.Row) *PageRow {
	p := &PageRow{Type: asString(row["type"]), Status: asString(row["status"]), PublishedAt: rowTime(row["published_at"]), UnpublishAt: rowTime(row["unpublish_at"])}
	p.IsIndexable = truthy(row["is_indexable"])
	p.IsSystem = truthy(row["is_system"])
	if key := asString(row["system_key"]); key != "" {
		p.SystemKey = &key
	}
	for column, raw := range map[string]**string{"name": &p.RawName, "title": &p.RawTitle, "summary": &p.RawSummary} {
		if s, ok := row[column].(string); ok {
			*raw = &s
		}
	}

	return p
}

func rowDisplayState(row admin.Row, at time.Time) string { return displayState(rowPage(row), at) }

// rowTime is a timestamp cell as the driver hands it, nil when empty.
func rowTime(v any) *time.Time {
	switch x := v.(type) {
	case time.Time:
		return &x
	case *time.Time:
		return x
	case string:
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04:05-07:00"} {
			if t, err := time.Parse(layout, x); err == nil {
				return &t
			}
		}
	}

	return nil
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case int64:
		return x != 0
	case int:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != "" && x != "0" && x != "false"
	}

	return false
}

// parentsWithChildren are the filter's parents: only pages with a child.
func (c *CMS) parentsWithChildren(ctx context.Context, def string) ([]admin.Choice, error) {
	ids, err := db.Table(tablePages).WhereNotNull("parent_id").WhereNull("deleted_at").Distinct().Pluck[int64](ctx, "parent_id")
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	rows, err := pagesQuery().WhereIn("id", ids).OrderBy("sort_order").OrderBy("id").Get[PageRow](ctx)
	out := make([]admin.Choice, 0, len(rows))
	for i := range rows {
		out = append(out, admin.Opt(strconv.FormatInt(rows[i].ID, 10), pageChoiceLabel(&rows[i], def)))
	}

	return out, err
}

// pageChoiceLabel is a page's name in locale, else #id.
func pageChoiceLabel(p *PageRow, locale string) string {
	if name := p.NameIn(locale); name != "" {
		return name
	}

	return "#" + strconv.FormatInt(p.ID, 10)
}

// typeChoices are the registered page types for a select, current (a page's
// own type, "" for a new page) always among them.
func (c *CMS) typeChoices(ctx *admin.Ctx, current string) []admin.Choice {
	out := make([]admin.Choice, 0, len(c.typeOrder))
	for _, typ := range c.baseTypeOrder() {
		// A source-backed page is made by host code, never picked.
		if c.isSourceBacked(typ) {
			continue
		}
		if c.systemOnly(typ) && typ != current {
			continue
		}
		out = append(out, admin.Opt(typ, c.typeLabel(ctx, typ)))
	}

	return out
}

// translatedSlugs are a translatable slug field's values by locale.
func translatedSlugs(v any) map[string]string {
	out := map[string]string{}
	for locale, s := range asMap(v) {
		if text := strings.TrimSpace(asString(s)); text != "" {
			out[locale] = text
		}
	}

	return out
}

// optionalID is a picked page id, nil for none.
func optionalID(v any) *int64 {
	if id, ok := positiveID(v); ok {
		return &id
	}

	return nil
}

func (c *CMS) pageCreateAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	create := s.Action("pageCreateSave").Label(tr(ctx, "tbtop-admin::action.create")).Color(admin.ColorPrimary).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			t := func(key string, pairs ...string) string { return tr(actx.Ctx, key, pairs...) }
			typ, parent, sub, why, err := c.createPlace(actx, t, actx.Form)
			if err != nil {
				return nil, err
			}
			if why.refused() {
				return nil, why.invalid()
			}
			id, msg, err := c.createPage(actx, t, newPage{
				Name: asMap(actx.Form["name"]), Slugs: translatedSlugs(actx.Form["slug"]), Type: typ, Subtype: sub, ParentID: parent,
			}, auth.ID(actx))
			if err != nil {
				return nil, err
			}
			if msg != "" {
				return nil, refuse("type", msg).invalid()
			}

			return admin.NewEffects().Notify(t("pages.actions.created")).CloseModal().Redirect(actx.URL("cms.pages.edit", id)), nil
		}, admin.NeedForm)
	body := s.Form("pageCreate",
		s.Section(
			s.Text("name").Label(tr(ctx, "pages.fields.name")).Required().Translatable(),
			s.Slug("slug").Label(tr(ctx, "pages.fields.slug")).Required().Translatable().FromField("name"),
		).Title(tr(ctx, "pages.sections.content")),
		s.Section(
			c.createSettings(s, ctx)...,
		).Title(tr(ctx, "pages.sections.settings")),
		ModalFooter(s, ctx, "pageCreateCancel", create),
	)

	return s.Action("pageCreate").Label(tr(ctx, "pages.actions.new")).Icon("plus").Color(admin.ColorPrimary).
		Modal(tr(ctx, "pages.actions.create_title"), body)
}

func (c *CMS) pageDuplicateAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	return RowButton(s.Action("pageDuplicate"), "copy", tr(ctx, "pages.actions.duplicate")).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			id, ok := clickedID(actx)
			if !ok {
				return nil, notFoundError(tr(actx.Ctx, "pages.port.no_page"))
			}
			copyID, msg, err := c.duplicatePage(actx, func(key string, pairs ...string) string { return tr(actx.Ctx, key, pairs...) }, id, auth.ID(actx))
			if err != nil {
				return nil, err
			}
			if msg != "" {
				return admin.NewEffects().Notify(msg, "error"), nil
			}
			if copyID == 0 {
				return nil, notFoundError(tr(actx.Ctx, "pages.port.no_page"))
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "pages.duplicate.notify")).RefreshTable(pagesTable), nil
		}, admin.NeedRow).
		HiddenIf(admin.CondAny(admin.CondNotEmpty("deleted_at"), admin.CondEq("source_backed", true), admin.CondEq("system_page", true)))
}

func (c *CMS) pageRestoreAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	return RowButton(s.Action("pageRestore"), "rotate-ccw", tr(ctx, "tbtop-admin::action.restore")).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			page, err := c.clickedTrashedPage(actx)
			if err != nil || page == nil {
				return nil, err
			}
			msg, err := c.restorePage(actx, func(key string, pairs ...string) string { return tr(actx.Ctx, key, pairs...) }, page)
			if err != nil {
				return nil, err
			}
			if msg != "" {
				return admin.NewEffects().Notify(msg, "error"), nil
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "pages.actions.restored")).RefreshTable(pagesTable), nil
		}, admin.NeedRow).
		HiddenIf(admin.CondEmpty("deleted_at"))
}

func (c *CMS) pageForceDeleteAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	return RowDelete(s, ctx, "pageForceDelete", tr(ctx, "tbtop-admin::action.force_delete"), tr(ctx, "tbtop-admin::force_delete.confirm.title"), tr(ctx, "tbtop-admin::force_delete.confirm.body"),
		func(actx *admin.ActionCtx) (admin.Outcome, error) {
			page, err := c.clickedTrashedPage(actx)
			if err != nil || page == nil {
				return nil, err
			}
			msg, err := c.forceDeletePage(actx, func(key string, pairs ...string) string { return tr(actx.Ctx, key, pairs...) }, page)
			if err != nil {
				return nil, err
			}
			if msg != "" {
				return admin.NewEffects().Notify(msg, "error"), nil
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "pages.actions.force_deleted")).RefreshTable(pagesTable), nil
		}).
		HiddenIf(admin.CondEmpty("deleted_at"))
}

// clickedTrashedPage is the clicked row's page, which must be in the trash.
func (c *CMS) clickedTrashedPage(actx *admin.ActionCtx) (*PageRow, error) {
	id, ok := clickedID(actx)
	if !ok {
		return nil, notFoundError(tr(actx.Ctx, "pages.port.no_page"))
	}
	page, err := c.store.trashedPage(actx, id)
	if err == nil && page == nil {
		err = notFoundError(tr(actx.Ctx, "pages.port.no_page"))
	}

	return page, err
}
