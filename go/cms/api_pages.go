package cms

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"

	"github.com/DiVotek/tbtop-cms/go/cms/richtext"
)

/* The pages routes' work: read the pages a token reaches, create and change
them, publish and delete. A port of PHP PagesController, PageApiWriter,
ApiAccess, FieldGroupGate, TokenController, LocalesController and
TypeFieldsController. Every write is followed by the slug writer, as PHP's
observers write slugs after a save. */

const (
	apiPerPage = 50
	// articleType is what v1 creates; categoryType is the built-in section type.
	articleType  = "article"
	categoryType = "category"
)

func apiNoPage() apiAnswer     { return apiMessage(404, "No such page.") }
func apiOutOfScope() apiAnswer { return apiMessage(403, "This token may not reach this page.") }

// s builds in the panel's default UI locale: a token request has no admin
// user's language, as PHP's API answers in app.locale.
func (a *apiCall) s() *admin.S {
	ctx := admin.NewCtx(a)
	ctx.Locale = a.c.defaultUILocale()
	ctx.Strings = a.c.cfg.Lang[ctx.Locale]

	return admin.NewS(ctx)
}

func (a *apiCall) pageJSON(p *PageRow) (*Object, error) {
	slugs, err := a.c.store.slugs(a, []int64{p.ID})
	if err != nil {
		return nil, err
	}

	return a.c.apiPage(a, p, slugs, a.c.apiFieldsOf(a.s(), p.Type), a.locales, now(a))
}

func stringsOf[T ~string](list []T) []string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = string(v)
	}

	return out
}

func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}

	return list
}

// token is GET /token: what the calling token reaches. Empty fields means every field.
func (a *apiCall) tokenInfo() (apiAnswer, error) {
	s := a.token.scope

	return apiJSON(200, Obj(
		"pages", orEmpty(s.PageIDs), "trees", orEmpty(s.TreeIDs), "parents", orEmpty(s.ParentIDs),
		"types", orEmpty(s.ChildTypes), "actions", stringsOf(s.Actions), "fields", stringsOf(s.FieldGroups),
		"site", stringsOf(s.Site),
	)), nil
}

// locales is GET /locales: the default locale and the ones the site shows.
func (a *apiCall) localeList() (apiAnswer, error) {
	return apiJSON(200, Obj("default", a.locales.def, "active", orEmpty(a.locales.active))), nil
}

// typeFields is GET /types/{type}/fields, for the types the token may create.
func (a *apiCall) typeFields() (apiAnswer, error) {
	key := a.r.PathValue("type")
	if _, ok := a.c.pageTypes[key]; !ok {
		return apiMessage(404, "No such page type."), nil
	}
	if s := a.token.scope; !s.reachesAnything() || !s.allowsType(key) {
		return apiOutOfScope(), nil
	}

	return apiJSON(200, describeFields(a.c.apiFieldsOf(a.s(), key))), nil
}

// perPage is per_page (1 to 100), into errs when wrong.
func perPage(input map[string]any, errs *apiErrors) int64 {
	value, ok := input["per_page"]
	if !ok {
		return apiPerPage
	}
	n, ok := asInteger(value)
	switch {
	case !ok:
		errs.add("per_page", msgNotInteger("per_page"))
	case n < 1:
		errs.add("per_page", "The per page field must be at least 1.")
	case n > 100:
		errs.add("per_page", "The per page field must not be greater than 100.")
	default:
		return n
	}

	return apiPerPage
}

func pageNumber(input map[string]any) int64 {
	if n, ok := asInteger(input["page"]); ok && n >= 1 {
		return n
	}

	return 1
}

func pageMeta(page, per, total int64) *Object {
	last := max((total+per-1)/per, 1)

	return Obj("current_page", page, "last_page", last, "per_page", per, "total", total)
}

