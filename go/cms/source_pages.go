package cms

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

/* Source-backed pages: a page type whose pages stand for objects the host owns
in its own tables (a product, a listing). Host code creates, publishes and
trashes them through SourcePages; the admin never makes one by hand. */

// SourceBacked makes a page type's pages stand for objects the host owns
// elsewhere, one page per object, keyed by (type, source_id). Such pages are
// created and retired by host code through [CMS.SourcePages], never by hand:
// the admin's create form, type select and duplicate leave the type out, and
// the editor hides the block tabs (the page renders its type's
// [PageTemplate] while its content is null) and shows a Source card.
//
// Source loads the page's object by page.SourceID with the request's resolve
// context (its locale, rc.Load, rc.Setting), as a block's Resolve does; the
// editor's Source card gets one in the default language. ok false when it is gone,
// and the site answers 404 for the page, as for an unpublished one. The
// object reaches every block of the page as [ResolveContext.Source], the
// schema as SchemaContext.Source and the markdown twin as
// MarkdownContext.Source. A source that is a [fmt.Stringer] names itself on
// the editor's Source card. Optional on a base [PageType]; a subtype's is
// never read.
//
//	func (Listing) Source(rc *cms.ResolveContext, page *cms.PageRow) (any, bool, error) {
//		if page.SourceID == nil {
//			return nil, false, nil
//		}
//		return listings.Find(rc, *page.SourceID)
//	}
type SourceBacked interface {
	Source(rc *ResolveContext, page *PageRow) (source any, ok bool, err error)
}

// SourceAdmin links a source-backed page's editor to the admin screen of its
// object (the product's): its URL and the button's label, "" for no button.
// Optional on a [SourceBacked] type.
type SourceAdmin interface {
	SourceAdmin(ctx *admin.Ctx, page *PageRow) (url, label string, err error)
}

// sourceAdminAction is the editor's button to the page's object; nil without one.
func (c *CMS) sourceAdminAction(s *admin.S, ctx *admin.Ctx, page *PageRow) *admin.ActionBuilder {
	backed, _ := c.sourceBacked(page.Type)
	linked, ok := backed.(SourceAdmin)
	if !ok || page.SourceID == nil {
		return nil
	}
	url, label, err := linked.SourceAdmin(ctx, page)
	if err != nil {
		warnSource(ctx, page, err)

		return nil
	}
	if url == "" {
		return nil
	}

	return s.Action("pageSource").Label(label).Icon("arrow-left").URL(url)
}

// sourceBacked is the source-backed base type typ; false for a content-only
// or unregistered type, since a page outlives its type's registration.
func (c *CMS) sourceBacked(typ string) (SourceBacked, bool) {
	e, ok := c.pageTypes[typ]
	if !ok || e.isSubtype() {
		return nil, false
	}
	s, ok := e.pageType.(SourceBacked)

	return s, ok
}

func (c *CMS) isSourceBacked(typ string) bool {
	_, ok := c.sourceBacked(typ)

	return ok
}

// sourceBackedKeys are the registered source-backed type keys, in order.
func (c *CMS) sourceBackedKeys() []string {
	var out []string
	for _, key := range c.typeOrder {
		if c.isSourceBacked(key) {
			out = append(out, key)
		}
	}

	return out
}

// pageSource is the page's source object; ok true and nil for a page whose
// type is not source-backed, ok false when its source is gone.
func (c *CMS) pageSource(rc *ResolveContext, page *PageRow) (any, bool, error) {
	s, isBacked := c.sourceBacked(page.Type)
	if !isBacked {
		return nil, true, nil
	}

	return s.Source(rc.forPage(page), page)
}

// Source is the object the page stands for when its type is [SourceBacked];
// nil for a content-only page and for a layout.
//
//	listing, _ := rc.Source().(*Listing)
func (rc *ResolveContext) Source() any { return rc.source }

// sourceTypeRefusal is the message refusing a hand-made page of a
// source-backed type, "" when typ is not one.
func (c *CMS) sourceTypeRefusal(t translate, typ string) string {
	if !c.isSourceBacked(typ) {
		return ""
	}

	return t("pages.validation.type_source_backed", "type", typ)
}

// SourcePageError is a source page write the cms refused: the type is not
// source-backed, or the page's place breaks the tree rules (a type that
// requires a parent created without one). Reason is in the default language.
type SourcePageError struct {
	Type, SourceID, Reason string
}

