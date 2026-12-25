package cms

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"

	"github.com/DiVotek/tbtop-cms/go/cms/richtext"
)

/* The pages routes' work: list and read pages, create and change them,
publish, unpublish and delete. Every write is followed by the slug writer. */

const (
	apiPerPage = 50
	// articleType is what POST pages creates without a type; categoryType is
	// the built-in section type.
	articleType  = "article"
	categoryType = "category"
)

func apiNoPage() apiAnswer { return apiMessage(404, "No such page.") }

// s builds in the panel's default UI locale: a token request has no admin
// user's language.
func (a *apiCall) s() *admin.S { return a.gate().s() }

func (a *apiCall) pageJSON(t blockTarget) (*Object, error) {
	slugs, err := a.c.store.slugs(a, []int64{t.live.ID})
	if err != nil {
		return nil, err
	}
	body, err := a.c.apiPage(a, t, slugs, a.c.apiFieldsFor(a.s(), t.page.Type, t.page.subtype()), a.locales, now(a))
	if err == nil {
		a.markDraft(body, t)
	}

	return body, err
}

// markDraft says in a page's answer whether it has edits not published yet,
// on a site that keeps drafts.
func (a *apiCall) markDraft(body *Object, t blockTarget) {
	if a.c.cfg.Drafts && !a.host {
		var at any
		if t.draft != nil {
			at = isoTime(t.draft.PublishAt)
		}
		body.Set("draft", t.draft != nil).Set("publish_at", at)
	}
}

func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}

	return list
}

// token is GET /token: the token's name and access.
func (a *apiCall) tokenInfo() (apiAnswer, error) {
	return apiJSON(200, Obj("name", a.token.row.Name, "access", string(a.token.access))), nil
}

// locales is GET /locales: the default locale and the ones the site shows.
func (a *apiCall) localeList() (apiAnswer, error) {
	return apiJSON(200, Obj("default", a.locales.def, "active", orEmpty(a.locales.active))), nil
}

// typeFields is GET /types/{type}/fields, for the types the token may create.
func (a *apiCall) typeFields() (apiAnswer, error) {
	key := a.param("type")
	if _, ok := a.c.pageTypes[key]; !ok {
		return apiMessage(404, "No such page type."), nil
	}

	entry := a.c.pageTypes[key]

	return apiJSON(200, describeFields(a.c.apiFieldsFor(a.s(), entry.base(), key), a.translate())), nil
}