// index is GET /pages: the pages in reach, by sort_order then id, 50 a page.
func (a *apiCall) index() (apiAnswer, error) {
	var errs apiErrors
	var parentID *int64
	if v, ok := a.input["parent_id"]; ok {
		if n, ok := asInteger(v); ok {
			parentID = &n
		} else {
			errs.add("parent_id", msgNotInteger("parent_id"))
		}
	}
	per := perPage(a.input, &errs)
	kind, hasKind := a.input["type"]
	if _, isString := kind.(string); hasKind && !isString {
		errs.add("type", msgNotString("type"))
	}
	status, hasStatus := a.input["status"]
	if hasStatus && status != "draft" && status != "published" {
		errs.add("status", msgInvalid("status"))
	}
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	pages, err := a.reachable()
	if err != nil {
		return apiAnswer{}, err
	}
	pages = slices.DeleteFunc(pages, func(p PageRow) bool {
		return (parentID != nil && (p.ParentID == nil || *p.ParentID != *parentID)) ||
			(hasKind && p.Type != kind) || (hasStatus && p.Status != status)
	})
	slices.SortFunc(pages, func(x, y PageRow) int {
		if x.SortOrder != y.SortOrder {
			return int(x.SortOrder - y.SortOrder)
		}

		return int(x.ID - y.ID)
	})
	page := pageNumber(a.input)
	total := int64(len(pages))
	from := min((page-1)*per, total)
	window := pages[from:min(from+per, total)]
	ids := make([]int64, len(window))
	for i, p := range window {
		ids[i] = p.ID
	}
	slugs, err := a.c.store.slugs(a, ids)
	if err != nil {
		return apiAnswer{}, err
	}
	fields := map[string]apiTypeFields{}
	data := []any{}
	for i := range window {
		p := &window[i]
		if _, ok := fields[p.Type]; !ok {
			fields[p.Type] = a.c.apiFieldsOf(a.s(), p.Type)
		}
		row, err := a.c.apiPage(a, p, slugs, fields[p.Type], a.locales, now(a))
		if err != nil {
			return apiAnswer{}, err
		}
		data = append(data, row)
	}

	return apiJSON(200, Obj("data", data, "meta", pageMeta(page, per, total))), nil
}

// reachable are the pages the token lists: the named ones, its parents and
// trees, and the parents' children of its types.
func (a *apiCall) reachable() ([]PageRow, error) {
	s := a.token.scope
	ids := slices.Concat(s.PageIDs, s.ParentIDs, s.treeMembers)
	pages, err := a.c.store.pages(a, ids)
	if err != nil {
		return nil, err
	}
	for _, parent := range s.ParentIDs {
		children, err := a.c.store.children(a, parent)
		if err != nil {
			return nil, err
		}
		pages = append(pages, children...)
	}
	seen := map[int64]bool{}

	return slices.DeleteFunc(pages, func(p PageRow) bool {
		drop := seen[p.ID] || !s.lists(&p)
		seen[p.ID] = true

		return drop
	}), nil
}

// find is the page the route names, held to the token's scope: 404 when
// there is none, 403 out of reach.
func (a *apiCall) find(write bool) (*PageRow, *apiAnswer, error) {
	id, ok := a.pathID("page")
	if !ok {
		no := apiNoPage()

		return nil, &no, nil
	}
	p, err := a.c.store.page(a, id)
	if err != nil || p == nil {
		no := apiNoPage()

		return nil, &no, err
	}
	if (write && !a.token.scope.writes(p)) || (!write && !a.token.scope.reads(p)) {
		out := apiOutOfScope()

		return nil, &out, nil
	}

	return p, nil, nil
}

func (a *apiCall) show() (apiAnswer, error) {
	p, refused, err := a.find(false)
	if refused != nil || err != nil {
		return deref(refused), err
	}
	body, err := a.pageJSON(p)

	return apiJSON(200, body), err
}

func deref(a *apiAnswer) apiAnswer {
	if a == nil {
		return apiAnswer{}
	}

	return *a
}

