package cms

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"
)

/* The site's 404 log and redirects through the API: GET not-found, POST
not-found/{id}/ignore|unignore, GET redirects, POST redirects, DELETE
redirects/{id}. */

// NotFoundRow is a tbtop_not_found_hits row: a missed path and how often it was hit.
type NotFoundRow struct {
	ID            int64     `db:"id"`
	Locale        string    `db:"locale"`
	Path          string    `db:"path"`
	Hits          int64     `db:"hits"`
	LastReferer   *string   `db:"last_referer"`
	LastUserAgent *string   `db:"last_user_agent"`
	FirstSeenAt   time.Time `db:"first_seen_at"`
	LastSeenAt    time.Time `db:"last_seen_at"`
	IsIgnored     bool      `db:"is_ignored"`
}

var notFoundColumns = []string{
	"id", "locale", "path", "hits", "last_referer", "last_user_agent", "first_seen_at", "last_seen_at", "is_ignored",
}

// hasRedirect is the SQL test for a redirect from the hit's path, in its
// locale or any.
const hasRedirect = "exists (select 1 from " + tableRedirects + " r where r.from_path = " + tableNotFound +
	".path and (r.locale is null or r.locale = " + tableNotFound + ".locale))"

func (a *apiCall) hitJSON(hit NotFoundRow) (*Object, error) {
	redirect, err := a.hasRedirect(hit)
	if err != nil {
		return nil, err
	}

	return Obj(
		"id", hit.ID, "locale", hit.Locale, "path", hit.Path, "hits", hit.Hits,
		"last_referer", hit.LastReferer, "last_user_agent", hit.LastUserAgent,
		"first_seen_at", isoTime(&hit.FirstSeenAt), "last_seen_at", isoTime(&hit.LastSeenAt),
		"is_ignored", hit.IsIgnored, "has_redirect", redirect,
	), nil
}

func (a *apiCall) hasRedirect(hit NotFoundRow) (bool, error) {
	n, err := db.Table(tableRedirects).WhereEq("from_path", hit.Path).WhereGroup(func(q *db.Query) *db.Query {
		return q.WhereNull("locale").OrWhereEq("locale", hit.Locale)
	}).Count(a)

	return n > 0, err
}

// asBool is Laravel's boolean rule: true, false, 1, 0, "1", "0".
func asBool(value any) (bool, bool) {
	switch v := value.(type) {
	case bool:
		return v, true
	case float64:
		if v == 0 || v == 1 {
			return v == 1, true
		}
	case string:
		switch v {
		case "1", "true":
			return true, true
		case "0", "false":
			return false, true
		}
	}

	return false, false
}

// localeFilter is the locale input (at most 5 characters), "" when absent.
func localeFilter(input map[string]any, errs *apiErrors) string {
	value, ok := input["locale"]
	if !ok || value == nil {
		return ""
	}
	text, isString := value.(string)
	switch {
	case !isString:
		errs.add("locale", msgNotString("locale"))
	case utf8.RuneCountInString(text) > 5:
		errs.add("locale", "The locale field must not be greater than 5 characters.")
	default:
		return text
	}

	return ""
}

// notFound is GET not-found: state (active, ignored, all), min_hits, since,
// locale, has_redirect, per_page; the latest seen first.
func (a *apiCall) notFound() (apiAnswer, error) {
	var errs apiErrors
	q := db.Table(tableNotFound).Select(notFoundColumns...)
	switch state, ok := a.input["state"]; {
	case !ok || state == "active":
		q = q.WhereEq("is_ignored", false)
	case state == "ignored":
		q = q.WhereEq("is_ignored", true)
	case state == "all":
	default:
		errs.add("state", msgInvalid("state"))
	}
	if v, ok := a.input["min_hits"]; ok {
		n, isInt := asInteger(v)
		switch {
		case !isInt:
			errs.add("min_hits", msgNotInteger("min_hits"))
		case n < 1:
			errs.add("min_hits", "The min hits field must be at least 1.")
		default:
			q = q.Where("hits", ">=", n)
		}
	}
	if at, ok := dateFilter(a.input, "since", &errs); ok {
		q = q.Where("last_seen_at", ">=", at)
	}
	if locale := localeFilter(a.input, &errs); locale != "" {
		q = q.WhereEq("locale", locale)
	}
	if v, ok := a.input["has_redirect"]; ok {
		if b, ok := asBool(v); !ok {
			errs.add("has_redirect", "The has redirect field must be true or false.")
		} else if b {
			q = q.WhereRaw(hasRedirect)
		} else {
			q = q.WhereRaw("not " + hasRedirect)
		}
	}
	per := perPage(a.input, &errs)
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	total, err := q.Count(a)
	if err != nil {
		return apiAnswer{}, err
	}
	page := pageNumber(a.input)
	rows, err := q.OrderByDesc("last_seen_at").OrderByDesc("id").
		Offset(int((page - 1) * per)).Limit(int(per)).Get[NotFoundRow](a)
	if err != nil {
		return apiAnswer{}, err
	}
	data := []any{}
	for _, row := range rows {
		hit, err := a.hitJSON(row)
		if err != nil {
			return apiAnswer{}, err
		}
		data = append(data, hit)
	}

	return apiJSON(200, Obj("data", data, "meta", pageMeta(page, per, int64(total)))), nil
}

