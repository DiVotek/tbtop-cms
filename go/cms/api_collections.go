package cms

import (
	"maps"
	"net/http"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* Collection entries in the API (phones, emails, social links, the host's
own collections): list, create, change, delete and restore, through the entry form's
own fields and rules, as the panel's entry editor saves them. A change names
only the fields it changes and is checked against the entry's lock_version
(If-Match), like a page. */

// entryForm is the collection's entry form (status included, for its
// rules) and its fields under data.
func (a *apiCall) entryForm(col Collection) ([]admin.Node, apiTypeFields, error) {
	s := a.s()
	ec, err := a.c.editorContext(s.Ctx())
	if err != nil {
		return nil, nil, err
	}
	nodes := a.c.entryFields(s, s.Ctx(), col, ec)

	// status is the entry's own column, sent beside data.
	fs := formAPIFields(s.Ctx(), nodes, func(name string) bool { return name != "status" }, nil)

	return nodes, fs, nil
}

// collection is the collection the route names, or a 404 naming the keys.
func (a *apiCall) collection() (Collection, *apiAnswer) {
	key := a.param("collection")
	if col, ok := a.c.collections[key]; ok {
		return col, nil
	}
	answer := apiMessage(404, "No collection ["+key+"]; there are: "+strings.Join(a.c.collectionKeys, ", ")+".")

	return nil, &answer
}

// collectionBriefs are describe's collections: key, label, entry fields.
func (a *apiCall) collectionBriefs() ([]any, error) {
	out := []any{}
	for _, key := range a.c.collectionKeys {
		col := a.c.collections[key]
		_, fs, err := a.entryForm(col)
		if err != nil {
			return nil, err
		}
		out = append(out, Obj("key", key, "label", collectionLabel(a.adminCtx(), col, false), "fields", briefFields(fs, "")))
	}

	return out, nil
}

func entryJSON(e EntryRow, fs apiTypeFields) *Object {
	return Obj("id", e.ID, "status", e.Status, "lock_version", e.LockVersion, "title", e.Title, "data", fs.present(e.Data()),
		"created_at", isoTime(e.CreatedAt), "updated_at", isoTime(e.UpdatedAt))
}

// entries is GET collections/{collection}/entries: the entries, drafts
// too, in the editor's order, 50 a page (page, per_page); status filters,
// updated_since keeps the entries changed at or after a date, as for pages.
func (a *apiCall) entries() (apiAnswer, error) {
	col, missing := a.collection()
	if missing != nil {
		return *missing, nil
	}
	var errs apiErrors
	q := entriesQuery(col.Key())
	per := perPage(a.input, &errs)
	if text, ok := stringFilter(a.input, "status", &errs); ok {
		q = q.WhereEq("status", text)
	}
	if at, ok := dateFilter(a.input, "updated_since", &errs); ok {
		q = q.Where("updated_at", ">=", at)
	}
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	_, fs, err := a.entryForm(col)
	if err != nil {
		return apiAnswer{}, err
	}
	total, err := q.Count(a)
	if err != nil {
		return apiAnswer{}, err
	}
	page := pageNumber(a.input)
	rows, err := q.Offset(int((page - 1) * per)).Limit(int(per)).Get[EntryRow](a)
	if err != nil {
		return apiAnswer{}, err
	}
	data := make([]any, len(rows))
	for i, e := range rows {
		data[i] = entryJSON(e, fs)
	}

	return apiJSON(200, Obj("key", col.Key(), "fields", briefFields(fs, ""), "data", data, "meta", pageMeta(page, per, int64(total)))), nil
}

// entryInput is the {data, status} sent, laid over stored and checked by
// the entry form's rules: the entry's data and status, or 422.
func (a *apiCall) entryInput(col Collection, stored map[string]any, status string) (map[string]any, string, *apiAnswer, error) {
	nodes, fs, err := a.entryForm(col)
	if err != nil {
		return nil, "", nil, err
	}
	errs := &apiErrors{}
	unknownKeys(a.input, []string{"data", "status"}, errs)
	sent := map[string]any{}
	if raw, ok := a.input["data"]; ok && !isNullish(raw) {
		if !fitsArrayOf(errs, "data", raw, fs.keys()) {
			return nil, "", ptr(apiInvalid(errs)), nil
		}
		if sent, err = a.formValues(fs, raw.(map[string]any), "data", errs); err != nil {
			return nil, "", nil, err
		}
	}
	if s, ok := a.input["status"]; ok {
		status, _ = s.(string)
	}
	if !errs.empty() {
		return nil, "", ptr(apiInvalid(errs)), nil
	}
	record := map[string]any{"status": status}
	maps.Copy(record, stored)
	maps.Copy(record, sent)
	record["status"] = status
	errs = &apiErrors{}
	if err := a.checkForm(nodeList(nodes), record, "data", errs); err != nil || !errs.empty() {
		return nil, "", ptr(apiInvalid(errs)), err
	}

	return entryData(col, record, nil), entryStatus(record), nil, nil
}

// createEntry is POST collections/{collection}/entries: {data, status
// (default published)}.
func (a *apiCall) createEntry() (apiAnswer, error) {
	col, missing := a.collection()
	if missing != nil {
		return *missing, nil
	}
	data, status, refused, err := a.entryInput(col, nil, EntryPublished)
	if refused != nil || err != nil {
		return deref(refused), err
	}
	id, err := a.c.store.insertEntry(a, col.Key(), entryTitle(col, data, a.locales.def, a.locales.def), status, data)
	if err != nil {
		return apiAnswer{}, err
	}

	return a.entryAnswer(col, id, http.StatusCreated)
}

// heldEntry is the entry the route names, in the route's collection.
func (a *apiCall) heldEntry(col Collection) (*EntryRow, *apiAnswer, error) {
	id, ok := a.pathID("entry")
	if !ok {
		return nil, ptr(apiMessage(404, "No such entry.")), nil
	}
	e, err := a.c.store.entry(a, id)
	if err != nil || e == nil || e.Collection != col.Key() {
		return nil, ptr(apiMessage(404, "No such entry.")), err
	}

	return e, nil, nil
}

// updateEntry is PATCH collections/{collection}/entries/{entry}: only the
// fields sent change.
func (a *apiCall) updateEntry() (apiAnswer, error) {
	col, missing := a.collection()
	if missing != nil {
		return *missing, nil
	}
	e, refused, err := a.heldEntry(col)
	if refused != nil || err != nil {
		return deref(refused), err
	}
	want, ok := a.ifMatch()
	if !ok {
		return apiMessage(400, "The If-Match header must be the ETag of the entry."), nil
	}
	if want >= 0 && want != e.LockVersion {
		return staleAnswer(e.LockVersion), nil
	}
	data, status, refused, err := a.entryInput(col, e.Data(), e.Status)
	if refused != nil || err != nil {
		return deref(refused), err
	}
	saved, err := a.c.store.updateEntry(a, e.ID, e.LockVersion, entryTitle(col, data, a.locales.def, a.locales.def), status, data)
	if err != nil {
		return apiAnswer{}, err
	}
	if !saved {
		return staleAnswer(e.LockVersion + 1), nil
	}

	return a.entryAnswer(col, e.ID, http.StatusOK)
}

// deleteEntry is DELETE collections/{collection}/entries/{entry}: the entry
// goes to the trash; pages and blocks that picked it simply stop showing it.
func (a *apiCall) deleteEntry() (apiAnswer, error) {
	col, missing := a.collection()
	if missing != nil {
		return *missing, nil
	}
	e, refused, err := a.heldEntry(col)
	if refused != nil || err != nil {
		return deref(refused), err
	}
	if _, err := a.c.store.trashEntry(a, col.Key(), e.ID); err != nil {
		return apiAnswer{}, err
	}

	return apiAnswer{status: http.StatusNoContent}, nil
}

// restoreEntry is POST collections/{collection}/entries/{entry}/restore: an
// entry in the trash comes back as it was, a published one on the site.
func (a *apiCall) restoreEntry() (apiAnswer, error) {
	col, missing := a.collection()
	if missing != nil {
		return *missing, nil
	}
	id, ok := a.pathID("entry")
	if !ok {
		return apiMessage(404, "No such entry."), nil
	}
	restored, err := a.c.store.restoreEntry(a, col.Key(), id)
	if err != nil {
		return apiAnswer{}, err
	}
	if !restored {
		return apiMessage(404, "No entry with this id is in the trash of ["+col.Key()+"]."), nil
	}

	return a.entryAnswer(col, id, http.StatusOK)
}

func (a *apiCall) entryAnswer(col Collection, id int64, status int) (apiAnswer, error) {
	e, err := a.c.store.entry(a, id)
	if err != nil || e == nil {
		return apiMessage(404, "No such entry."), err
	}
	_, fs, err := a.entryForm(col)
	if err != nil {
		return apiAnswer{}, err
	}
	answer := apiJSON(status, entryJSON(*e, fs))
	answer.etag = pageETag(e.LockVersion)

	return answer, nil
}

// saveEntry is the MCP write: create without entry, else change it.
func (a *apiCall) saveEntry() (apiAnswer, error) {
	if a.param("entry") == "" {
		return a.createEntry()
	}

	return a.updateEntry()
}

func ptr[T any](v T) *T { return &v }