// create is POST /pages: a draft article under a parent in reach whose type
// allows articles (a category, or a host type whose AllowedChildren name
// "article"). A parent that is missing or takes no article is a 422 on parent_id; a
// parent out of reach a 403.
func (a *apiCall) create() (apiAnswer, error) {
	fields := a.c.apiFieldsOf(a.s(), articleType)
	if denied := a.denied(fields); denied != nil {
		return *denied, nil
	}
	var errs apiErrors
	var parentID int64
	value, present := a.input["parent_id"]
	switch n, isInt := asInteger(value); {
	case isMissing(value, present):
		errs.add("parent_id", msgRequired("parent_id"))
	case !isInt:
		errs.add("parent_id", msgNotInteger("parent_id"))
	default:
		parentID = n
	}
	if parentID != 0 {
		if !a.token.scope.reachesParent(parentID) {
			return apiOutOfScope(), nil
		}
		parent, err := a.c.store.page(a, parentID)
		if err != nil {
			return apiAnswer{}, err
		}
		if parent == nil {
			errs.add("parent_id", fmt.Sprintf("Parent page [%d] is missing or trashed.", parentID))
		} else if allowed, _, _ := a.c.nesting(parent.Type); !slices.Contains(allowed, articleType) {
			errs.add("parent_id", fmt.Sprintf("Page type [%s] cannot contain a [%s] child.", parent.Type, articleType))
		}
	}
	pageRules{locales: a.locales, typeFields: fields, isCreate: true}.check(a.input, &errs)
	unknownKeys(a.input, createKeys, &errs)
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	if !a.token.scope.allowsChild(parentID, articleType) {
		return apiOutOfScope(), nil
	}
	// A new article takes its category's ChildSubtype and starter, as in the admin.
	sub, err := a.c.defaultSubtype(a, "", articleType, &parentID, "")
	if err != nil {
		return apiAnswer{}, err
	}
	w := newPageWrite(&PageRow{Type: articleType, Subtype: optionalString(sub), ParentID: &parentID, Status: "draft", IsIndexable: true})
	slugs := w.overlay(a.input, fields)
	if w.content, err = a.c.starterContent(a, articleType, &parentID); err != nil {
		return apiAnswer{}, err
	}
	if len(w.content) == 0 {
		w.content = a.c.templateContent(w.page)
	}
	id, err := a.c.store.insertPage(a, w, a.token.userID)
	if err == nil {
		err = a.c.writePageRefs(a, id)
	}
	if err == nil {
		err = a.c.recordRevision(a, id, "create", a.token.userID)
	}
	if err != nil {
		return apiAnswer{}, err
	}
	answer, err := a.saved(id, slugs, 201)
	if err == nil && answer.status == 201 {
		err = auditCreated(a, auditPage, id, "created", nil)
	}

	return answer, err
}

// saved writes the slugs of page id and answers with it.
func (a *apiCall) saved(id int64, slugs map[string]string, status int) (apiAnswer, error) {
	p, err := a.c.store.page(a, id)
	if err != nil || p == nil {
		return apiNoPage(), err
	}
	if err := (slugWriter{c: a.c, frontend: a.locales.active, def: a.locales.def}).sync(a, p, slugs); err != nil {
		return apiAnswer{}, err
	}
	body, err := a.pageJSON(p)

	return apiJSON(status, body), err
}

// update is PATCH /pages/{id}: only the keys sent are checked, and only they are written.
func (a *apiCall) update() (apiAnswer, error) {
	p, refused, err := a.find(true)
	if refused != nil || err != nil {
		return deref(refused), err
	}
	fields := a.c.apiFieldsOf(a.s(), p.Type)
	if denied := a.denied(fields); denied != nil {
		return *denied, nil
	}
	var errs apiErrors
	pageRules{locales: a.locales, typeFields: fields, isSystem: p.IsSystem}.check(a.input, &errs)
	unknownKeys(a.input, updateKeys, &errs)
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	w := newPageWrite(p)
	slugs := w.overlay(a.input, fields)
	values := w.values()
	var answer apiAnswer
	err = audited(a, auditPage, p.ID, statusEvent(p.Status, asString(values["status"])), nil, func() error {
		if err := a.c.store.updatePage(a, p.ID, values, a.token.userID); err != nil {
			return err
		}
		if err := a.c.writePageRefs(a, p.ID); err != nil {
			return err
		}
		if err := a.c.recordSave(a, p, a.token.userID); err != nil {
			return err
		}
		var err error
		answer, err = a.saved(p.ID, slugs, 200)

		return err
	})

	return answer, err
}

// publish is POST /pages/{id}/publish: now, or at published_at. Refuses a
// page already published and one missing a name in a locale the site shows.
func (a *apiCall) publish() (apiAnswer, error) {
	var at *time.Time
	if v, ok := a.input["published_at"]; ok && !isNullish(v) {
		text, _ := v.(string)
		parsed, ok := parseAPIDate(text, true)
		if !ok {
			var errs apiErrors
			errs.add("published_at", "The published at field must be a valid date.")

			return apiInvalid(&errs), nil
		}
		at = &parsed
	}
	p, refused, err := a.find(true)
	if refused != nil || err != nil {
		return deref(refused), err
	}
	if p.Status == "published" {
		return apiMessage(409, "The page is already published."), nil
	}
	var errs apiErrors
	names := p.Translations(requiredText)
	for _, locale := range a.locales.active {
		if name, _ := names[locale].(string); strings.TrimSpace(name) == "" {
			errs.add("translations."+locale+"."+requiredText,
				fmt.Sprintf(`The page has no name in "%s", which the site shows.`, locale))
		}
	}
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	// Without a date, a page keeps the stamp of an earlier publish; a first one is now.
	if at == nil {
		at = p.PublishedAt
	}
	if at == nil {
		n := now(a)
		at = &n
	}
	if p.UnpublishAt != nil && !p.UnpublishAt.After(*at) {
		errs.add("unpublish_at", "Unpublish date must be after the publish date.")
	}
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	values := db.Values{"status": "published", "published_at": *at}
	err = audited(a, auditPage, p.ID, "published", nil, func() error {
		return a.c.store.updatePage(a, p.ID, values, a.token.userID)
	})
	if err != nil {
		return apiAnswer{}, err
	}

	return a.saved(p.ID, nil, 200)
}

