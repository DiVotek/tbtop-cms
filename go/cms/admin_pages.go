package cms

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/db"
)

/* The page editor: a status bar (admin_page_status.go), General and SEO tabs,
one tab per block and an "Add block" tab, a sidebar (publication, structure,
ordering, image) and a footer with Delete. Save, add and remove write the page
and reload the editor. */

// errPageConflict: the page was saved by someone else since the form loaded.
var errPageConflict = errors.New("cms: the page changed since the form loaded")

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
	target, err := c.pageTarget(ctx, page)
	if err != nil {
		return nil, err
	}
	// From here on page is what the editor shows, its draft included; what a
	// publish would change is asked of target.live.
	page = target.page
	// A source-backed page's blocks are its type's template: no block tabs, no
	// problems list, no leaf or subtype confirms.
	sourceBacked := c.isSourceBacked(page.Type)
	var confirms []saveConfirm
	if !sourceBacked {
		if confirms, err = c.saveConfirms(ctx.Ctx, target.live); err != nil {
			return nil, err
		}
	}
	hasChildren, err := c.store.hasLiveChildren(ctx, id)
	if err != nil {
		return nil, err
	}
	editor := &blockEditor{c: c, target: target, reload: ctx.URL("cms.pages.edit", id)}
	var blockTabs []*admin.TabSpec
	var problems *admin.ActionBuilder
	if !sourceBacked {
		if blockTabs, err = editor.tabs(s, ctx, ec); err != nil {
			return nil, err
		}
		problems = editor.problemsAction(s, ctx.Ctx, "page")
	}
	seo, err := c.seoTab(s, ctx.Ctx, page)
	if err != nil {
		return nil, err
	}
	tabs := append([]*admin.TabSpec{c.generalTab(s, ctx.Ctx, page, ec), seo}, blockTabs...)
	save := func(suffix string) []admin.Node {
		if target.drafting {
			return append([]admin.Node{editor.draftAction(s, ctx.Ctx, "save"+suffix)},
				c.saveActions(s, ctx.Ctx, "publish"+suffix, tr(ctx.Ctx, "pages.drafts.publish"), confirms)...)
		}

		return c.saveActions(s, ctx.Ctx, "save"+suffix, tr(ctx.Ctx, "tbtop-admin::action.save"), confirms)
	}
	var path *string
	if row := findSlug(slugs, ctx.DefaultLocale()); row != nil {
		path = &row.Path
	}
	footer := append(c.draftActions(s, ctx.Ctx, target), s.Spacer(), s.Action("cancel").Label(tr(ctx.Ctx, "tbtop-admin::action.cancel")).URL(ctx.URL("cms.pages")))
	footer = append(footer, save("")...)
	if !page.IsSystem && !hasChildren {
		footer = append([]admin.Node{c.pageDeleteAction(s, ctx.Ctx, page)}, footer...)
	}
	statusBar, err := c.pageStatusBar(s, ctx, target, path, problems, save("Top"))
	if err != nil {
		return nil, err
	}
	warning, err := c.draftWarning(s, ctx.Ctx, target)
	if err != nil {
		return nil, err
	}
	head := append([]admin.Node{s.Number("lock_version").SetMeta("hidden", true), statusBar}, warning...)
	form := s.Form("pageEditor", append(head,
		s.Grid(admin.Breakpoints{SM: 1, LG: 3},
			s.Stack(s.Tabs(tabs...)).ColSpan(admin.Breakpoints{SM: 1, LG: 2}),
			c.pageSidebar(s, ctx, page, target.drafting),
		).Gap(6),
		s.Flex(footer...).Justify("end").Gap(2),
	)...).
		Record(c.targetRecord(target, slugs, ctx.Ctx.Timezone)).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			return editor.publish(actx, in)
		})

	return s.Stack(form), nil
}