// Error implements error.
func (e *SourcePageError) Error() string {
	return fmt.Sprintf("cms: source page %s:%s: %s", e.Type, e.SourceID, e.Reason)
}

// SourcePages writes the pages of [SourceBacked] types from host code, the
// way a host sync keeps one page per object. It owns only whether a page
// exists and its status: slug, texts, SEO, parent and layout belong to the
// editors once the page exists. Every write moves the content cache.
type SourcePages struct{ c *CMS }

// SourcePages is the host's way to create, publish and retire source-backed pages.
func (c *CMS) SourcePages() SourcePages { return SourcePages{c} }

// EnsureSourcePage is what Ensure brings a source page to.
type EnsureSourcePage struct {
	// Type is a registered [SourceBacked] type key; SourceID the object's id.
	Type, SourceID string
	// Names are the new page's name and title per locale, read only when the
	// page is created.
	Names func() map[string]string
	// Status is "draft" or "published" to move the page to, "" to keep it.
	Status string
	// CreateAs is a new page's status when Status is ""; "" is a draft.
	CreateAs string
	// ParentID places a new page; Slug is its slug in every locale of Names,
	// in the default one only for a [SourceSlugged] type ("" derives it from
	// the name). Both are read only on create.
	ParentID *int64
	Slug     string
}

// EnsuredSourcePage is the page Ensure left and what it did.
type EnsuredSourcePage struct {
	Page *PageRow
	// Created, Restored (out of the trash) and StatusChanged say what moved.
	Created, Restored, StatusChanged bool
}

// Find is the page of typ for sourceID, a trashed one included (DeletedAt
// set); nil when there is none. (type, source_id) is unique: an object has
// one page at most.
func (sp SourcePages) Find(ctx context.Context, typ, sourceID string) (*PageRow, error) {
	return firstRow[PageRow](ctx, db.Table(tablePages).Select(pageColumns...).WhereEq("type", typ).WhereEq("source_id", sourceID))
}

// SourceIDs are the source ids of the pages of typ out of the trash, for a
// sync that retires the pages whose object is gone.
func (sp SourcePages) SourceIDs(ctx context.Context, typ string) ([]string, error) {
	return db.Table(tablePages).WhereEq("type", typ).WhereNull("deleted_at").WhereNotNull("source_id").
		OrderBy("id").Pluck[string](ctx, "source_id")
}

// Children are the pages of typ directly under the page parentID, out of
// the trash, by id: what a sync moves or retires with their parent (a
// collection's subcollections, a product's variant pages). "" is every type.
func (sp SourcePages) Children(ctx context.Context, parentID int64, typ string) ([]PageRow, error) {
	q := db.Table(tablePages).Select(pageColumns...).WhereEq("parent_id", parentID).WhereNull("deleted_at")
	if typ != "" {
		q = q.WhereEq("type", typ)
	}

	return q.OrderBy("id").Get[PageRow](ctx)
}

// Ensure creates the page when it is missing, restores it from the trash and
// moves it to in.Status. A page the tree rules refuse is a [SourcePageError].
func (sp SourcePages) Ensure(ctx context.Context, in EnsureSourcePage) (EnsuredSourcePage, error) {
	c := sp.c
	if !c.isSourceBacked(in.Type) {
		return EnsuredSourcePage{}, &SourcePageError{in.Type, in.SourceID, "the type is not a registered source-backed page type"}
	}
	if strings.TrimSpace(in.SourceID) == "" {
		return EnsuredSourcePage{}, &SourcePageError{in.Type, in.SourceID, "the source id is empty"}
	}
	for _, s := range []string{in.Status, in.CreateAs} {
		if s != "" && s != "draft" && s != "published" {
			return EnsuredSourcePage{}, &SourcePageError{in.Type, in.SourceID, fmt.Sprintf("status %q is not draft or published", s)}
		}
	}
	page, err := sp.Find(ctx, in.Type, in.SourceID)
	if err != nil {
		return EnsuredSourcePage{}, err
	}
	if page == nil {
		created, err := sp.create(ctx, in)
		if !errors.Is(err, errSourcePageTaken) {
			return created, err
		}
		// Another Ensure wrote the object's page between Find and insert
		// (unique type, source_id): carry on with that one.
		if page, err = sp.Find(ctx, in.Type, in.SourceID); err != nil || page == nil {
			return EnsuredSourcePage{}, errors.Join(err, fmt.Errorf("cms: the %s page of %q is taken but not found", in.Type, in.SourceID))
		}
	}
	out := EnsuredSourcePage{Page: page}
	if page.DeletedAt != nil {
		msg, err := c.restorePage(ctx, sp.t, page)
		if err != nil {
			return out, err
		}
		if msg != "" {
			return out, &SourcePageError{in.Type, in.SourceID, msg}
		}
		out.Restored = true
	}
	if in.Status != "" && in.Status != page.Status {
		if err := sp.setStatus(ctx, page, in.Status); err != nil {
			return out, err
		}
		out.StatusChanged = true
	}
	if out.Restored || out.StatusChanged {
		fresh, err := c.store.page(ctx, page.ID)
		if err != nil {
			return out, err
		}
		if fresh != nil {
			out.Page = fresh
		}
	}

	return out, nil
}

