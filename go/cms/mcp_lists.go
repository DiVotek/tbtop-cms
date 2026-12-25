package cms

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/mcp"
	"go.laravel.com/db"
	"go.laravel.com/web"
)

/* The cms's list operations take the registry's list arguments (where, sort,
fields, limit, offset) and answer {items, more}, as every list in the
registry does: cms.pages.list({where: {field: "type", op: "eq", value:
"article"}, fields: ["id", "name.en", "blocks"]}). A page list is in brief
(cms.pages.get reads one whole); the other lists' items are their records.
Every item is typed for describe. */

var pageListFields = mcp.Fields{
	{Name: "id", Type: "number", Column: tablePages + ".id"},
	{Name: "parent_id", Type: "number", Column: tablePages + ".parent_id", Desc: "null at the top level"},
	{Name: "type", Column: tablePages + ".type", Desc: "a page type key from cms.site.describe"},
	{Name: "subtype", Column: tablePages + ".subtype"},
	{Name: "status", Column: tablePages + ".status", Desc: "draft or published"},
	{Name: "external_id", Column: tablePages + ".external_id"},
	{Name: "name", Column: tablePages + ".name", Desc: "JSON by locale: use contains"},
	{Name: "heading", Column: tablePages + ".heading", Desc: "JSON by locale: use contains"},
	{Name: "blocks", Column: tablePages + ".content", Desc: "the blocks as JSON: use contains, with a kind (\"faq\") or a text"},
	{Name: "published_at", Type: "date", Column: tablePages + ".published_at"},
	{Name: "updated_at", Type: "date", Column: tablePages + ".updated_at"},
	{Name: "created_at", Type: "date", Column: tablePages + ".created_at"},
	{Name: "slug", Column: "slug", Desc: "in any locale",
		Related: &mcp.Related{Table: tableSlugs, Key: "page_id", Outer: tablePages + ".id"}},
}

var entryListFields = mcp.Fields{
	{Name: "id", Type: "number"},
	{Name: "title"},
	{Name: "status", Desc: "published or draft"},
	{Name: "data", Desc: "the fields as JSON: use contains"},
	{Name: "updated_at", Type: "date"},
	{Name: "created_at", Type: "date"},
}

var mediaListFields = mcp.Fields{
	{Name: "id", Type: "number"},
	{Name: "name"},
	{Name: "alt"},
	{Name: "mime", Desc: "image/jpeg and the like"},
	{Name: "width", Type: "number"},
	{Name: "height", Type: "number"},
	{Name: "size", Type: "number", Desc: "bytes"},
	{Name: "created_at", Type: "date"},
}

var redirectListFields = mcp.Fields{
	{Name: "id", Type: "number"},
	{Name: "locale"},
	{Name: "from_path"},
	{Name: "to_path"},
	{Name: "status_code", Type: "number"},
	{Name: "is_auto", Type: "boolean", Desc: "made by the cms when a page moved"},
	{Name: "created_at", Type: "date"},
}

var submissionListFields = mcp.Fields{
	{Name: "id", Type: "number"},
	{Name: "page_id", Type: "number"},
	{Name: "locale"},
	{Name: "status", Desc: "how its delivery went"},
	{Name: "lead_status", Desc: "new, read, processed or discarded"},
	{Name: "fields", Column: "payload", Desc: "what the visitor sent, as JSON: use contains"},
	{Name: "created_at", Type: "date"},
}

type pagesList struct {
	mcp.List
}

type entriesList struct {
	Collection string `json:"collection" mcp:"required" desc:"A collection key from cms.site.describe."`
	mcp.List
}

type submissionsList struct {
	Form string `json:"form" mcp:"required" desc:"The form block's kind, as cms.site.describe lists it under blocks."`
	mcp.List
}

type plainList struct {
	mcp.List
}