// pageSidebar: publication, structure, ordering and image cards. While its
// edits go to a draft (drafting) the page has no status to pick: Publish and
// Unpublish are buttons.
func (c *CMS) pageSidebar(s *admin.S, pctx *admin.PageCtx, page *PageRow, drafting bool) admin.Node {
	ctx := pctx.Ctx
	publishedAt := s.Datetime("published_at").Label(tr(ctx, "pages.fields.published_at")).HelperText(tr(ctx, "pages.fields.published_at_hint"))
	unpublishAt := s.Datetime("unpublish_at").Label(tr(ctx, "pages.fields.unpublish_at")).HelperText(tr(ctx, "pages.fields.unpublish_at_hint"))
	publication := []admin.Node{s.Boolean("is_indexable").Label(tr(ctx, "pages.fields.is_indexable"))}
	if drafting {
		publishedAt.Label(tr(ctx, "pages.drafts.published_at")).HelperText(tr(ctx, "pages.drafts.published_at_hint"))
		publication = append([]admin.Node{s.Datetime(draftScheduleField).Label(tr(ctx, "pages.drafts.schedule.field")).
			HelperText(tr(ctx, "pages.drafts.schedule.hint"))}, append(publication, publishedAt, unpublishAt)...)
	} else {
		unpublished := admin.CondNeq("status", "published")
		publication = append([]admin.Node{
			// A system page (home, the error pages) keeps its status; the save
			// ignores a submitted one.
			s.Select("status").Label(tr(ctx, "pages.fields.status")).Required().Disabled(page.IsSystem).Options(
				admin.Opt("draft", tr(ctx, "pages.status.draft")),
				admin.Opt("published", tr(ctx, "pages.status.published")),
			),
		}, append(publication, publishedAt.HiddenIf(unpublished), unpublishAt.HiddenIf(unpublished))...)
	}
	card := func(title string, children ...admin.Node) admin.Node {
		return s.Section(children...).Title(title).Variant("card")
	}
	// A source-backed page's type is its source's, not an editor's pick.
	sourceBacked := c.isSourceBacked(page.Type)
	var structure []admin.Node
	if !sourceBacked {
		structure = append(structure,
			s.Select("type").Label(tr(ctx, "pages.fields.type")).Required().Options(c.typeChoices(ctx, page.Type)...).Disabled(page.IsSystem))
		if sub := c.subtypeSelect(s, ctx, page.Type, "subtype", true); sub != nil && !page.IsSystem {
			structure = append(structure, sub)
		}
	}
	structure = append(structure, c.parentPicker(s, ctx, page).Disabled(page.IsSystem))
	cards := []admin.Node{
		card(tr(ctx, "pages.sections.publication"), publication...),
		card(tr(ctx, "pages.sections.structure"), structure...),
		card(tr(ctx, "pages.sections.ordering"), s.Number("sort_order").Label(tr(ctx, "pages.fields.sort_order"))),
		card(tr(ctx, "pages.fields.image"), s.Media("image").Label(tr(ctx, "pages.fields.image")).Variant("preview")),
	}
	if sourceBacked {
		cards = append(cards, c.sourceCard(s, pctx, page))
	}

	return s.Stack(cards...).Gap(4)
}