// t is a cms message in the default language, for a refusal to host code.
func (SourcePages) t(key string, pairs ...string) string {
	return lang.With(nil, lang.Fallback, key, pairs...)
}

// errSourcePageTaken is create losing the race for an object's page.
var errSourcePageTaken = errors.New("cms: the source object already has a page")

func (sp SourcePages) create(ctx context.Context, in EnsureSourcePage) (EnsuredSourcePage, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) (EnsuredSourcePage, error) { return sp.insert(ctx, in) })
}

func (sp SourcePages) insert(ctx context.Context, in EnsureSourcePage) (EnsuredSourcePage, error) {
	c := sp.c
	if msg, err := c.checkPlacement(ctx, sp.t, placement{typ: in.Type, parentID: in.ParentID}); msg != "" || err != nil {
		if err != nil {
			return EnsuredSourcePage{}, err
		}

		return EnsuredSourcePage{}, &SourcePageError{in.Type, in.SourceID, msg}
	}
	status := in.Status
	if status == "" {
		status = in.CreateAs
	}
	if status == "" {
		status = "draft"
	}
	names := map[string]any{}
	var locales []string
	if in.Names != nil {
		for locale, name := range in.Names() {
			if name = strings.TrimSpace(name); name != "" {
				names[locale] = name
				locales = append(locales, locale)
			}
		}
	}
	sort, err := c.store.nextSortOrder(ctx, in.ParentID)
	if err != nil {
		return EnsuredSourcePage{}, err
	}
	at := now(ctx)
	var publishedAt any
	if status == "published" {
		publishedAt = at
	}
	id, err := c.store.createPage(ctx, db.Values{
		"type": in.Type, "subtype": nil, "source_id": in.SourceID, "parent_id": in.ParentID,
		"status": status, "published_at": publishedAt, "unpublish_at": nil,
		// Null renders the type's template.
		"content": nil, "name": jsonColumn(names), "title": jsonColumn(names),
		"is_indexable": true, "is_system": false, "sort_order": sort, "lock_version": 0,
		"created_by": nil, "updated_by": nil, "created_at": at, "updated_at": at,
	})
	if db.IsUniqueViolation(err) {
		return EnsuredSourcePage{}, errSourcePageTaken
	}
	if err = c.store.bumped(ctx, err); err != nil {
		return EnsuredSourcePage{}, err
	}
	if err := c.recordRevision(ctx, id, "create", ""); err != nil {
		return EnsuredSourcePage{}, err
	}
	page, err := c.store.page(ctx, id)
	if err != nil || page == nil {
		return EnsuredSourcePage{}, errors.Join(err, fmt.Errorf("cms: source page %d vanished after insert", id))
	}
	var slugs map[string]string
	switch {
	case in.Slug == "":
	case c.slugFromSource(in.Type):
		// The object's slug is the default language's; the rest come from their names.
		def, err := c.DefaultLocale(ctx)
		if err != nil {
			return EnsuredSourcePage{}, err
		}
		slugs = map[string]string{def: in.Slug}
	default:
		slugs = map[string]string{}
		for _, locale := range locales {
			slugs[locale] = in.Slug
		}
	}
	if err := c.syncSlugs(ctx, nil, page, slugs); err != nil {
		return EnsuredSourcePage{}, err
	}

	return EnsuredSourcePage{Page: page, Created: true}, auditCreated(ctx, auditPage, id, "created", nil)
}

