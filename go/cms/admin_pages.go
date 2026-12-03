package cms

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
)

/* The page editor: a status bar, General and SEO tabs, one tab per block and
an "Add block" tab, a sidebar (publication, structure, ordering, image) and
a footer with Delete. Save, add and remove write the page and reload the
editor. A port of PHP PageEditPage (no revisions, subtypes, preview link,
SERP/OG previews or SEO checklist). */

// typeFieldPrefix renames a page type's own fields on the editor form.
const typeFieldPrefix = "field_"

// editorTime is how the editor's datetime fields read and write a time.
const editorTime = "2006-01-02 15:04:05"

func (c *CMS) pageEditPage() *admin.Page {
	title := func(ctx *admin.PageCtx) string {
		id, _ := idParam(ctx, "page")
		page, err := c.store.page(ctx, id)
		if err != nil || page == nil {
			return tr(ctx.Ctx, "nav.items.pages")
		}

		return pageChoiceLabel(page, ctx.DefaultLocale())
	}

	return &admin.Page{
		Path: "cms/pages/{page}/edit", Name: "cms.pages.edit", Title: "Edit page", TitleFn: title,
		SubtitleFn: func(ctx *admin.PageCtx) string {
			id, _ := idParam(ctx, "page")
			paths, err := c.store.paths(ctx, ctx.DefaultLocale(), []int64{id})
			if err != nil {
				return ""
			}

			return paths[id]
		},
		Breadcrumbs: func(ctx *admin.PageCtx) []admin.Crumb {
			return []admin.Crumb{
				{Label: tr(ctx.Ctx, "nav.groups.content")},
				{Label: tr(ctx.Ctx, "nav.items.pages"), URL: ctx.URL("cms.pages")},
				{Label: title(ctx)},
			}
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
	slugs, err := c.store.slugs(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	confirms, err := c.saveConfirms(ctx.Ctx, page)
	if err != nil {
		return nil, err
	}
	hasChildren, err := c.store.hasLiveChildren(ctx, id)
	if err != nil {
		return nil, err
	}
	editor := &blockEditor{c: c, target: blockTarget{page: page, content: page.Content()}, reload: ctx.URL("cms.pages.edit", id)}
	blockTabs, err := editor.tabs(s, ctx, ec)
	if err != nil {
		return nil, err
	}
	tabs := append([]*admin.TabSpec{c.generalTab(s, ctx.Ctx, page, ec), c.seoTab(s, ctx.Ctx, page)}, blockTabs...)
	save := func(name string) []admin.Node { return c.saveActions(s, ctx.Ctx, name, confirms) }
	var path *string
	if row := findSlug(slugs, ctx.DefaultLocale()); row != nil {
		path = &row.Path
	}
	footer := append([]admin.Node{s.Spacer(), s.Action("cancel").Label(tr(ctx.Ctx, "common.actions.cancel")).URL(ctx.URL("cms.pages"))}, save("save")...)
	if !page.IsSystem && !hasChildren {
		footer = append([]admin.Node{c.pageDeleteAction(s, ctx.Ctx, page)}, footer...)
	}
	form := s.Form("pageEditor",
		s.Number("lock_version").SetMeta("hidden", true),
		c.pageStatusBar(s, ctx, page, path, save("saveTop")),
		s.Grid(admin.Breakpoints{SM: 1, LG: 3},
			s.Stack(s.Tabs(tabs...)).ColSpan(admin.Breakpoints{SM: 1, LG: 2}),
			c.pageSidebar(s, ctx.Ctx, page),
		).Gap(6),
		s.Flex(footer...).Justify("end").Gap(2),
	).
		Record(c.pageRecord(page, slugs, ctx.Ctx.Timezone)).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			return editor.save(actx, in, nil)
		})

	return s.Stack(form), nil
}

// pageStatusBar is the editor's top bar: state badge, schedule note, the
// unsaved marker, the last update, View on site and Save.
func (c *CMS) pageStatusBar(s *admin.S, ctx *admin.PageCtx, page *PageRow, path *string, save []admin.Node) admin.Node {
	state := displayState(page, now(ctx))
	label := tr(ctx.Ctx, "pages.status."+state)
	colors := map[string]admin.Color{"draft": admin.ColorWarning, "scheduled": admin.ColorGray, "published": admin.ColorSuccess, "expired": admin.ColorGray}
	nodes := []admin.Node{s.DisplayValue(label).Badge(admin.Badges{label: {Color: colors[state]}})}
	when := func(at *time.Time) string {
		if at == nil {
			return ""
		}

		return at.In(zone(ctx.Ctx.Timezone)).Format("02.01.2006 15:04")
	}
	switch state {
	case "scheduled":
		nodes = append(nodes, muted(s, tr(ctx.Ctx, "pages.status_bar.scheduled_for", "datetime", when(page.PublishedAt))))
	case "expired":
		nodes = append(nodes, muted(s, tr(ctx.Ctx, "pages.status_bar.expired_at", "datetime", when(page.UnpublishAt))))
	}
	nodes = append(nodes, s.UnsavedIndicator(), s.Spacer())
	if page.UpdatedAt != nil {
		nodes = append(nodes, muted(s, tr(ctx.Ctx, "pages.status_bar.updated")+" "+when(page.UpdatedAt)))
	}
	if path != nil {
		nodes = append(nodes, s.Action("pageEditView").Label(tr(ctx.Ctx, "pages.actions.view_on_site")).Icon("external-link").
			URL("/"+strings.TrimLeft(*path, "/")).OpenURLInNewTab())
	}
	nodes = append(nodes, save...)

	return s.Flex(nodes...).Align("center").Gap(3).Wrap().Card().Class("text-xs")
}

// pageSidebar: publication, structure, ordering and image cards.
func (c *CMS) pageSidebar(s *admin.S, ctx *admin.Ctx, page *PageRow) admin.Node {
	unpublished := admin.CondNeq("status", "published")
	card := func(title string, children ...admin.Node) admin.Node {
		return s.Section(children...).Title(title).Variant("card")
	}
	structure := []admin.Node{
		s.Select("type").Label(tr(ctx, "pages.fields.type")).Required().Options(c.typeChoices(ctx)...).Disabled(page.IsSystem),
	}
	if sub := c.subtypeSelect(s, ctx, page.Type, "subtype", true); sub != nil && !page.IsSystem {
		structure = append(structure, sub)
	}
	structure = append(structure, c.parentPicker(s, ctx, page).Disabled(page.IsSystem))

	return s.Stack(
		card(tr(ctx, "pages.sections.publication"),
			// A system page (home, the error pages) keeps its status, as PHP's
			// PageObserver guards it; the save ignores a submitted one.
			s.Select("status").Label(tr(ctx, "pages.fields.status")).Required().Disabled(page.IsSystem).Options(
				admin.Opt("draft", tr(ctx, "pages.status.draft")),
				admin.Opt("published", tr(ctx, "pages.status.published")),
			),
			s.Boolean("is_indexable").Label(tr(ctx, "pages.fields.is_indexable")),
			s.Datetime("published_at").Label(tr(ctx, "pages.fields.published_at")).
				HelperText(tr(ctx, "pages.fields.published_at_hint")).HiddenIf(unpublished),
			s.Datetime("unpublish_at").Label(tr(ctx, "pages.fields.unpublish_at")).
				HelperText(tr(ctx, "pages.fields.unpublish_at_hint")).HiddenIf(unpublished),
		),
		card(tr(ctx, "pages.sections.structure"), structure...),
		card(tr(ctx, "pages.sections.ordering"), s.Number("sort_order").Label(tr(ctx, "pages.fields.sort_order"))),
		card(tr(ctx, "pages.sections.image"), s.Media("image").Label(tr(ctx, "pages.fields.image")).Accept("image/*")),
	).Gap(4)
}

func (c *CMS) pageDeleteAction(s *admin.S, ctx *admin.Ctx, page *PageRow) *admin.ActionBuilder {
	return s.Action("pageEditDelete").Label(tr(ctx, "pages.actions.delete")).Color(admin.ColorDanger).
		Confirm(tr(ctx, "pages.actions.delete_title"), tr(ctx, "pages.actions.delete_confirm")).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			msg, err := c.trashPageChecked(actx, func(key string, pairs ...string) string { return tr(actx.Ctx, key, pairs...) }, page, auth.ID(actx))
			if err != nil {
				return nil, err
			}
			if msg != "" {
				return admin.NewEffects().Notify(msg, "error"), nil
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "pages.actions.deleted")).Redirect(actx.URL("cms.pages")), nil
		})
}

