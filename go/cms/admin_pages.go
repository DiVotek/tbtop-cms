package cms

import (
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* The pages index and the page editor: General and SEO tabs, one tab per
block, an "Add block" tab; save, add and remove write the page and reload
the editor. A port of the part of PHP PageEditPage the Rust port has (no
revisions, locking, subtypes or slugs). */

// typeFieldPrefix renames a page type's own fields on the editor form.
const typeFieldPrefix = "field_"

func (c *CMS) pagesIndexPage() *admin.Page {
	return &admin.Page{
		Path: "cms/pages", Name: "cms.pages", Title: "Pages", TitleFn: trFn("nav.items.pages"),
		Nav: &admin.NavEntry{Label: "Pages", LabelFn: navFn("nav.items.pages"), Group: "Content", Icon: "file-text", Order: 10},
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			status := func(q any, value string) (any, error) { return q.(*db.Query).WhereEq("status", value), nil }
			table := s.Table("cms_pages").
				Source(admin.TableSource{Table: tablePages}).
				Query(func(*admin.Ctx) (any, error) { return db.Table(tablePages).WhereNull("deleted_at"), nil }).
				Columns(
					admin.Col("id").Label("ID"),
					admin.Col("name").Label(tr(ctx.Ctx, "pages.fields.name")).Translatable().Sortable(),
					admin.Col("type").Label(tr(ctx.Ctx, "pages.columns.type")),
					admin.Col("status").Label(tr(ctx.Ctx, "pages.columns.status")).Badge(admin.Badges{
						"published": {Label: tr(ctx.Ctx, "pages.status.published"), Color: admin.ColorSuccess},
						"draft":     {Label: tr(ctx.Ctx, "pages.status.draft"), Color: admin.ColorWarning},
					}),
					admin.Col("updated_at").Label(tr(ctx.Ctx, "pages.columns.updated")).Datetime("Y-m-d H:i"),
				).
				Searchable("name", "title").
				DefaultSort("id", admin.Desc).
				RecordURL(func(row admin.Row) string { return ctx.URL("cms.pages.edit", row["id"]) }).
				Tabs(
					admin.NewTab("all").Label(tr(ctx.Ctx, "pages.tabs.all")).Count(),
					admin.NewTab("published").Label(tr(ctx.Ctx, "pages.status.published")).Count().
						Query(func(_ *admin.Ctx, q any) (any, error) { return status(q, "published") }),
					admin.NewTab("draft").Label(tr(ctx.Ctx, "pages.port.drafts")).Count().
						Query(func(_ *admin.Ctx, q any) (any, error) { return status(q, "draft") }),
				)

			return s.Stack(table), nil
		},
	}
}

func (c *CMS) pageEditPage() *admin.Page {
	return &admin.Page{
		Path: "cms/pages/{page}/edit", Name: "cms.pages.edit", Title: "Edit page",
		Breadcrumbs: func(ctx *admin.PageCtx) []admin.Crumb {
			return []admin.Crumb{{Label: tr(ctx.Ctx, "nav.items.pages"), URL: ctx.URL("cms.pages")}, {Label: "#" + ctx.Params["page"]}}
		},
		View: c.pageEditor,
	}
}

func (c *CMS) pageEditor(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	id, ok := idParam(ctx, "page")
	if !ok {
		return nil, notFoundError(tr(ctx.Ctx, "pages.port.no_page"))
	}
	page, err := c.store.page(ctx, id)
	if err != nil {
		return nil, err
	}
	if page == nil {
		return nil, notFoundError(tr(ctx.Ctx, "pages.port.no_page"))
	}
	ec, err := c.editorContext(ctx.Ctx)
	if err != nil {
		return nil, err
	}
	editor := &blockEditor{c: c, target: blockTarget{page: page, content: page.Content()}, reload: ctx.URL("cms.pages.edit", id)}
	blockTabs, err := editor.tabs(s, ctx, ec)
	if err != nil {
		return nil, err
	}
	tabs := append([]*admin.TabSpec{c.generalTab(s, ctx.Ctx, page, ec), seoTab(s, ctx.Ctx)}, blockTabs...)
	save := s.Action("save").Label(tr(ctx.Ctx, "pages.actions.save")).Color(admin.ColorPrimary).Keybinding("mod+s").Submit()
	form := s.Form("pageEditor", s.Tabs(tabs...), s.ActionsRow(save)).
		Record(c.pageRecord(page)).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			return editor.save(actx, in, nil)
		})
	name := page.NameIn(ctx.Locale)
	if name == "" {
		name = tr(ctx.Ctx, "pages.types.page")
	}

	return s.Stack(heading(s, name), form), nil
}