// setStatus moves page to status; the first publish of a page with no date
// stamps published_at, as the editor's save does.
func (sp SourcePages) setStatus(ctx context.Context, page *PageRow, status string) error {
	values := db.Values{"status": status, "updated_at": now(ctx), "updated_by": nil, "lock_version": db.Raw("lock_version + 1")}
	if status == "published" && page.PublishedAt == nil {
		values["published_at"] = now(ctx)
	}

	return sp.c.store.bumped(ctx, sp.c.moveStatus(ctx, page, status, func(ctx context.Context) error {
		if _, err := sp.c.store.updatePageRow(ctx, page.ID, values); err != nil || status != "published" {
			return err
		}

		return sp.c.clearRedirectsAtPage(ctx, page.ID)
	}))
}

// Trash moves page to the trash: its paths 404 but stay its own, and Ensure
// brings it back with its texts and URLs. False when it already was
// there. A page with children out of the trash is a [SourcePageError]: trash
// them first.
func (sp SourcePages) Trash(ctx context.Context, page *PageRow) (bool, error) {
	if page == nil || page.DeletedAt != nil {
		return false, nil
	}
	msg, err := sp.c.trashPageChecked(ctx, sp.t, page, "")
	if err != nil {
		return false, err
	}
	if msg != "" {
		source := ""
		if page.SourceID != nil {
			source = *page.SourceID
		}

		return false, &SourcePageError{page.Type, source, msg}
	}

	return true, nil
}

// SourceSlugged is a [SourceBacked] type whose pages take their slug in the
// default language from their object (a product's handle) through
// [SourcePages.SetSlug]: the editor shows that one read-only and its save
// keeps it; the other languages' slugs are the editor's.
type SourceSlugged interface {
	SlugFromSource() bool
}

// slugFromSource: typ's pages take their default-language slug from their object.
func (c *CMS) slugFromSource(typ string) bool {
	backed, ok := c.sourceBacked(typ)
	if !ok {
		return false
	}
	slugged, ok := backed.(SourceSlugged)

	return ok && slugged.SlugFromSource()
}

// SetSlug gives the source page slug in the default language: the object
// owns that address. A path that changes leaves a 301 behind, as the
// editor's change does. A trashed page keeps its slug until it comes back.
func (sp SourcePages) SetSlug(ctx context.Context, page *PageRow, slug string) error {
	if page == nil || page.DeletedAt != nil || slug == "" {
		return nil
	}
	def, err := sp.c.DefaultLocale(ctx)
	if err != nil {
		return err
	}
	rows, err := sp.c.store.slugs(ctx, []int64{page.ID})
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.Locale == def && row.Slug != slug {
			return db.Transaction(ctx, func(ctx context.Context) error {
				return sp.c.syncSlugs(ctx, page, page, map[string]string{def: slug})
			})
		}
	}

	return nil
}

// RedirectTo makes the paths of page, trashed, lead (301) to target's, with
// query after them ("variant=…", "" for none), in each language both have:
// the object the page stood for shows on target now. Ensure bringing page
// back clears them; the redirects that led to page follow to target.
func (sp SourcePages) RedirectTo(ctx context.Context, page, target *PageRow, query string) error {
	if page == nil || target == nil || page.ID == target.ID {
		return nil
	}
	rows, err := sp.c.store.slugs(ctx, []int64{page.ID, target.ID})
	if err != nil {
		return err
	}
	to := map[string]string{}
	for _, row := range rows {
		if row.PageID == target.ID {
			to[row.Locale] = row.Path
		}
	}
	for _, row := range rows {
		path, ok := to[row.Locale]
		if row.PageID != page.ID || !ok {
			continue
		}
		if query != "" {
			path += "?" + query
		}
		if err := sp.c.store.recordMove(ctx, row.Locale, row.Path, path); err != nil {
			return err
		}
	}

	return nil
}