func (c *CMS) pageDeleteAction(s *admin.S, ctx *admin.Ctx, page *PageRow) *admin.ActionBuilder {
	return s.Action("pageEditDelete").Label(tr(ctx, "tbtop-admin::action.delete")).Color(admin.ColorDanger).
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
	switch {
	case page.IsHome() || page.isErrorPage():
	case c.slugFromSource(page.Type):
		slug := s.Slug("slug").Label(tr(ctx, "pages.fields.slug")).Required().Translatable().FromField("name").
			HelperText(tr(ctx, "pages.fields.slug_from_source"))
		// With one language the object owns every slug: nothing here to edit.
		if languages, err := c.store.languages(ctx); err == nil && len(languages) <= 1 {
			slug = s.Slug("slug").Label(tr(ctx, "pages.fields.slug")).Translatable().Disabled().
				HelperText(tr(ctx, "pages.fields.slug_from_source_only"))
		}
		fields = append(fields, slug)
	default:
		fields = append(fields, s.Slug("slug").Label(tr(ctx, "pages.fields.slug")).Required().Translatable().FromField("name").
			HelperText(tr(ctx, "pages.fields.slug_edit_hint")))
	}
	fields = append(fields,
		s.Text("heading").Label(tr(ctx, "pages.fields.heading")).Translatable().HelperText(tr(ctx, "pages.fields.heading_hint")),
		s.Textarea("summary").Label(tr(ctx, "pages.fields.summary")).Translatable(),
		s.Richtext("body").Label(tr(ctx, "pages.fields.body")).Translatable().Images(),
	)
	fields = append(fields, c.typeFieldNodes(s, ctx, page, ec)...)
	if starter := c.starterSection(s, ctx, page); starter != nil {
		fields = append(fields, starter)
	}

	return s.Tab(tr(ctx, "pages.tabs_edit.general")).Name("general").Children(fields...)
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
func (c *CMS) targetRecord(target blockTarget, slugs []SlugRow, tz *time.Location) map[string]any {
	record := c.pageRecord(target.page, target.draft.overSlugs(slugs), tz)
	if target.drafting {
		record[draftScheduleField] = nil
		if target.draft != nil && target.draft.PublishAt != nil {
			record[draftScheduleField] = target.draft.PublishAt.In(zone(tz)).Format(editorTime)
		}
	}

	return record
}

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
	c.schemaFieldRecord(page, record)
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

// refusal is why a page write is refused, under the form field it concerns;
// zero when it is written.
type refusal struct{ field, message string }

func refuse(field, message string) refusal {
	if message == "" {
		return refusal{}
	}

	return refusal{field, message}
}

func (r refusal) refused() bool { return r.message != "" }

// invalid is the refusal as the form's field error.
func (r refusal) invalid() error {
	return admin.Invalid(admin.ValidationErrors{r.field: {r.message}})
}

// savePageForm writes the editor's form and content to target's page: the
// lock version first, then where the page sits and its schedule. A refusal
// says why the save is refused, under which field; its slugs follow. While the
// page's edits go to a draft only publish writes the page itself, and drops
// the draft.
func (c *CMS) savePageForm(ctx *admin.ActionCtx, target blockTarget, form map[string]any, content []any, publish bool) (refusal, error) {
	t := func(key string, pairs ...string) string { return tr(ctx.Ctx, key, pairs...) }
	page, stored := target.page, target.live
	if target.drafting {
		form = cloneMap(form)
		form["status"] = page.Status
		if publish {
			form["status"] = "published"
		}
	}
	ch := pageFormChanges(form, page, content, c.foldTypeFields(form, page))
	c.foldSchemaFields(form, page, ch.Seo)
	ch.KeepContent = c.isSourceBacked(page.Type)
	ch.ExpectedLock = -1
	if v, ok := form["lock_version"]; ok && v != nil {
		if n, isInt := asInteger(v); isInt {
			if n != page.LockVersion {
				return refusal{}, errPageConflict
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
		// Only host code makes a source-backed page; the editor never offers
		// the type, so this refuses a form built outside it.
		if ch.Type != page.Type {
			if msg := c.sourceTypeRefusal(t, ch.Type); msg != "" {
				return refuse("type", msg), nil
			}
		}
		ch.ParentID = optionalID(form["parent_id"])
		typ, parentID, msg, err := c.leafPlace(ctx, t, page.Type, ch.Type, ch.ParentID)
		if msg != "" || err != nil {
			return refuse("parent_id", msg), err
		}
		ch.Type, ch.ParentID = typ, parentID
		picked := page.subtype()
		if v, ok := form["subtype"]; ok {
			picked = asString(v)
		}
		def, err := c.defaultSubtype(ctx, page.Type, ch.Type, ch.ParentID, picked)
		if err != nil {
			return refusal{}, err
		}
		if def != "" {
			form = cloneMap(form)
			form["subtype"] = def
		}
		if ch.Subtype, msg = c.subtypeValue(t, page, form, ch.Type); msg != "" {
			if ch.Type != page.Type {
				return refuse("type", msg), nil
			}

			return refuse("subtype", msg), nil
		}
		// Checked only when the page moves or retypes: a stored place the
		// rules no longer allow does not block a text edit.
		if p := (placement{
			id: page.ID, typ: ch.Type, parentID: ch.ParentID,
			typeChanged: ch.Type != stored.Type, parentChanged: !sameID(ch.ParentID, stored.ParentID),
		}); p.typeChanged || p.parentChanged {
			msg, err := c.checkPlacement(ctx, t, p)
			if msg != "" || err != nil {
				return refuse("type", msg), err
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
			return refuse("unpublish_at", t("pages.validation.unpublish_before_published")), nil
		}
		ch.FirstPublish = ch.Status == "published" && page.Status != "published" && ch.PublishedAt == nil
	}
	ch.UpdatedBy = auth.ID(ctx)
	if target.drafting {
		if !publish {
			return c.saveDraftForm(ctx, target, ch, form)
		}
		// Publish is now: a date just typed asked for later.
		if at, moved, why := c.draftDate(ctx, target, form); why.refused() || moved && at != nil {
			return refuse(draftScheduleField, t("pages.drafts.schedule.publish_now")), nil
		}
		slugs, err := c.editorSlugs(ctx, ch.Type, target.draft, form)
		if err != nil {
			return refusal{}, err
		}
		values := target.draft.values()
		maps.Copy(values, ch.values(now(ctx)))

		return cycleRefused(t, c.publishDraft(ctx, stored, values, slugs, ch.ExpectedLock, ch.UpdatedBy))
	}
	unchanged, err := c.editorSaveUnchanged(ctx, page, ch, form)
	if unchanged || err != nil {
		return refusal{}, err
	}

	return cycleRefused(t, db.Transaction(ctx, func(ctx context.Context) error {
		return audited(ctx, auditPage, page.ID, statusEvent(page.Status, ch.Status), nil, func() error {
			saved, err := c.store.savePage(ctx, page.ID, ch)
			if err != nil {
				return err
			}
			if !saved {
				return errPageConflict
			}
			if err := c.writePageRefs(ctx, page.ID); err != nil {
				return err
			}
			if err := c.recordSave(ctx, page, ch.UpdatedBy); err != nil {
				return err
			}
			fresh, err := c.store.page(ctx, page.ID)
			if err != nil || fresh == nil {
				return err
			}

			slugs, err := c.editorSlugs(ctx, fresh.Type, nil, form)
			if err != nil {
				return err
			}

			return c.syncSlugs(ctx, page, fresh, slugs)
		})
	}))
}

// cycleRefused is a save's error, or its refusal when the page would stand
// under itself.
func cycleRefused(t translate, err error) (refusal, error) {
	if errors.Is(err, errPageCycle) {
		return refuse("parent_id", t("pages.validation.parent_cycle")), nil
	}

	return refusal{}, err
}

// saveDraftForm keeps the editor's changes as the page's draft, and when it
// publishes itself. A new date is refused while the draft could not go live.
func (c *CMS) saveDraftForm(ctx *admin.ActionCtx, target blockTarget, ch pageChanges, form map[string]any) (refusal, error) {
	at, moved, why := c.draftDate(ctx, target, form)
	if why.refused() {
		return why, nil
	}
	next, _, err := pageAfter(target.page, ch.values(now(ctx)))
	if err != nil {
		return refusal{}, err
	}
	if moved && at != nil {
		// The editor showed that the page changed under its draft: a new time
		// takes that change as known.
		problems, err := c.draftProblems(ctx, ui(ctx.Ctx), goingLive{live: target.live, next: next, at: *at})
		if err != nil {
			return refusal{}, err
		}
		if len(problems) > 0 {
			return refuse(draftScheduleField, draftProblemsText(ctx.Ctx, problems)), nil
		}
	}
	slugs, err := c.editorSlugs(ctx, next.Type, target.draft, form)
	if err != nil {
		return refusal{}, err
	}
	err = c.saveDraft(ctx, target.live, draftSave{next: next, slugs: slugs, userID: ch.UpdatedBy, reschedule: moved, publishAt: at})
	if errors.Is(err, errNothingToSchedule) {
		return refuse(draftScheduleField, tr(ctx.Ctx, "pages.drafts.schedule.nothing")), nil
	}

	return refusal{}, err
}

// editorSlugs are the slugs the editor's form sets for a page of typ, over
// those its draft holds.
func (c *CMS) editorSlugs(ctx context.Context, typ string, draft *pageDraft, form map[string]any) (map[string]string, error) {
	slugs := draft.slugs()
	maps.Copy(slugs, translatedSlugs(form["slug"]))
	// The object owns its page's slug in the default language.
	if c.slugFromSource(typ) {
		def, err := c.DefaultLocale(ctx)
		if err != nil {
			return nil, err
		}
		delete(slugs, def)
	}

	return slugs, nil
}

// editorSaveUnchanged reports a save that would leave the page and its
// slugs as they are: it writes nothing, no revision or audit entry, and
// updated_at stays.
func (c *CMS) editorSaveUnchanged(ctx context.Context, page *PageRow, ch pageChanges, form map[string]any) (bool, error) {
	if pageWriteChanges(page, ch.values(now(ctx))) {
		return false, nil
	}
	slugs, err := c.editorSlugs(ctx, page.Type, nil, form)
	if err != nil {
		return false, err
	}
	moved, err := c.slugsMove(ctx, page, slugs)

	return !moved, err
}

// statusEvent is the audit event of a save that moves a page from status
// before to after: published or unpublished, "" (updated) when it stays.
func statusEvent(before, after string) string {
	switch {
	case after == "" || after == before:
		return ""
	case after == "published":
		return "published"
	}

	return "unpublished"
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
	// Like spatie's setTranslations, a submitted map overlays the stored one:
	// a locale the site no longer has (the form does not hand it on) stays.
	overlay := func(column string) map[string]any {
		submitted := take(column)
		if len(submitted) == 0 {
			return submitted
		}
		out := cloneMap(page.Translations(column))
		maps.Copy(out, submitted)

		return out
	}
	ch := pageChanges{
		Name: overlay("name"), Heading: overlay("heading"), Summary: overlay("summary"),
		Status: status, Fields: fields, Seo: seo, Content: content, Image: mediaIDText(form["image"]),
		FirstPublish: status == "published" && page.Status != "published" && page.PublishedAt == nil,
		IsIndexable:  page.IsIndexable, SortOrder: page.SortOrder, ExpectedLock: -1,
	}
	if _, ok := form["body"]; ok {
		body := overlay("body")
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
// strands referencing pages (PageSubtypeChange).
func (c *CMS) saveConfirms(ctx *admin.Ctx, page *PageRow) ([]saveConfirm, error) {
	if page.IsSystem {
		return nil, nil
	}
	flip, err := c.leafFlip(ctx, func(key string, pairs ...string) string { return tr(ctx, key, pairs...) }, page)
	if err != nil {
		return nil, err
	}
	var out []saveConfirm
	if flip != nil {
		out = append(out, *flip)
	}
	subtypes, err := c.subtypeChangeConfirms(ctx, page)
	if err != nil {
		return nil, err
	}
	for i, cf := range subtypes {
		cf.suffix = "Subtype" + strconv.Itoa(i)
		if flip != nil {
			cf.when = admin.CondAll(cf.when, admin.CondNot(flip.when))
		}
		out = append(out, cf)
	}

	return out, nil
}

// saveActions are the button name that submits the editor, labelled label: the plain one while nothing needs
// confirming, else exactly one confirming twin, swapped by form conditions
// (the admin's confirm text is fixed per action). The footer's twins all
// carry mod+s: the client binds a shortcut only while its action is shown.
func (c *CMS) saveActions(s *admin.S, ctx *admin.Ctx, name, label string, confirms []saveConfirm) []admin.Node {
	action := func(name string) *admin.ActionBuilder {
		a := s.Action(name).Label(label).Color(admin.ColorPrimary).Submit("pageEditor")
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
	for _, cf := range confirms {
		out = append(out, action(name+cf.suffix).Confirm(cf.title, cf.description).HiddenIf(admin.CondNot(cf.when)))
	}

	return out
}