func (a *apiCall) ignore() (apiAnswer, error)   { return a.setIgnored(true) }
func (a *apiCall) unignore() (apiAnswer, error) { return a.setIgnored(false) }

func (a *apiCall) setIgnored(ignored bool) (apiAnswer, error) {
	id, ok := a.pathID("hit")
	if !ok {
		return apiNoPage(), nil
	}
	n, err := db.Table(tableNotFound).WhereEq("id", id).Update(a, db.Values{"is_ignored": ignored, "updated_at": now(a)})
	if err != nil || n == 0 {
		return apiNoPage(), err
	}
	rows, err := db.Table(tableNotFound).Select(notFoundColumns...).WhereEq("id", id).Get[NotFoundRow](a)
	if err != nil || len(rows) == 0 {
		return apiNoPage(), err
	}
	hit, err := a.hitJSON(rows[0])

	return apiJSON(200, hit), err
}

func (a *apiCall) redirectJSON(r *RedirectRow) *Object {
	own := r.CreatedViaTokenID != nil && *r.CreatedViaTokenID == a.token.row.ID

	return Obj(
		"id", r.ID, "locale", r.Locale, "from_path", r.FromPath, "to_path", r.ToPath, "status_code", r.StatusCode,
		"is_auto", r.IsAuto, "is_own", own, "created_at", isoTime(r.CreatedAt),
	)
}

// redirects is GET redirects: the last made first, locale and per_page.
func (a *apiCall) redirects() (apiAnswer, error) {
	var errs apiErrors
	locale := localeFilter(a.input, &errs)
	per := perPage(a.input, &errs)
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	q := db.Table(tableRedirects)
	if locale != "" {
		q = q.WhereEq("locale", locale)
	}
	total, err := q.Count(a)
	if err != nil {
		return apiAnswer{}, err
	}
	page := pageNumber(a.input)
	rows, err := q.OrderByDesc("id").Offset(int((page - 1) * per)).Limit(int(per)).Get[RedirectRow](a)
	if err != nil {
		return apiAnswer{}, err
	}
	data := []any{}
	for i := range rows {
		data = append(data, a.redirectJSON(&rows[i]))
	}

	return apiJSON(200, Obj("data", data, "meta", pageMeta(page, per, int64(total)))), nil
}

// requiredText reads a required string input of at most max characters.
func requiredString(input map[string]any, key string, max int, errs *apiErrors) string {
	value, present := input[key]
	if isMissing(value, present) {
		errs.add(key, msgRequired(key))

		return ""
	}
	text, ok := value.(string)
	switch {
	case !ok:
		errs.add(key, msgNotString(key))
	case max > 0 && utf8.RuneCountInString(text) > max:
		errs.add(key, msgMax(key, max))
	default:
		return text
	}

	return ""
}

// createRedirect is POST redirects: {from_path, to_path, locale,
// status_code?} to a published page of the site in that locale; the 404 row
// of that path is ignored.
func (a *apiCall) createRedirect() (apiAnswer, error) { return a.writeRedirect(0) }

// saveRedirect is the MCP save: a new redirect, or with redirect (its id) a
// change to one this token made, checked as a new one is.
func (a *apiCall) saveRedirect() (apiAnswer, error) {
	if a.param("redirect") == "" {
		return a.createRedirect()
	}
	r, refused, err := a.ownRedirect("changed")
	if refused != nil || err != nil {
		return deref(refused), err
	}

	return a.writeRedirect(r.ID)
}