// destroy is DELETE /pages/{id}: drafts only; a published page is taken down in the admin.
func (a *apiCall) destroy() (apiAnswer, error) {
	p, refused, err := a.find(true)
	if refused != nil || err != nil {
		return deref(refused), err
	}
	switch {
	case p.Status == "published":
		return apiMessage(409, "Only a draft can be deleted through the API. Unpublish the page in the admin first."), nil
	case p.IsSystem:
		return apiMessage(409, "System pages cannot be deleted."), nil
	}
	children, err := a.c.store.children(a, p.ID)
	if err != nil {
		return apiAnswer{}, err
	}
	if len(children) > 0 {
		return apiMessage(409, "This page has child pages — move or delete them first."), nil
	}

	return apiAnswer{status: 204}, audited(a, auditPage, p.ID, "deleted", nil, func() error {
		return a.c.store.trashPage(a, p.ID, a.token.userID)
	})
}

// denied: a body key outside the token's field groups is a 403 listing the
// paths, before anything is checked or written. A token with no group
// writes every field.
func (a *apiCall) denied(fields apiTypeFields) *apiAnswer {
	scope := a.token.scope
	if len(scope.FieldGroups) == 0 {
		return nil
	}
	var paths []string
	deny := func(path string, g FieldGroup) {
		if !scope.allowsGroup(g) {
			paths = append(paths, path)
		}
	}
	seo := seoKeys()
	translations := asMap(a.input["translations"])
	for _, locale := range sortedKeys(translations) {
		texts := asMap(translations[locale])
		for _, key := range sortedKeys(texts) {
			path := "translations." + locale + "." + key
			if key == "seo" {
				for _, seoKey := range sortedKeys(asMap(texts[key])) {
					if slices.Contains(seo, seoKey) {
						deny(path+"."+seoKey, FieldsSeo)
					}
				}
			} else if g := fieldGroupOfText(key); g != "" {
				deny(path, g)
			}
		}
	}
	if _, ok := a.input["og_image"]; ok {
		deny("og_image", FieldsSeo)
	}
	if _, ok := a.input["image"]; ok {
		deny("image", FieldsMedia)
	}
	if value, ok := a.input["fields"]; ok {
		if m, isMap := value.(map[string]any); isMap {
			for _, key := range sortedKeys(m) {
				if _, known := fields.get(key); known {
					deny("fields."+key, FieldsType)
				}
			}
		} else {
			deny("fields", FieldsType)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	answer := apiJSON(403, Obj("message", "This token may not write these fields.", "fields", paths))

	return &answer
}

// pageWrite are the columns an API write lays the input over.
type pageWrite struct {
	page                              *PageRow
	name, heading, summary, body, seo map[string]any
	fields                            map[string]any
	image                             *string
	touched                           map[string]bool
	// content is a new page's blocks; nil starts it empty.
	content []any
}

func newPageWrite(p *PageRow) *pageWrite {
	return &pageWrite{
		page: p, name: p.Translations("name"), heading: p.Translations("heading"), summary: p.Translations("summary"),
		body: p.Translations("body"), seo: orEmptyMap(p.Seo()), fields: p.Fields(), image: p.Image,
		touched: map[string]bool{},
	}
}

// overlay lays the sent keys over the page; it returns the slugs the author
// chose, by locale.
func (w *pageWrite) overlay(input map[string]any, fields apiTypeFields) map[string]string {
	slugs := map[string]string{}
	translations := asMap(input["translations"])
	for _, locale := range sortedKeys(translations) {
		texts := asMap(translations[locale])
		for _, key := range sortedKeys(texts) {
			value := texts[key]
			switch key {
			case "slug":
				// A null or blank slug keeps the stored one.
				if s, ok := value.(string); ok && strings.TrimSpace(s) != "" {
					slugs[locale] = s
				}
			case "seo":
				for seoKey, text := range asMap(value) {
					entry := asMap(w.seo[seoKey])
					if entry == nil {
						entry = map[string]any{}
					}
					s, _ := text.(string)
					entry[locale] = s
					w.seo[seoKey] = entry
				}
				w.touched["seo"] = true
			case "body":
				var nodes any
				if s, ok := value.(string); ok && strings.TrimSpace(s) != "" {
					nodes = richtext.FromHTML(s)
				}
				w.set("body", locale, nodes)
			case "name", "heading", "summary":
				var text any
				if s, ok := value.(string); ok && s != "" {
					text = s
				}
				w.set(key, locale, text)
			}
		}
	}
	if v, ok := input["image"]; ok {
		w.image = nil
		if v != nil {
			s := idText(v)
			w.image = &s
		}
		w.touched["image"] = true
	}
	if v, ok := input["og_image"]; ok {
		w.seo["og_image"] = ""
		if v != nil {
			w.seo["og_image"] = idText(v)
		}
		w.touched["seo"] = true
	}
	if v, ok := input["fields"].(map[string]any); ok {
		w.fields = fields.overlay(w.fields, v)
		w.touched["fields"] = true
	}

	return slugs
}

// set sets one locale of a translatable column; nil removes the locale, as
// spatie/laravel-translatable does.
func (w *pageWrite) set(column, locale string, value any) {
	m := map[string]*map[string]any{"name": &w.name, "heading": &w.heading, "summary": &w.summary, "body": &w.body}[column]
	if *m == nil {
		*m = map[string]any{}
	}
	if value == nil {
		delete(*m, locale)
	} else {
		(*m)[locale] = value
	}
	w.touched[column] = true
}

// nullableJSON is a JSON column; null when the map is empty.
func nullableJSON(m map[string]any) any {
	if len(m) == 0 {
		return nil
	}

	return jsonColumn(m)
}

// values are the touched columns.
func (w *pageWrite) values() db.Values {
	out := db.Values{}
	columns := map[string]map[string]any{
		"name": w.name, "heading": w.heading, "summary": w.summary, "body": w.body, "seo": w.seo, "fields": w.fields,
	}
	for column, m := range columns {
		if w.touched[column] {
			out[column] = nullableJSON(m)
		}
	}
	if w.touched["image"] {
		out["image"] = w.image
	}

	return out
}

func (s store) insertPage(ctx context.Context, w *pageWrite, userID string) (int64, error) {
	at := now(ctx)
	values := w.values()
	base := db.Values{
		"type": w.page.Type, "subtype": w.page.Subtype, "parent_id": w.page.ParentID, "status": w.page.Status, "is_indexable": w.page.IsIndexable,
		"is_system": false, "sort_order": 0, "lock_version": 0, "content": "[]",
		"created_by": userKeyValue(userID), "updated_by": userKeyValue(userID), "created_at": at, "updated_at": at,
	}
	if w.content != nil {
		base["content"] = jsonColumn(w.content)
	}
	for k, v := range base {
		values[k] = v
	}

	id, err := db.Table(tablePages).InsertGetID(ctx, values)

	return id, s.bumped(ctx, err)
}

func (s store) updatePage(ctx context.Context, id int64, values db.Values, userID string) error {
	values["updated_by"] = userKeyValue(userID)
	values["updated_at"] = now(ctx)
	values["lock_version"] = db.Raw("lock_version + 1")
	_, err := db.Table(tablePages).WhereEq("id", id).Update(ctx, values)

	return s.bumped(ctx, err)
}

// trashPage soft-deletes a page, as the admin's delete does; its slugs go
// with it, so its paths 404 and are free again (PHP PageObserver::deleting).
func (s store) trashPage(ctx context.Context, id int64, userID string) error {
	at := now(ctx)
	if _, err := db.Table(tablePages).WhereEq("id", id).Update(ctx, db.Values{"deleted_at": at, "updated_at": at, "updated_by": userKeyValue(userID)}); err != nil {
		return err
	}
	_, err := db.Table(tableSlugs).WhereEq("page_id", id).Delete(ctx)

	return s.bumped(ctx, err)
}

// parseAPIDate is an RFC 3339 date-time, Y-m-d H:i:s (UTC) or, with
// dateOnly, Y-m-d (midnight UTC).
func parseAPIDate(text string, dateOnly bool) (time.Time, bool) {
	text = strings.TrimSpace(text)
	layouts := []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04"}
	if dateOnly {
		layouts = append(layouts, "2006-01-02")
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, text); err == nil {
			return t.UTC(), true
		}
	}

	return time.Time{}, false
}
