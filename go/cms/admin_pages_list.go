package cms

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/db"
)

/* The pages list: a tab per type a page has and one for the trash, filters
by parent, status and SEO state, a New modal and the row actions (view on
site, duplicate, restore, delete for good). A port of PHP PagesPage and
PagesRowActions; rows are in id order, not PHP's tree order. */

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
			parents, err := c.parentChoices(ctx, 0)
			if err != nil {
				parents = nil
			}

			return []admin.Node{c.pageCreateAction(s, ctx.Ctx, parents)}
		},
		View: c.pagesList,
	}
}

// pageListData is what the list's cells look up: every page's name in the
// default locale (trashed ones too) and the live pages' default-locale paths.
type pageListData struct {
	names map[int64]string
	paths map[int64]string
}

func (c *CMS) loadPageListData(ctx context.Context, def string) (pageListData, error) {
	d := pageListData{names: map[int64]string{}, paths: map[int64]string{}}
	rows, err := db.Table(tablePages).Select("id", "name").Get[PageRow](ctx)
	if err != nil {
		return d, err
	}
	for i := range rows {
		d.names[rows[i].ID] = rows[i].NameIn(def)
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
	tabs, err := c.pageTabs(ctx, t)
	if err != nil {
		return nil, err
	}
	at := now(ctx)
	table := s.Table(pagesTable).
		Source(admin.TableSource{Table: tablePages}).
		Query(func(*admin.Ctx) (any, error) { return db.Table(tablePages), nil }).
		Selects("id", "parent_id", "status", "published_at", "unpublish_at", "title", "summary", "is_indexable").
		Columns(
			admin.Col("name").Label(t("pages.columns.title")).Translatable().Emphasized().Sortable(),
			admin.Col("type").Label(t("pages.columns.type")).Muted().Uppercase().
				FormatUsing(func(v any, _ admin.Row) any { return c.typeLabel(ctx.Ctx, asString(v)) }),
			admin.Col("parent_name").Label(t("pages.columns.parent")).Muted().Computed().
				FormatUsing(func(_ any, row admin.Row) any {
					if id, ok := positiveID(row["parent_id"]); ok {
						return data.names[id]
					}

					return ""
				}),
			admin.Col("display_state").Label(t("pages.columns.status")).Computed().
				FormatUsing(func(_ any, row admin.Row) any { return t("pages.status." + rowDisplayState(row, at)) }).
				Badge(admin.Badges{
					t("pages.status.published"): {Color: admin.ColorSuccess},
					t("pages.status.draft"):     {Color: admin.ColorWarning},
					t("pages.status.scheduled"): {Color: admin.ColorGray},
					t("pages.status.expired"):   {Color: admin.ColorGray},
				}),
			admin.Col("seo_state").Label(t("pages.columns.seo")).Computed().Toggleable(true).
				FormatUsing(func(_ any, row admin.Row) any { return t("pages.seo_state." + rowSeoState(row)) }).
				Badge(admin.Badges{
					t("pages.seo_state.fail"): {Color: admin.ColorDanger},
					t("pages.seo_state.warn"): {Color: admin.ColorWarning},
					t("pages.seo_state.pass"): {Color: admin.ColorSuccess},
				}),
			admin.Col("updated_at").Label(t("pages.columns.updated")).Date(t("pages.date_format")).Muted().Sortable(),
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
		).
		Tabs(tabs...).
		Filters(
			s.Select("parent_id").Label(t("pages.columns.parent")).Options(filterParents...).
				FilterUsing(func(_ *admin.Ctx, q any, v any) (any, error) {
					return q.(*db.Query).WhereEq("parent_id", asString(v)), nil
				}),
			s.Select("display_state").Label(t("pages.columns.status")).Options(
				admin.Opt("draft", t("pages.status.draft")), admin.Opt("scheduled", t("pages.status.scheduled")),
				admin.Opt("published", t("pages.status.published")), admin.Opt("expired", t("pages.status.expired")),
			).FilterUsing(c.pageStateFilter(func(p *PageRow) string { return displayState(p, now(ctx)) })),
			s.Select("seo_state").Label(t("pages.columns.seo")).Options(
				admin.Opt("fail", t("pages.seo_state.fail")), admin.Opt("warn", t("pages.seo_state.warn")),
				admin.Opt("pass", t("pages.seo_state.pass")),
			).FilterUsing(c.pageStateFilter(func(p *PageRow) string { return seoState(p) })),
		).
		Searchable("name").
		DefaultSort("id", admin.Asc).
		Paginate(25).
		EmptyState(t("pages.empty.title"), t("pages.empty.description"), "files").
		RecordURL(func(row admin.Row) string {
			if row["deleted_at"] != nil {
				return ""
			}

			return ctx.URL("cms.pages.edit", row["id"])
		}).
		RowActions(
			s.Action("pageView").Label("").Link().Icon("external-link").Tooltip(t("pages.actions.view_on_site")).
				URL("/{path}").OpenURLInNewTab().
				HiddenIf(admin.CondAny(admin.CondNotEmpty("deleted_at"), admin.CondEq("path", nil))),
			c.pageDuplicateAction(s, ctx.Ctx),
			c.pageRestoreAction(s, ctx.Ctx),
			c.pageForceDeleteAction(s, ctx.Ctx),
		)

	return s.Stack(table), nil
}

// typeLabel is a page type's name for people: the bundled translation, else
// the type's own label, else its key.
func (c *CMS) typeLabel(ctx *admin.Ctx, key string) string {
	if key == "" {
		return ""
	}
	if label := tr(ctx, "pages.types."+key); label != "pages.types."+key {
		return label
	}
	if e, ok := c.pageTypes[key]; ok {
		return e.label()
	}

	return key
}

// pageTabs: All and a tab per type a live page has (registered ones in
// order, then the rest by key), then Deleted.
func (c *CMS) pageTabs(ctx context.Context, t translate) ([]*admin.Tab, error) {
	present, err := db.Table(tablePages).WhereNull("deleted_at").Distinct().Pluck[string](ctx, "type")
	if err != nil {
		return nil, err
	}
	live := func(_ *admin.Ctx, q any) (any, error) { return q.(*db.Query).WhereNull("deleted_at"), nil }
	tab := func(name, label string) *admin.Tab {
		return admin.NewTab(name).Label(label).Count().Description(t("pages.tab_description", "tab", label))
	}
	tabs := []*admin.Tab{tab("all", t("pages.tabs.all")).Query(live)}
	var rest []string
	for _, typ := range present {
		if _, ok := c.pageTypes[typ]; !ok {
			rest = append(rest, typ)
		}
	}
	slices.Sort(rest)
	adminCtx := admin.NewCtx(ctx)
	for _, typ := range append(slices.DeleteFunc(slices.Clone(c.typeOrder), func(k string) bool { return !slices.Contains(present, k) }), rest...) {
		tabs = append(tabs, tab("type_"+typ, c.typeLabel(adminCtx, typ)).Query(func(_ *admin.Ctx, q any) (any, error) {
			return q.(*db.Query).WhereNull("deleted_at").WhereEq("type", typ), nil
		}))
	}
	tabs = append(tabs, admin.NewTab("deleted").Label(t("pages.tabs.deleted")).Count().
		Description(t("pages.tabs_deleted_description")).
		Query(func(_ *admin.Ctx, q any) (any, error) { return q.(*db.Query).WhereNotNull("deleted_at"), nil }))

	return tabs, nil
}

// pageStateFilter keeps the pages whose state (as state reads it) is the
// picked one: worked out here, not in SQL, so every driver agrees.
func (c *CMS) pageStateFilter(state func(p *PageRow) string) admin.FilterFunc {
	return func(actx *admin.Ctx, q any, v any) (any, error) {
		want := asString(v)
		rows, err := db.Table(tablePages).Select("id", "status", "published_at", "unpublish_at", "name", "title", "summary", "is_indexable").Get[PageRow](actx)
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

// seoState is PHP PageListState's SEO badge: fail with no name and no
// title, warn with no summary or when not indexable, else pass.
func seoState(p *PageRow) string {
	switch {
	case !hasText(p.Translations("name")) && !hasText(p.Translations("title")):
		return "fail"
	case !hasText(p.Translations("summary")) || !p.IsIndexable:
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
	p := &PageRow{Status: asString(row["status"]), PublishedAt: rowTime(row["published_at"]), UnpublishAt: rowTime(row["unpublish_at"])}
	p.IsIndexable = truthy(row["is_indexable"])
	for column, raw := range map[string]**string{"name": &p.RawName, "title": &p.RawTitle, "summary": &p.RawSummary} {
		if s, ok := row[column].(string); ok {
			*raw = &s
		}
	}

	return p
}

func rowDisplayState(row admin.Row, at time.Time) string { return displayState(rowPage(row), at) }

func rowSeoState(row admin.Row) string { return seoState(rowPage(row)) }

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

// parentChoices are the pages a page may sit under: live pages of a type
// that takes children, without excluding and its subtree (0: none).
func (c *CMS) parentChoices(ctx *admin.PageCtx, excluding int64) ([]admin.Choice, error) {
	var containers []string
	for _, typ := range c.typeOrder {
		if allowed, _, _ := c.nesting(typ); len(allowed) > 0 {
			containers = append(containers, typ)
		}
	}
	if len(containers) == 0 {
		return nil, nil
	}
	rows, err := pagesQuery().WhereIn("type", containers).OrderBy("sort_order").OrderBy("id").Get[PageRow](ctx)
	if err != nil {
		return nil, err
	}
	skip := map[int64]bool{}
	if excluding != 0 {
		skip[excluding] = true
		under, err := c.store.descendantIDs(ctx, excluding)
		if err != nil {
			return nil, err
		}
		for _, id := range under {
			skip[id] = true
		}
	}
	def := ctx.DefaultLocale()
	var out []admin.Choice
	for i := range rows {
		if !skip[rows[i].ID] {
			out = append(out, admin.Opt(strconv.FormatInt(rows[i].ID, 10), pageChoiceLabel(&rows[i], def)))
		}
	}

	return out, nil
}

// childTypes are the types some registered type takes as a child: the ones
// the create form offers a parent for.
func (c *CMS) childTypes() []any {
	var out []any
	for _, typ := range c.typeOrder {
		allowed, _, _ := c.nesting(typ)
		for _, child := range allowed {
			if !slices.Contains(out, any(child)) {
				out = append(out, child)
			}
		}
	}

	return out
}

// typeChoices are the registered page types for a select.
func (c *CMS) typeChoices(ctx *admin.Ctx) []admin.Choice {
	out := make([]admin.Choice, 0, len(c.typeOrder))
	for _, typ := range c.typeOrder {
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

func (c *CMS) pageCreateAction(s *admin.S, ctx *admin.Ctx, parents []admin.Choice) *admin.ActionBuilder {
	create := s.Action("pageCreateSave").Label(tr(ctx, "pages.actions.create")).Color(admin.ColorPrimary).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			t := func(key string, pairs ...string) string { return tr(actx.Ctx, key, pairs...) }
			typ := asString(actx.Form["type"])
			var parent *int64
			if slices.Contains(c.childTypes(), any(typ)) {
				parent = optionalID(actx.Form["parent_id"])
			}
			id, msg, err := c.createPage(actx, t, newPage{
				Name: asMap(actx.Form["name"]), Slugs: translatedSlugs(actx.Form["slug"]), Type: typ, ParentID: parent,
			}, auth.ID(actx))
			if err != nil {
				return nil, err
			}
			if msg != "" {
				return admin.NewEffects().HaltModal(msg), nil
			}

			return admin.NewEffects().Notify(t("pages.actions.created")).CloseModal().Redirect(actx.URL("cms.pages.edit", id)), nil
		}, admin.NeedForm)
	body := s.Form("pageCreate",
		s.Section(
			s.Text("name").Label(tr(ctx, "pages.fields.name")).Required().Translatable(),
			s.Slug("slug").Label(tr(ctx, "pages.fields.slug")).Required().Translatable().FromField("name"),
		).Title(tr(ctx, "pages.sections.content")),
		s.Section(
			s.Select("type").Label(tr(ctx, "pages.fields.type")).Required().Options(c.typeChoices(ctx)...).Default(BasicPage{}.Key()),
			s.Select("parent_id").Label(tr(ctx, "pages.fields.category")).Options(parents...).
				HiddenIf(admin.CondNotIn("type", c.childTypes()...)),
		).Title(tr(ctx, "pages.sections.settings")),
		modalFooter(s, ctx, "pageCreateCancel", create),
	)

	return s.Action("pageCreate").Label(tr(ctx, "pages.actions.new")).Icon("plus").Color(admin.ColorPrimary).
		Modal(tr(ctx, "pages.actions.create_title"), body)
}

func (c *CMS) pageDuplicateAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	return s.Action("pageDuplicate").Label(tr(ctx, "pages.actions.duplicate")).Icon("copy").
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
		HiddenIf(admin.CondNotEmpty("deleted_at"))
}

func (c *CMS) pageRestoreAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	return s.Action("pageRestore").Label(tr(ctx, "pages.actions.restore")).Color(admin.ColorGray).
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
	return s.Action("pageForceDelete").Label(tr(ctx, "pages.actions.force_delete")).Color(admin.ColorDanger).
		Confirm(tr(ctx, "pages.actions.force_delete_title"), tr(ctx, "pages.actions.force_delete_confirm")).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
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
		}, admin.NeedRow).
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