// createSubtype is the type and subtype a POST makes: type may name a
// subtype itself (type "case" is an article with subtype case), or the body
// sends subtype, which must be one of the type's; none leaves the default.
func (a *apiCall) createSubtype(typ string, errs *apiErrors) (string, string) {
	sub := ""
	if e, ok := a.c.pageTypes[typ]; ok && e.isSubtype() {
		typ, sub = e.base(), typ
	}
	value, present := a.input["subtype"]
	if !present || value == nil {
		return typ, sub
	}
	text, ok := value.(string)
	if !ok {
		errs.add("subtype", msgNotString("subtype"))

		return typ, sub
	}
	if sub != "" && text != sub {
		errs.add("subtype", fmt.Sprintf("type [%s] is already the subtype; leave subtype out or send it the same.", sub))

		return typ, sub
	}
	picked, refusal := a.c.subtypeValue(a.translate(), nil, map[string]any{"subtype": text}, typ)
	if refusal != "" || (picked == nil && text != "") {
		if refusal == "" {
			refusal = fmt.Sprintf("Page type [%s] has no subtype [%s].", typ, text)
		}
		errs.add("subtype", refusal)

		return typ, sub
	}

	return typ, text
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

// stringFilter is the string filter key, false when absent or not a
// string (into errs).
func stringFilter(input map[string]any, key string, errs *apiErrors) (string, bool) {
	value, ok := input[key]
	if !ok {
		return "", false
	}
	text, isString := value.(string)
	if !isString {
		errs.add(key, msgNotString(key))
	}

	return text, isString
}

// dateFilter is the date (or date-time) filter key, false when absent or
// not a date (into errs).
func dateFilter(input map[string]any, key string, errs *apiErrors) (time.Time, bool) {
	value, ok := input[key]
	if !ok {
		return time.Time{}, false
	}
	text, _ := value.(string)
	at, ok := parseAPIDate(text, true)
	if !ok {
		errs.add(key, msgNotDate(key))
	}

	return at, ok
}

// pageValuesIn imports the media and resolves the page refs a page write
// sends, once its input passed every other check.
func (a *apiCall) pageValuesIn(fields apiTypeFields, errs *apiErrors) error {
	if !errs.empty() {
		return nil
	}
	if err := a.importPageMedia(fields, errs); err != nil {
		return err
	}

	return a.resolvePageRefs(fields, errs)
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

// index is GET /pages: every page, by sort_order then id, 50 a page.
// parent_id, type and status filter; updated_since keeps pages changed at or
// after a date; q matches the name or heading in any locale, any case.
func (a *apiCall) index() (apiAnswer, error) {
	var errs apiErrors
	q := db.Table(tablePages).WhereNull("deleted_at")
	if v, ok := a.input["parent_id"]; ok {
		if n, ok := asInteger(v); ok {
			q = q.WhereEq("parent_id", n)
		} else {
			errs.add("parent_id", msgNotInteger("parent_id"))
		}
	}
	per := perPage(a.input, &errs)
	if text, ok := stringFilter(a.input, "type", &errs); ok {
		q = q.WhereEq("type", text)
	}
	if status, ok := a.input["status"]; ok {
		if status != "draft" && status != "published" {
			errs.add("status", msgInvalid("status"))
		} else {
			q = q.WhereEq("status", status)
		}
	}
	if text, ok := stringFilter(a.input, "external_id", &errs); ok {
		q = q.WhereEq("external_id", text)
	}
	if at, ok := dateFilter(a.input, "updated_since", &errs); ok {
		q = q.Where("updated_at", ">=", at)
	}
	if v, ok := a.input["q"]; ok {
		text, isString := v.(string)
		switch text = strings.TrimSpace(text); {
		case !isString:
			errs.add("q", msgNotString("q"))
		case text != "":
			pattern := "%" + text + "%"
			q = q.WhereGroup(func(g *db.Query) *db.Query {
				for _, locale := range a.locales.writable {
					g = g.OrWhereLike("name->"+locale, pattern, false).OrWhereLike("heading->"+locale, pattern, false)
				}

				return g
			})
		}
	}
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	total, err := q.Count(a)
	if err != nil {
		return apiAnswer{}, err
	}
	page := pageNumber(a.input)
	window, err := q.OrderBy("sort_order").OrderBy("id").ForPage(int(page), int(per)).Get[PageRow](a)
	if err != nil {
		return apiAnswer{}, err
	}
	ids := make([]int64, len(window))
	for i, p := range window {
		ids[i] = p.ID
	}
	slugs, err := a.c.store.slugs(a, ids)
	if err != nil {
		return apiAnswer{}, err
	}
	targets, err := a.targets(window)
	if err != nil {
		return apiAnswer{}, err
	}
	fields := map[string]apiTypeFields{}
	data := []any{}
	for _, t := range targets {
		p := t.page
		shape := p.Type + "/" + p.subtype()
		if _, ok := fields[shape]; !ok {
			fields[shape] = a.c.apiFieldsFor(a.s(), p.Type, p.subtype())
		}
		row, err := a.c.apiPage(a, t, slugs, fields[shape], a.locales, now(a))
		if err != nil {
			return apiAnswer{}, err
		}
		a.markDraft(row, t)
		data = append(data, row)
	}

	return apiJSON(200, Obj("data", data, "meta", pageMeta(page, per, int64(total)))), nil
}

// find is the page the route names: 404 when there is none.
func (a *apiCall) find() (*PageRow, *apiAnswer, error) {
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

	return p, nil, nil
}

func (a *apiCall) show() (apiAnswer, error) {
	t, refused, err := a.openRead()
	if refused != nil || err != nil {
		return deref(refused), err
	}

	return a.targetAnswer(200, t)
}

func deref(a *apiAnswer) apiAnswer {
	if a == nil {
		return apiAnswer{}
	}

	return *a
}

// create is POST /pages: a draft page of type (article when left out). A
// parent_id must name a page whose type takes that type; a type that requires
// a parent needs one. Source-backed types are refused: their pages come from
// the host. The new page takes its parent's ChildSubtype and starter, as in
// the admin.
func (a *apiCall) create() (apiAnswer, error) {
	if answer, done, err := a.createdBefore(); done || err != nil {
		return answer, err
	}
	var errs apiErrors
	typ := articleType
	if v, ok := a.input["type"]; ok && !isNullish(v) {
		if text, isString := v.(string); isString {
			typ = text
		} else {
			errs.add("type", msgNotString("type"))
		}
	}
	if _, ok := a.c.pageTypes[typ]; !ok && errs.empty() {
		errs.add("type", fmt.Sprintf("Page type [%s] is not registered.", typ))
	} else if msg := a.c.sourceTypeRefusal(a.translate(), typ); msg != "" {
		errs.add("type", msg)
	}
	typ, sub := a.createSubtype(typ, &errs)
	var parentID *int64
	value, present := a.input["parent_id"]
	_, requiresParent, _ := a.c.nesting(typ)
	switch n, isInt := asInteger(value); {
	case isMissing(value, present):
		if requiresParent {
			errs.add("parent_id", msgRequired("parent_id"))
		}
	case !isInt:
		errs.add("parent_id", msgNotInteger("parent_id"))
	default:
		parentID = &n
	}
	if parentID != nil && errs.empty() {
		if msg, err := a.parentRefusal(*parentID, typ); err != nil || msg != "" {
			if err != nil {
				return apiAnswer{}, err
			}
			errs.add("parent_id", msg)
		}
	}
	fields := a.c.apiFieldsFor(a.s(), typ, sub)
	rules := pageRules{locales: a.locales, typeFields: fields, isCreate: true}
	rules.check(a.input, &errs)
	unknownKeys(a.input, createKeys, &errs)
	seo := map[string]any{}
	if sent, ok := a.input["schema"]; ok {
		fresh := &PageRow{Type: typ, Subtype: optionalString(sub)}
		a.c.schemaInput(a.s(), a.c.schemaKeysOf(fresh), a.c.pageSchema(fresh).Key(), seo, sent, rules, &errs)
	}
	if err := a.pageValuesIn(fields, &errs); err != nil {
		return apiAnswer{}, err
	}
	var blocks []any
	if _, sent := a.input["blocks"]; sent && errs.empty() {
		var err error
		if blocks, err = a.blocksFrom(nil, a.input, &errs); err != nil {
			return apiAnswer{}, err
		}
	}
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	var err error
	if sub == "" {
		if sub, err = a.c.defaultSubtype(a, "", typ, parentID, ""); err != nil {
			return apiAnswer{}, err
		}
	}
	w := newPageWrite(&PageRow{Type: typ, Subtype: optionalString(sub), ParentID: parentID, Status: "draft", IsIndexable: true})
	if a.scheduleIn(w.page, w, &errs); !errs.empty() {
		return apiInvalid(&errs), nil
	}
	if len(seo) > 0 {
		w.seo, w.touched["seo"] = seo, true
	}
	slugs := w.overlay(a.input, fields)
	if w.content, err = a.c.starterContent(a, typ, parentID); err != nil {
		return apiAnswer{}, err
	}
	if len(w.content) == 0 {
		w.content = a.c.templateContent(w.page)
	}
	if blocks != nil {
		w.content = blocks // the blocks sent replace the starter's
	}

	return a.atomically(func(a *apiCall) (apiAnswer, error) {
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
		answer, err := a.saved(nil, id, slugs, 201)
		if err == nil && answer.status == 201 {
			err = auditCreated(a, auditPage, id, "created", nil)
		}

		return answer, err
	})
}

// atomically runs work on a call whose writes are one transaction: an error
// takes them all back.
func (a *apiCall) atomically(work func(*apiCall) (apiAnswer, error)) (apiAnswer, error) {
	return db.TransactionValue(a, func(ctx context.Context) (apiAnswer, error) {
		in := *a
		in.Context = ctx

		return work(&in)
	})
}

// createdBefore answers a POST whose external_id a page already holds: that
// page (200), so a client that resends after a lost answer makes no second
// page; 409 when the page is in the trash.
func (a *apiCall) createdBefore() (apiAnswer, bool, error) {
	text, ok := a.input["external_id"].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return apiAnswer{}, false, nil
	}
	held, err := firstRow[PageRow](a, db.Table(tablePages).Select(pageColumns...).WhereEq("external_id", text))
	if err != nil || held == nil {
		return apiAnswer{}, false, err
	}
	if held.DeletedAt != nil {
		return apiMessage(409, fmt.Sprintf("Page %d in the trash holds this external_id: restore it in the admin, or send another id.", held.ID)), true, nil
	}
	answer, err := a.pageAnswer(200, held)

	return answer, true, err
}

// parentRefusal is why a new page of typ may not sit under parentID ("" when
// it may): a missing parent, a parent type that does not take typ, or the
// admin's depth rule.
func (a *apiCall) parentRefusal(parentID int64, typ string) (string, error) {
	parent, err := a.c.store.page(a, parentID)
	if err != nil {
		return "", err
	}
	if parent == nil {
		return fmt.Sprintf("Parent page [%d] is missing or trashed.", parentID), nil
	}
	if allowed, _, _ := a.c.nesting(parent.Type); !slices.Contains(allowed, typ) {
		return fmt.Sprintf("Page type [%s] cannot contain a [%s] child.", parent.Type, typ), nil
	}

	return a.c.checkPlacement(a, a.translate(), placement{typ: typ, parentID: &parentID})
}

// translate looks the cms's strings up in the panel's default UI locale.
func (a *apiCall) translate() translate { return a.gate().translate() }

// saved writes the slugs of page id and answers with it.
func (a *apiCall) saved(before *PageRow, id int64, slugs map[string]string, status int) (apiAnswer, error) {
	p, err := a.c.store.page(a, id)
	if err != nil || p == nil {
		return apiNoPage(), err
	}
	if err := (slugWriter{c: a.c, frontend: a.locales.active, def: a.locales.def}).sync(a, before, p, slugs); err != nil {
		return apiAnswer{}, err
	}

	return a.pageAnswer(status, p)
}

// update is PATCH /pages/{id}: only the keys sent are checked, and only they
// are written. subtype, parent_id and is_indexable move the page (see place).
func (a *apiCall) update() (apiAnswer, error) {
	t, refused, err := a.open()
	if refused != nil || err != nil {
		return deref(refused), err
	}
	p := t.page
	refusal, expected := a.guard(p)
	if refusal != nil {
		return *refusal, nil
	}
	var errs apiErrors
	publish := a.takePublish(t, &errs)
	place, err := a.place(p, &errs)
	if err != nil {
		return apiAnswer{}, err
	}
	fields := a.c.apiFieldsFor(a.s(), place.typ, derefString(place.subtype))
	rules := pageRules{locales: a.locales, typeFields: fields, noSlug: p.IsHome() || p.isErrorPage()}
	rules.check(a.input, &errs)
	unknownKeys(a.input, updateKeys, &errs)
	w := newPageWrite(p)
	if sent, ok := a.input["schema"]; ok {
		moved := *p
		moved.Type, moved.Subtype = place.typ, place.subtype
		a.c.schemaInput(a.s(), a.c.schemaKeysOf(&moved), a.c.pageSchema(&moved).Key(), w.seo, sent, rules, &errs)
		w.touched["seo"] = true
	}
	if err := a.externalIDTaken(p.ID, &errs); err != nil {
		return apiAnswer{}, err
	}
	if err := a.pageValuesIn(fields, &errs); err != nil {
		return apiAnswer{}, err
	}
	a.scheduleIn(p, w, &errs)
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	slugs := w.overlay(a.input, fields)
	values := w.values()
	place.write(values)

	return a.writeTarget(t, values, expected, slugs, publish)
}

// importPageMedia imports every {url, alt, name} the input gives a media
// value: image, og_image and the type's media fields.
func (a *apiCall) importPageMedia(fields apiTypeFields, errs *apiErrors) error {
	for _, key := range []string{"image", "og_image"} {
		if v, ok := a.input[key]; ok {
			next, err := a.importOne(key, v, errs)
			if err != nil {
				return err
			}
			a.input[key] = next
		}
	}
	if values, ok := a.input["fields"].(map[string]any); ok {
		return a.importURLs(fields, values, "fields", errs)
	}

	return nil
}

// externalIDTaken: the input's external_id is held by a page other than id.
func (a *apiCall) externalIDTaken(id int64, errs *apiErrors) error {
	text, ok := a.input["external_id"].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return nil
	}
	n, err := db.Table(tablePages).WhereEq("external_id", text).Where("id", "!=", id).Count(a)
	if err == nil && n > 0 {
		errs.add("external_id", "The external id has already been taken.")
	}

	return err
}