func (c *CMS) generalTab(s *admin.S, ctx *admin.Ctx, page *PageRow, ec *EditorContext) *admin.TabSpec {
	fields := []admin.Node{
		s.Text("name").Label(tr(ctx, "pages.fields.name")).Translatable().Required().HelperText(tr(ctx, "pages.fields.name_hint")),
	}
	// Home's path stays "" and an error page has none: no slug to edit.
	if !page.IsHome() && !page.isErrorPage() {
		fields = append(fields, s.Slug("slug").Label(tr(ctx, "pages.fields.slug")).Required().Translatable().FromField("name").
			HelperText(tr(ctx, "pages.fields.slug_edit_hint")))
	}
	fields = append(fields,
		s.Text("heading").Label(tr(ctx, "pages.fields.heading")).Translatable().HelperText(tr(ctx, "pages.fields.heading_hint")),
		s.Textarea("summary").Label(tr(ctx, "pages.fields.summary")).Translatable(),
		s.Richtext("body").Label(tr(ctx, "pages.fields.body")).Translatable(),
	)
	fields = append(fields, c.typeFieldNodes(s, ctx, page, ec)...)

	return s.Tab(tr(ctx, "pages.tabs_edit.general")).Name("general").Children(fields...)
}

func (c *CMS) seoTab(s *admin.S, ctx *admin.Ctx, page *PageRow) *admin.TabSpec {
	fields := []admin.Node{
		// seo.title, as PHP: the title column has no field and is left alone.
		s.Text("seo_title").Label(tr(ctx, "pages.fields.seo_title")).Translatable().HelperText(tr(ctx, "pages.fields.seo_title_hint")),
		s.Textarea("seo_description").Label(tr(ctx, "pages.fields.seo_description")).Translatable().
			HelperText(tr(ctx, "pages.fields.seo_description_hint")),
		s.Text("seo_focus_keyword").Label(tr(ctx, "pages.fields.seo_focus_keyword")).Translatable().
			HelperText(tr(ctx, "pages.fields.seo_focus_keyword_hint")),
		s.Section(
			s.Text("og_title").Label(tr(ctx, "pages.fields.og_title")).Translatable(),
			s.Textarea("og_description").Label(tr(ctx, "pages.fields.og_description")).Translatable(),
			s.Media("og_image").Label(tr(ctx, "pages.fields.og_image")).Accept("image/*"),
		).Title(tr(ctx, "pages.sections.social")),
		s.Text("seo_canonical").Label(tr(ctx, "pages.fields.seo_canonical")).Translatable().
			Rules("nullable", "url:http,https").HelperText(tr(ctx, "pages.fields.seo_canonical_hint")),
	}
	if e, ok := c.mostSpecific(page); ok {
		if keys := e.schemaTypes(); len(keys) >= 2 {
			options := make([]admin.Choice, 0, len(keys))
			for _, key := range keys {
				options = append(options, admin.Opt(key, schemaTypeLabel(ctx, key)))
			}
			fields = append(fields, s.Section(
				s.Select("schema_type").Label(tr(ctx, "pages.fields.schema_type")).Options(options...),
			).Title(tr(ctx, "pages.sections.schema")))
		}
	}

	return s.Tab(tr(ctx, "pages.tabs_edit.seo")).Name("seo").Children(fields...)
}