// ownRedirect is the redirect the route names when this token made it, else
// the answer: 404, or 403 saying it cannot be verb through this token.
func (a *apiCall) ownRedirect(verb string) (*RedirectRow, *apiAnswer, error) {
	id, ok := a.pathID("redirect")
	if !ok {
		answer := apiNoPage()

		return nil, &answer, nil
	}
	r, err := a.c.store.redirectByID(a, id)
	if err != nil || r == nil {
		answer := apiNoPage()

		return nil, &answer, err
	}
	if r.CreatedViaTokenID == nil || *r.CreatedViaTokenID != a.token.row.ID {
		answer := apiMessage(403, "A redirect made in the admin, by another token or on its own cannot be "+verb+" through this token.")

		return nil, &answer, nil
	}

	return r, nil, nil
}

// writeRedirect checks the input and saves it as a new redirect (id 0) or
// over id.
func (a *apiCall) writeRedirect(id int64) (apiAnswer, error) {
	var errs apiErrors
	unknownKeys(a.input, []string{"from_path", "to_path", "locale", "status_code"}, &errs)
	from := requiredString(a.input, "from_path", 600, &errs)
	to := requiredString(a.input, "to_path", 2048, &errs)
	locale := requiredString(a.input, "locale", 0, &errs)
	if locale != "" && !containsString(a.locales.writable, locale) {
		errs.add("locale", msgInvalid("locale"))
		locale = ""
	}
	status := 301
	if v, ok := a.input["status_code"]; ok {
		if n, isInt := asInteger(v); isInt {
			status = int(n)
		} else {
			errs.add("status_code", msgNotInteger("status_code"))
		}
	}
	if to != "" && locale != "" {
		live, waiting, err := a.publishedPage(to, locale)
		if err != nil {
			return apiAnswer{}, err
		}
		switch {
		case waiting != nil:
			errs.add("to_path", fmt.Sprintf("%s is page %d, not live yet: a redirect to it would lead to a 404. Publish page %d first, then save the redirect.", to, waiting.ID, waiting.ID))
		case !live:
			errs.add("to_path", "The target must be the path of a published page of this site with an address in this locale.")
		}
	}
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	created := id == 0
	id, err := a.c.SaveRedirect(a, RedirectInput{Locale: locale, From: from, To: to, Status: status}, id)
	if re, ok := errors.AsType[*RedirectError](err); ok {
		errs.add(apiRedirectField(re.Field), re.Message(a, "en"))

		return apiInvalid(&errs), nil
	}
	if err != nil {
		return apiAnswer{}, err
	}
	if _, err := updateRow[RedirectRow](a, id, db.Values{
		"created_via_token_id": a.token.row.ID, "created_by": userKeyValue(a.token.userID), "updated_by": userKeyValue(a.token.userID),
	}, nil); err != nil {
		return apiAnswer{}, err
	}
	saved, err := a.c.store.redirectByID(a, id)
	if err != nil || saved == nil {
		return apiAnswer{}, err
	}
	if _, err := db.Table(tableNotFound).WhereEq("locale", locale).WhereEq("path", saved.FromPath).
		Update(a, db.Values{"is_ignored": true, "updated_at": now(a)}); err != nil {
		return apiAnswer{}, err
	}

	if !created {
		return apiJSON(200, a.redirectJSON(saved)), nil
	}

	return apiJSON(201, a.redirectJSON(saved)), nil
}

// apiRedirectField is the API's name for a redirect form field.
func apiRedirectField(field string) string {
	switch field {
	case "from":
		return "from_path"
	case "to":
		return "to_path"
	case "status":
		return "status_code"
	}

	return field
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}

	return false
}

// publishedPage reports target a live page in locale, or the page there
// that is not live yet (a draft, or one scheduled later).
func (a *apiCall) publishedPage(target, locale string) (bool, *PageRow, error) {
	target = strings.TrimSpace(target)
	if isExternal(target) {
		return false, nil, nil
	}
	id, found, err := a.c.store.pageIDByPath(a, locale, normalizePath(target))
	if err != nil || !found {
		return false, nil, err
	}
	p, err := a.c.store.page(a, id)
	if err != nil || p == nil || p.isErrorPage() || p.DeletedAt != nil {
		return false, nil, err
	}
	if !p.IsLive(now(a)) {
		return false, p, nil
	}

	return true, nil, nil
}

// deleteRedirect is DELETE redirects/{id}: only a redirect this token created.
func (a *apiCall) deleteRedirect() (apiAnswer, error) {
	r, refused, err := a.ownRedirect("deleted")
	if refused != nil || err != nil {
		return deref(refused), err
	}

	return apiAnswer{status: 204}, a.c.store.deleteRedirect(a, r.ID)
}

var _ context.Context = (*apiCall)(nil)