// pageTypeFields are the page type's own fields, nil for an unregistered type.
func (c *CMS) pageTypeFields(s *admin.S, page *PageRow) []admin.Node {
	if t, ok := c.pageTypes[page.Type]; ok {
		return t.pageType.Fields(s)
	}

	return nil
}

func (c *CMS) generalTab(s *admin.S, ctx *admin.Ctx, page *PageRow, ec *EditorContext) *admin.TabSpec {
	typeFields := c.renamedForm(c.pageTypeFields(s, page), func(name string) string { return typeFieldPrefix + name }, ec)

	return s.Tab(tr(ctx, "pages.tabs_edit.general")).Name("general").Children(
		s.Text("name").Label(tr(ctx, "pages.fields.name")).Translatable().Required(),
		s.Text("heading").Label(tr(ctx, "pages.fields.heading")).Translatable(),
		s.Textarea("summary").Label(tr(ctx, "pages.fields.summary")).Translatable(),
		// A system page (home, the error pages) keeps its status, as PHP's
		// PageObserver guards it; the save ignores a submitted one.
		s.Select("status").Label(tr(ctx, "pages.columns.status")).Required().Disabled(page.IsSystem).Options(
			admin.Opt("draft", tr(ctx, "pages.status.draft")),
			admin.Opt("published", tr(ctx, "pages.status.published")),
		),
		s.Media("image").Label(tr(ctx, "pages.sections.image")).Accept("image/*"),
		s.Stack(typeFields...),
	)
}

func seoTab(s *admin.S, ctx *admin.Ctx) *admin.TabSpec {
	return s.Tab(tr(ctx, "pages.columns.seo")).Name("seo").Children(
		// seo.title, as PHP: the title column has no field and is left alone.
		s.Text("seo_title").Label(tr(ctx, "pages.port.seo_title")).Translatable(),
		s.Textarea("seo_description").Label(tr(ctx, "pages.fields.seo_description")).Translatable(),
		s.Media("og_image").Label(tr(ctx, "pages.port.social_image")).Accept("image/*"),
	)
}

// pageRecord is the editor form's starting values.
func (c *CMS) pageRecord(page *PageRow) map[string]any {
	record := map[string]any{}
	for _, column := range []string{"name", "heading", "summary"} {
		record[column] = page.Translations(column)
	}
	record["status"] = page.Status
	seo := page.Seo()
	for field, key := range map[string]string{"seo_title": "title", "seo_description": "description"} {
		if m := asMap(seo[key]); m != nil {
			record[field] = m
		} else {
			record[field] = map[string]any{}
		}
	}
	record["image"] = nil
	if page.Image != nil {
		if id, ok := positiveID(*page.Image); ok {
			record["image"] = id
		}
	}
	record["og_image"] = nil
	if id, ok := positiveID(seo["og_image"]); ok {
		record["og_image"] = id
	}
	stored := page.Fields()
	for _, f := range formFields(c.pageTypeFields(admin.NewS(nil), page)) {
		record[typeFieldPrefix+f.FieldName()] = stored[f.FieldName()]
	}
	for k, v := range c.blocksRecord(blockRows(page.Content())) {
		record[k] = v
	}

	return record
}

// mediaIDText is a picked media id as the page row stores it, "" for none.
func mediaIDText(v any) string {
	if id, ok := positiveID(v); ok {
		return strconv.FormatInt(id, 10)
	}

	return ""
}

// pageFormChanges are the submitted form as the row's new values; content
// is the edited block list.
func pageFormChanges(form map[string]any, page *PageRow, content []any) pageChanges {
	take := func(key string) map[string]any {
		if m := asMap(form[key]); m != nil {
			return m
		}

		return map[string]any{}
	}
	seo := cloneMap(page.Seo())
	seo["title"] = take("seo_title")
	seo["description"] = take("seo_description")
	seo["og_image"] = mediaIDText(form["og_image"])
	fields := cloneMap(page.Fields())
	for key, value := range form {
		if name, ok := strings.CutPrefix(key, typeFieldPrefix); ok {
			fields[name] = value
		}
	}
	status := asString(form["status"])
	if status == "" || page.IsSystem {
		status = page.Status
	}

	return pageChanges{
		Name: take("name"), Heading: take("heading"), Summary: take("summary"),
		Status: status, Fields: fields, Seo: seo, Content: content, Image: mediaIDText(form["image"]),
		FirstPublish: status == "published" && page.Status != "published" && page.PublishedAt == nil,
	}
}