// Move puts a source page under parentID (nil: the top level) and rewrites
// its paths and its subtree's, keeping its slugs. Ensure places a page only
// when it creates it, so this is how a sync follows an object leaving its
// parent: Trash refuses a page with children, so the children of an object
// being retired move out first. A place the tree rules refuse is a
// [SourcePageError]; moving to where the page already is does nothing.
func (sp SourcePages) Move(ctx context.Context, page *PageRow, parentID *int64) error {
	c := sp.c
	source := ""
	if page.SourceID != nil {
		source = *page.SourceID
	}
	if !c.isSourceBacked(page.Type) {
		return &SourcePageError{page.Type, source, "the type is not a registered source-backed page type"}
	}
	if (page.ParentID == nil && parentID == nil) || (page.ParentID != nil && parentID != nil && *page.ParentID == *parentID) {
		return nil
	}
	msg, err := c.checkPlacement(ctx, sp.t, placement{id: page.ID, typ: page.Type, parentID: parentID, parentChanged: true})
	if err != nil {
		return err
	}
	if msg != "" {
		return &SourcePageError{page.Type, source, msg}
	}
	values := db.Values{"parent_id": parentID, "updated_at": now(ctx), "updated_by": nil, "lock_version": db.Raw("lock_version + 1")}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := c.store.bumped(ctx, audited(ctx, auditPage, page.ID, "", nil, func() error {
			_, err := c.store.updatePageRow(ctx, page.ID, values)

			return err
		})); err != nil {
			return err
		}
		moved, err := c.store.page(ctx, page.ID)
		if err != nil || moved == nil || moved.DeletedAt != nil {
			return err
		}

		return c.syncSlugs(ctx, page, moved, nil)
	})
	if errors.Is(err, errPageCycle) {
		return &SourcePageError{page.Type, source, sp.t("pages.validation.parent_cycle")}
	}

	return err
}

// URLs are the site paths ("/path", "/en/path" off the default language) of
// the live pages of typ for sourceIDs in locale, in one query; a source
// without a live page there is left out. Inside a page (ctx a ResolveContext
// or made from one) the pages and their paths are read with the request's
// other loads.
func (sp SourcePages) URLs(ctx context.Context, typ string, sourceIDs []string, locale string) (map[string]string, error) {
	out := map[string]string{}
	if len(sourceIDs) == 0 {
		return out, nil
	}
	if rc := resolvingFrom(ctx); rc != nil {
		if out, err := sp.loadURLs(rc, typ, sourceIDs, locale); !errors.Is(err, ErrLoadOutsideResolve) {
			return out, err
		}
	}
	rows, err := pagesQuery().WhereEq("type", typ).WhereIn("source_id", slices.Compact(slices.Sorted(slices.Values(sourceIDs)))).Get[PageRow](ctx)
	if err != nil || len(rows) == 0 {
		return out, err
	}
	at := now(ctx)
	ids := make([]int64, 0, len(rows))
	for i := range rows {
		if rows[i].IsLive(at) {
			ids = append(ids, rows[i].ID)
		}
	}
	paths, err := sp.c.store.paths(ctx, locale, ids)
	if err != nil {
		return out, err
	}
	languages, err := sp.c.store.languages(ctx)
	if err != nil {
		return out, err
	}
	def := defaultLocale(languages)
	for i := range rows {
		if path, ok := paths[rows[i].ID]; ok && rows[i].SourceID != nil {
			out[*rows[i].SourceID] = sp.c.urlPath(path, locale, def)
		}
	}

	return out, nil
}

// Touch marks the pages of typ for sourceIDs as changed now: a write to
// their objects that the pages show (an ecom product's price or stock)
// moves their updated_at, so the sitemap lastmod and dateModified follow. It
// is one bulk write, as a Laravel mass update: no model events, no version
// change (an editor open on the page keeps saving), no IndexNow (the host
// sends the URLs, see [CMS.IndexNow]).
func (sp SourcePages) Touch(ctx context.Context, typ string, sourceIDs []string) error {
	if len(sourceIDs) == 0 {
		return nil
	}
	_, err := db.Table(tablePages).WhereEq("type", typ).
		WhereIn("source_id", slices.Compact(slices.Sorted(slices.Values(sourceIDs)))).
		Update(ctx, db.Values{"updated_at": now(ctx), "unchanged_since": nil})

	return sp.c.store.bumped(ctx, err)
}