func (c *CMS) listOps(o *mcp.Ops) {
	o.Read("cms.pages.list", "Pages out of the trash, drafts too, in tree order unless sorted, in brief: names, block kinds and missing SEO texts. Read a page whole with cms.pages.get, in the same script: list.items.map(p => cms.pages.get({id: p.id})).",
		func(r *web.Request, in pagesList) (mcp.Page[pageBrief], error) { return c.listPages(r, in.List) }).WithFields(pageListFields)
	o.Read("cms.entries.list", "The entries of a collection (phones, emails, social links, the site's own lists), drafts too, in the site's order unless sorted.",
		func(r *web.Request, in entriesList) (mcp.Page[entryView], error) { return c.listEntries(r, in) }).WithFields(entryListFields)
	o.Read("cms.media.list", "The media library, the last added first unless sorted. Find a file already uploaded and pass its id as a media value instead of importing it again.",
		func(r *web.Request, in plainList) (mcp.Page[mediaView], error) { return c.listMedia(r, in.List) }).WithFields(mediaListFields)
	o.Read("cms.redirects.list", "The site's redirects, the last made first unless sorted; is_own marks those this token made (only those change here).",
		func(r *web.Request, in plainList) (mcp.Page[redirectView], error) { return c.listRedirects(r, in.List) }).WithFields(redirectListFields)
	o.Read("cms.submissions.list", "A form's submissions (what visitors sent through it), newest first unless sorted. Personal data: only a token issued with --submissions reads them.",
		func(r *web.Request, in submissionsList) (mcp.Page[submissionView], error) {
			return c.listSubmissions(r, in)
		}).WithFields(submissionListFields)
}

// opCall is an API call of the request's token for an operation: the
// token's checks run first, and a refusal is the operation's error.
func (c *CMS) opCall(r *web.Request, writes bool, input map[string]any) (*apiCall, error) {
	session, err := c.apiSession(r)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, &admin.HTTPError{Status: 401, Message: "Unauthenticated."}
	}
	call, refused, err := c.apiStart(r, session, input, writes, cmp.Or(auditVia(r.Context()), "mcp"))
	if err != nil {
		return nil, err
	}
	if refused != nil {
		_, err := toolResult(*refused)

		return nil, err
	}

	return call, nil
}