// publish is POST /pages/{id}/publish: now, or at published_at. Refuses a
// page already published (with no draft over it) and one missing a name in a
// locale the site shows. A draft goes to the site with it, unless something
// keeps it off (publishGate.problems); publish_at sets when it does so by itself.
func (a *apiCall) publish() (apiAnswer, error) {
	var at *time.Time
	if v, ok := a.input["published_at"]; ok && !isNullish(v) {
		text, _ := v.(string)
		parsed, ok := parseAPIDate(text, true)
		if !ok {
			var errs apiErrors
			errs.add("published_at", msgNotDate("published_at"))

			return apiInvalid(&errs), nil
		}
		at = &parsed
	}
	t, refused, err := a.open()
	if refused != nil || err != nil {
		return deref(refused), err
	}
	if _, sent := a.input["publish_at"]; sent {
		return a.schedule(t)
	}
	p := t.page
	if p.Status == "published" && t.draft == nil {
		return apiMessage(409, "The page is already published."), nil
	}
	refusal, expected := a.guard(p)
	if refusal != nil {
		return *refusal, nil
	}
	var errs apiErrors
	problems := a.gate().names(p)
	if t.draft != nil {
		if problems, err = a.gate().problems(goingLive{draft: a.unlessOverwrite(t.draft), live: t.live, next: p, at: now(a)}); err != nil {
			return apiAnswer{}, err
		}
	}
	a.refuseProblems(problems, &errs)
	if p.Status == "published" && at != nil {
		errs.add("published_at", "The page is already published: PATCH it to change its publish date.")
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
	if t.draft != nil {
		return a.publishDraft(t, values, expected, nil)
	}

	return a.switchStatus(p, "published", values, expected)
}

// switchStatus writes a publish or unpublish at version expected.
func (a *apiCall) switchStatus(p *PageRow, status string, values db.Values, expected int64) (apiAnswer, error) {
	values["status"] = status
	err := a.c.moveStatus(a, p, status, func(ctx context.Context) error {
		written, err := a.c.store.updatePageIf(ctx, p.ID, values, a.token.userID, expected)
		if err == nil && !written {
			err = errAPIStale
		}

		return err
	})
	if errors.Is(err, errAPIStale) {
		return a.staleNow(p.ID)
	}
	if err != nil {
		return apiAnswer{}, err
	}

	return a.saved(p, p.ID, nil, 200)
}

// unpublish is POST /pages/{id}/unpublish: the page goes back to draft and
// keeps its publish date, so a later publish without one keeps it too.
// Refuses a draft and a system page.
func (a *apiCall) unpublish() (apiAnswer, error) {
	p, refused, err := a.find()
	if refused != nil || err != nil {
		return deref(refused), err
	}
	switch {
	case p.Status != "published":
		return apiMessage(409, "The page is not published."), nil
	case p.IsSystem:
		return apiMessage(409, "System pages cannot be unpublished."), nil
	}
	refusal, expected := a.guard(p)
	if refusal != nil {
		return *refusal, nil
	}

	return a.switchStatus(p, "draft", db.Values{}, expected)
}

// destroy is DELETE /pages/{id}: drafts only; a published page is taken down in the admin.
func (a *apiCall) destroy() (apiAnswer, error) {
	p, refused, err := a.find()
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
	if refusal, _ := a.guard(p); refusal != nil {
		return *refusal, nil
	}

	return apiAnswer{status: 204}, audited(a, auditPage, p.ID, "deleted", nil, func() error {
		return a.c.store.trashPage(a, p.ID, a.token.userID)
	})
}

// restore is POST /pages/{id}/restore: a page in the trash comes back as it
// was (a draft), refused while its parent is still in the trash.
func (a *apiCall) restore() (apiAnswer, error) {
	id, ok := a.pathID("page")
	if !ok {
		return apiNoPage(), nil
	}
	p, err := a.c.store.trashedPage(a, id)
	if err != nil {
		return apiAnswer{}, err
	}
	if p == nil {
		return apiMessage(404, "No page with this id is in the trash."), nil
	}
	refusal, err := a.c.restorePage(a, a.translate(), p)
	if err != nil {
		return apiAnswer{}, err
	}
	if refusal != "" {
		return apiMessage(409, refusal), nil
	}
	back, err := a.c.store.page(a, p.ID)
	if err != nil || back == nil {
		return apiNoPage(), err
	}

	return a.pageAnswer(200, back)
}

// pageWrite are the columns an API write lays the input over.
type pageWrite struct {
	page                              *PageRow
	name, heading, summary, body, seo map[string]any
	fields                            map[string]any
	image                             *string
	externalID                        *string
	// schedule is published_at and unpublish_at as sent (nil clears one).
	schedule db.Values
	touched  map[string]bool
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
	if v, ok := input["external_id"]; ok {
		w.externalID = nil
		if text, isString := v.(string); isString {
			w.externalID = &text
		}
		w.touched["external_id"] = true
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
	if w.touched["external_id"] {
		out["external_id"] = w.externalID
	}
	for k, v := range w.schedule {
		out[k] = v
	}

	return out
}

// scheduleIn reads published_at and unpublish_at from the input into w: a
// date or date-time, null to clear. As in the editor, the unpublish time must
// come after the publish time the page ends up with.
func (a *apiCall) scheduleIn(p *PageRow, w *pageWrite, errs *apiErrors) {
	published, unpublish := p.PublishedAt, p.UnpublishAt
	read := func(key string, at **time.Time) {
		v, ok := a.input[key]
		if !ok {
			return
		}
		if w.schedule == nil {
			w.schedule = db.Values{}
		}
		if isNullish(v) {
			*at, w.schedule[key] = nil, nil

			return
		}
		text, _ := v.(string)
		parsed, ok := parseAPIDate(text, true)
		if !ok {
			errs.add(key, msgNotDate(key))

			return
		}
		*at, w.schedule[key] = &parsed, parsed
	}
	read("published_at", &published)
	read("unpublish_at", &unpublish)
	if w.schedule != nil && published != nil && unpublish != nil && !unpublish.After(*published) {
		errs.add("unpublish_at", "Unpublish date must be after the publish date.")
	}
}

func (s store) insertPage(ctx context.Context, w *pageWrite, userID string) (int64, error) {
	// After its siblings, as the editor's create and a duplicate place it.
	sort, err := s.nextSortOrder(ctx, w.page.ParentID)
	if err != nil {
		return 0, err
	}
	at := now(ctx)
	values := w.values()
	base := db.Values{
		"type": w.page.Type, "subtype": w.page.Subtype, "parent_id": w.page.ParentID, "status": w.page.Status, "is_indexable": w.page.IsIndexable,
		"is_system": false, "sort_order": sort, "lock_version": 0, "content": "[]",
		"created_by": userKeyValue(userID), "updated_by": userKeyValue(userID), "created_at": at, "updated_at": at,
	}
	if w.content != nil {
		base["content"] = jsonColumn(w.content)
	}
	for k, v := range base {
		values[k] = v
	}

	id, err := s.createPage(ctx, values)

	return id, s.bumped(ctx, err)
}

func (s store) updatePage(ctx context.Context, id int64, values db.Values, userID string) error {
	_, err := s.updatePageIf(ctx, id, values, userID, -1)

	return err
}

// updatePageIf writes values to page id when it is still at version
// expected (-1 for any); false when it moved on.
func (s store) updatePageIf(ctx context.Context, id int64, values db.Values, userID string, expected int64) (bool, error) {
	values["updated_by"] = userKeyValue(userID)
	values["updated_at"] = now(ctx)
	values["lock_version"] = db.Raw("lock_version + 1")
	written, err := s.updatePageAt(ctx, id, values, expected)

	return written, s.bumped(ctx, err)
}

// trashPage soft-deletes a page, as the admin's delete does. Its slugs stay:
// its paths 404 (the page is not live) but no other page takes them, and a
// restore brings the same URLs back. Only a force delete frees them.
func (s store) trashPage(ctx context.Context, id int64, userID string) error {
	at := now(ctx)
	_, err := s.updatePageRow(ctx, id, db.Values{"deleted_at": at, "updated_at": at, "updated_by": userKeyValue(userID)})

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