// Slug is the page's own segment in locale, live or not; "" when it has
// none there. A host keeps it as its object's address where a page is not
// made (an ecom product while the site shows only its variants).
func (sp SourcePages) Slug(ctx context.Context, page *PageRow, locale string) (string, error) {
	row, err := firstRow[SlugRow](ctx, db.Table(tableSlugs).WhereEq("page_id", page.ID).WhereEq("locale", locale))
	if err != nil || row == nil {
		return "", err
	}

	return row.Slug, nil
}

// sourcePageKey is a source-backed page by its type and source id.
type sourcePageKey struct{ typ, sourceID string }

// sourcePageSource is the source-backed pages of a request, by type and
// source id: one query per type in a wave.
var sourcePageSource = NewSource(func(ctx context.Context, keys []sourcePageKey) (map[sourcePageKey]*PageRow, error) {
	byType := map[string][]string{}
	var order []string
	for _, k := range keys {
		if _, seen := byType[k.typ]; !seen {
			order = append(order, k.typ)
		}
		byType[k.typ] = append(byType[k.typ], k.sourceID)
	}
	out := map[sourcePageKey]*PageRow{}
	for _, typ := range order {
		rows, err := pagesQuery().WhereEq("type", typ).WhereIn("source_id", slices.Compact(slices.Sorted(slices.Values(byType[typ])))).Get[PageRow](ctx)
		if err != nil {
			return nil, err
		}
		for i := range rows {
			if rows[i].SourceID != nil {
				out[sourcePageKey{typ, *rows[i].SourceID}] = &rows[i]
			}
		}
	}

	return out, nil
})

// loadURLs is URLs through the request's loads.
func (sp SourcePages) loadURLs(rc *ResolveContext, typ string, sourceIDs []string, locale string) (map[string]string, error) {
	out := map[string]string{}
	keys := make([]sourcePageKey, len(sourceIDs))
	for i, id := range sourceIDs {
		keys[i] = sourcePageKey{typ, id}
	}
	pages, err := rc.LoadMany(sourcePageSource, keys)
	if err != nil {
		return out, err
	}
	ids := make([]int64, 0, len(pages))
	for _, page := range pages {
		if page.IsLive(rc.now) {
			ids = append(ids, page.ID)
		}
	}
	paths, err := rc.LoadMany(pathSource, ids)
	if err != nil {
		return out, err
	}
	languages, err := sp.c.store.languages(rc)
	if err != nil {
		return out, err
	}
	def := defaultLocale(languages)
	for key, page := range pages {
		if !page.IsLive(rc.now) {
			continue
		}
		if path, ok := paths[page.ID][locale]; ok {
			out[key.sourceID] = sp.c.urlPath(path, locale, def)
		}
	}

	return out, nil
}

// warnSource reports a source lookup that failed where the page still
// renders (the editor's Source card).
func warnSource(ctx context.Context, page *PageRow, err error) {
	report(ctx, err, "reading a page's source", "cms.page.id", page.ID, "cms.page.type", page.Type)
}

// sourceCard is the editor's read-only Source card: the type, the source id
// and, when the source is a fmt.Stringer, its name.
func (c *CMS) sourceCard(s *admin.S, ctx *admin.PageCtx, page *PageRow) admin.Node {
	sourceID := ""
	if page.SourceID != nil {
		sourceID = *page.SourceID
	}
	entries := []admin.Entry{
		admin.KV(tr(ctx.Ctx, "pages.fields.type"), c.typeLabel(ctx.Ctx, page.Type)),
		admin.KV(tr(ctx.Ctx, "pages.fields.source_id"), sourceID),
	}
	source, ok, err := c.editorSource(ctx, page)
	if err != nil {
		warnSource(ctx, page, err)
	}
	if named, isNamed := source.(fmt.Stringer); ok && isNamed {
		entries = append(entries, admin.KV(tr(ctx.Ctx, "pages.fields.source_label"), named.String()))
	}

	return s.Section(s.DisplayKeyValue(entries...)).Title(tr(ctx.Ctx, "pages.sections.source")).Variant("card")
}

// editorSource is page's source read for the editor, in the default
// language, as the site would read it.
func (c *CMS) editorSource(ctx *admin.PageCtx, page *PageRow) (any, bool, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, false, err
	}
	def := defaultLocale(languages)
	rc := c.newResolveContext(ctx, Locales{Locale: def, Fallback: def, All: localeList(languages)}, now(ctx))

	return c.pageSource(rc, page)
}