func (c *CMS) listPages(r *web.Request, list mcp.List) (mcp.Page[pageBrief], error) {
	a, err := c.opCall(r, false, nil)
	if err != nil {
		return mcp.Page[pageBrief]{}, err
	}
	q := db.Table(tablePages).Select(tablePages + ".*").WhereNull(tablePages + ".deleted_at")
	if len(list.Sort) == 0 {
		q = q.OrderBy(tablePages + ".sort_order")
	}
	if q, err = pageListFields.Apply(q, list, tablePages+".id"); err != nil {
		return mcp.Page[pageBrief]{}, err
	}
	rows, err := q.Get[PageRow](a)
	if err != nil {
		return mcp.Page[pageBrief]{}, err
	}
	ids := make([]int64, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	slugs, err := c.store.slugs(a, ids)
	if err != nil {
		return mcp.Page[pageBrief]{}, err
	}
	targets, err := a.targets(rows)
	if err != nil {
		return mcp.Page[pageBrief]{}, err
	}
	items := make([]pageBrief, len(rows))
	for i, t := range targets {
		if items[i], err = a.pageBrief(t, slugs); err != nil {
			return mcp.Page[pageBrief]{}, err
		}
	}

	return mcp.PageOf(items, list), nil
}

// pageBrief is t.page in brief, its URLs as the page answer gives them.
func (a *apiCall) pageBrief(t blockTarget, slugs []SlugRow) (pageBrief, error) {
	p := t.page
	full, err := a.c.apiPage(a, t, slugs, nil, a.locales, now(a))
	if err != nil {
		return pageBrief{}, err
	}
	var view struct {
		URL map[string]*string `json:"url"`
	}
	if err := asLooseView(full, &view); err != nil {
		return pageBrief{}, err
	}
	brief := pageBrief{ID: p.ID, ParentID: p.ParentID, Type: p.Type, Subtype: p.Subtype, Status: p.Status,
		DisplayState: displayState(t.live, now(a)), Draft: t.draft != nil, Name: map[string]*string{}, URL: view.URL, LockVersion: p.LockVersion,
		Blocks: []string{}, SEOMissing: []string{}}
	if at, ok := isoTime(p.UpdatedAt).(string); ok {
		brief.UpdatedAt = &at
	}
	names := p.Translations("name")
	for _, locale := range a.locales.writable {
		if text, ok := names[locale].(string); ok && text != "" {
			brief.Name[locale] = &text
		} else {
			brief.Name[locale] = nil
		}
	}
	for _, row := range blockRows(p.Content()) {
		brief.Blocks = append(brief.Blocks, rowKind(row))
	}
	for _, gap := range seoGaps(p, a.locales.active) {
		brief.SEOMissing = append(brief.SEOMissing, gap.locale+"."+gap.key)
	}

	return brief, nil
}

func (c *CMS) listEntries(r *web.Request, in entriesList) (mcp.Page[entryView], error) {
	a, err := c.opCall(r, false, nil)
	if err != nil {
		return mcp.Page[entryView]{}, err
	}
	a.params = map[string]string{"collection": in.Collection}
	col, missing := a.collection()
	if missing != nil {
		_, err := toolResult(*missing)

		return mcp.Page[entryView]{}, err
	}
	_, fs, err := a.entryForm(col)
	if err != nil {
		return mcp.Page[entryView]{}, err
	}
	q := db.Table(tableEntries).WhereEq("collection", col.Key()).WhereNull("deleted_at")
	if len(in.Sort) == 0 {
		q = q.OrderBy("sort_order")
	}

	return listed[EntryRow, entryView](a, q, entryListFields, in.List, func(e *EntryRow) *Object { return entryJSON(*e, fs) })
}

func (c *CMS) listMedia(r *web.Request, list mcp.List) (mcp.Page[mediaView], error) {
	a, err := c.opCall(r, false, nil)
	if err != nil {
		return mcp.Page[mediaView]{}, err
	}
	if ok, err := hasTable(a, tableMedia); err != nil || !ok {
		return mcp.Page[mediaView]{}, err
	}
	q := mediaListQuery()
	if len(list.Sort) == 0 {
		q = q.OrderByDesc("id")
	}

	return listed[apiMedia, mediaView](a, q, mediaListFields, list, a.mediaJSON)
}

func (c *CMS) listRedirects(r *web.Request, list mcp.List) (mcp.Page[redirectView], error) {
	a, err := c.opCall(r, false, nil)
	if err != nil {
		return mcp.Page[redirectView]{}, err
	}
	q := db.Table(tableRedirects)
	if len(list.Sort) == 0 {
		q = q.OrderByDesc("id")
	}

	return listed[RedirectRow, redirectView](a, q, redirectListFields, list, a.redirectJSON)
}

func (c *CMS) listSubmissions(r *web.Request, in submissionsList) (mcp.Page[submissionView], error) {
	a, err := c.opCall(r, false, nil)
	if err != nil {
		return mcp.Page[submissionView]{}, err
	}
	if refused := a.submissionsRefusal(); refused != nil {
		_, err := toolResult(*refused)

		return mcp.Page[submissionView]{}, err
	}
	q := db.Table(tableSubmissions).WhereEq("kind", in.Form)
	if len(in.Sort) == 0 {
		q = q.OrderByDesc("id")
	}

	return listed[SubmissionRow, submissionView](a, q, submissionListFields, in.List, func(s *SubmissionRow) *Object { return submissionJSON(*s) })
}

// listed is the page of q's rows that list names, each as its answer
// (shown) in the item type V.
func listed[R, V any](a *apiCall, q *db.Query, fields mcp.Fields, list mcp.List, shown func(*R) *Object) (mcp.Page[V], error) {
	q, err := fields.Apply(q, list, "id")
	if err != nil {
		return mcp.Page[V]{}, err
	}
	rows, err := q.Get[R](a)
	if err != nil {
		return mcp.Page[V]{}, err
	}
	items := make([]V, len(rows))
	for i := range rows {
		if err := asView(shown(&rows[i]), &items[i]); err != nil {
			return mcp.Page[V]{}, err
		}
	}

	return mcp.PageOf(items, list), nil
}

// asLooseView reads the keys of an answer view names, the others left out.
func asLooseView(answer *Object, view any) error {
	raw, err := marshal(answer)
	if err != nil {
		return err
	}

	return json.Unmarshal(raw, view)
}

// asView reads an answer into its typed view. A key the view lacks is an
// error: the type describe prints must not leave out what the answer holds.
func asView(answer *Object, view any) error {
	raw, err := marshal(answer)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	decoder.UseNumber()
	if err := decoder.Decode(view); err != nil {
		return fmt.Errorf("cms: an answer does not fit %T: %w", view, err)
	}

	return nil
}