func schemaTypeLabel(ctx *admin.Ctx, key string) string {
	if label := tr(ctx, "pages.schema_type."+key); label != "pages.schema_type."+key {
		return label
	}

	return key
}

func zone(tz *time.Location) *time.Location {
	if tz == nil {
		return time.UTC
	}

	return tz
}

// pageSeoMaps are the editor's SEO fields that hold a value per locale, by
// the seo key they write.
var pageSeoMaps = map[string]string{
	"seo_title": "title", "seo_description": "description", "seo_focus_keyword": "focus_keyword",
	"og_title": "og_title", "og_description": "og_description", "seo_canonical": "canonical",
}

// pageRecord is the editor form's starting values.
func (c *CMS) pageRecord(page *PageRow, slugs []SlugRow, tz *time.Location) map[string]any {
	record := map[string]any{}
	for _, column := range []string{"name", "heading", "summary", "body"} {
		record[column] = page.Translations(column)
	}
	slugMap := map[string]any{}
	for _, row := range slugs {
		slugMap[row.Locale] = row.Slug
	}
	record["slug"] = slugMap
	record["status"] = page.Status
	record["lock_version"] = page.LockVersion
	record["is_indexable"] = page.IsIndexable
	record["sort_order"] = page.SortOrder
	record["type"] = page.Type
	record["parent_id"] = nil
	if page.ParentID != nil {
		record["parent_id"] = strconv.FormatInt(*page.ParentID, 10)
	}
	for field, at := range map[string]*time.Time{"published_at": page.PublishedAt, "unpublish_at": page.UnpublishAt} {
		record[field] = nil
		if at != nil {
			record[field] = at.In(zone(tz)).Format(editorTime)
		}
	}
	seo := page.Seo()
	for field, key := range pageSeoMaps {
		if m := asMap(seo[key]); m != nil {
			record[field] = m
		} else {
			record[field] = map[string]any{}
		}
	}
	record["schema_type"] = asString(asMap(seo["schema"])["type"])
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
	record["subtype"] = page.subtype()
	for k, v := range c.typeFieldRecord(page) {
		record[k] = v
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

// formTime is a datetime field's value in tz, as UTC; nil when empty.
func formTime(v any, tz *time.Location) (*time.Time, bool) {
	text := strings.TrimSpace(asString(v))
	if text == "" {
		return nil, true
	}
	for _, layout := range []string{editorTime, "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02T15:04", time.RFC3339} {
		if at, err := time.ParseInLocation(layout, text, zone(tz)); err == nil {
			utc := at.UTC()

			return &utc, true
		}
	}

	return nil, false
}

// savePageForm writes the editor's form and content to page: the lock
// version first, then where the page sits and its schedule. The message is
// why the save is refused, "" when it is written; its slugs follow.
func (c *CMS) savePageForm(ctx *admin.ActionCtx, page *PageRow, form map[string]any, content []any) (string, error) {
	t := func(key string, pairs ...string) string { return tr(ctx.Ctx, key, pairs...) }
	ch := pageFormChanges(form, page, content, c.foldTypeFields(form, page))
	ch.ExpectedLock = -1
	if v, ok := form["lock_version"]; ok && v != nil {
		if n, isInt := asInteger(v); isInt {
			if n != page.LockVersion {
				return t("pages.port.conflict"), nil
			}
			ch.ExpectedLock = n
		}
	}
	if !page.IsSystem {
		ch.Hierarchy = true
		ch.Type = asString(form["type"])
		if ch.Type == "" {
			ch.Type = page.Type
		}
		ch.ParentID = optionalID(form["parent_id"])
		typ, parentID, msg, err := c.leafPlace(ctx, t, page.Type, ch.Type, ch.ParentID)
		if msg != "" || err != nil {
			return msg, err
		}
		ch.Type, ch.ParentID = typ, parentID
		picked := page.subtype()
		if v, ok := form["subtype"]; ok {
			picked = asString(v)
		}
		def, err := c.defaultSubtype(ctx, page.Type, ch.Type, ch.ParentID, picked)
		if err != nil {
			return "", err
		}
		if def != "" {
			form = cloneMap(form)
			form["subtype"] = def
		}
		if ch.Subtype, msg = c.subtypeValue(t, page, form, ch.Type); msg != "" {
			return msg, nil
		}
		// Checked only when the page moves or retypes, as PHP's updating():
		// a stored place the rules no longer allow does not block a text edit.
		if p := (placement{
			id: page.ID, typ: ch.Type, parentID: ch.ParentID,
			typeChanged: ch.Type != page.Type, parentChanged: !sameID(ch.ParentID, page.ParentID),
		}); p.typeChanged || p.parentChanged {
			msg, err := c.checkPlacement(ctx, t, p)
			if msg != "" || err != nil {
				return msg, err
			}
		}
		var ok bool
		if ch.PublishedAt, ok = formTime(form["published_at"], ctx.Ctx.Timezone); !ok {
			ch.PublishedAt = page.PublishedAt
		}
		if ch.UnpublishAt, ok = formTime(form["unpublish_at"], ctx.Ctx.Timezone); !ok {
			ch.UnpublishAt = page.UnpublishAt
		}
		if ch.PublishedAt != nil && ch.UnpublishAt != nil && !ch.UnpublishAt.After(*ch.PublishedAt) {
			return t("pages.validation.unpublish_before_published"), nil
		}
		ch.FirstPublish = ch.Status == "published" && page.Status != "published" && ch.PublishedAt == nil
	}
	ch.UpdatedBy = auth.ID(ctx)
	saved, err := c.store.savePage(ctx, page.ID, ch)
	if err != nil {
		return "", err
	}
	if !saved {
		return t("pages.port.conflict"), nil
	}
	fresh, err := c.store.page(ctx, page.ID)
	if err != nil || fresh == nil {
		return "", err
	}

	return "", c.syncSlugs(ctx, fresh, translatedSlugs(form["slug"]))
}

func sameID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
}

// hasLiveChildren reports a page with a child out of the trash.
func (store) hasLiveChildren(ctx context.Context, id int64) (bool, error) {
	rows, err := pagesQuery().WhereEq("parent_id", id).Limit(1).Get[PageRow](ctx)

	return len(rows) > 0, err
}

// pageFormChanges are the submitted form as the row's new values; content
// is the edited block list.
func pageFormChanges(form map[string]any, page *PageRow, content []any, fields map[string]any) pageChanges {
	take := func(key string) map[string]any {
		if m := asMap(form[key]); m != nil {
			return m
		}

		return map[string]any{}
	}
	seo := cloneMap(page.Seo())
	for field, key := range pageSeoMaps {
		if _, ok := form[field]; ok || key == "title" || key == "description" {
			seo[key] = take(field)
		}
	}
	seo["og_image"] = mediaIDText(form["og_image"])
	if v, ok := form["schema_type"]; ok {
		seo["schema"] = map[string]any{"type": asString(v)}
	}
	status := asString(form["status"])
	if status == "" || page.IsSystem {
		status = page.Status
	}
	ch := pageChanges{
		Name: take("name"), Heading: take("heading"), Summary: take("summary"),
		Status: status, Fields: fields, Seo: seo, Content: content, Image: mediaIDText(form["image"]),
		FirstPublish: status == "published" && page.Status != "published" && page.PublishedAt == nil,
		IsIndexable:  page.IsIndexable, SortOrder: page.SortOrder, ExpectedLock: -1,
	}
	if _, ok := form["body"]; ok {
		body := take("body")
		ch.Body = &body
	}
	if v, ok := form["is_indexable"]; ok {
		ch.IsIndexable = truthy(v)
	}
	if v, ok := form["sort_order"]; ok {
		if n, isInt := asInteger(v); isInt {
			ch.SortOrder = n
		}
	}

	return ch
}

// saveConfirms are the conditions under which the editor's save asks first,
// mutually exclusive: a leaf flip (PageLeafType), else a subtype pick that
// strands referencing pages (none in the port: a pages field has no type filter).
func (c *CMS) saveConfirms(ctx *admin.Ctx, page *PageRow) ([]saveConfirm, error) {
	if page.IsSystem {
		return nil, nil
	}
	flip, err := c.leafFlip(ctx, func(key string, pairs ...string) string { return tr(ctx, key, pairs...) }, page)
	if err != nil || flip == nil {
		return nil, err
	}

	return []saveConfirm{*flip}, nil
}

// saveActions are the save button: the plain one while nothing needs
// confirming, else exactly one confirming twin, swapped by form conditions
// (the admin's confirm text is fixed per action). The footer's twins all
// carry mod+s: the client binds a shortcut only while its action is shown.
func (c *CMS) saveActions(s *admin.S, ctx *admin.Ctx, name string, confirms []saveConfirm) []admin.Node {
	action := func(name string) *admin.ActionBuilder {
		a := s.Action(name).Label(tr(ctx, "pages.actions.save")).Color(admin.ColorPrimary).Submit("pageEditor")
		if strings.HasPrefix(name, "save") && !strings.HasPrefix(name, "saveTop") {
			a = a.Keybinding("mod+s")
		}

		return a
	}
	if len(confirms) == 0 {
		return []admin.Node{action(name)}
	}
	whens := make([]admin.Cond, 0, len(confirms))
	for _, cf := range confirms {
		whens = append(whens, cf.when)
	}
	out := []admin.Node{action(name).HiddenIf(admin.CondAny(whens...))}
	for i, cf := range confirms {
		suffix := "LeafFlip"
		if i > 0 {
			suffix = "Subtype" + strconv.Itoa(i-1)
		}
		out = append(out, action(name+suffix).Confirm(cf.title, cf.description).HiddenIf(admin.CondNot(cf.when)))
	}

	return out
}
