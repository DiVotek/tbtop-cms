package cms

import (
	"fmt"
	"strings"

	"go.laravel.com/db"
)

/* A pages field through the API: refShape checked the shape, resolvePageRefs
looks the pages up. A ref is a page id or {"external_id": …} (the key an
import sends with each page it creates), stored as the id, as the admin's
picker stores it. A page in the trash, missing, or of a type the field does
not offer (PagesOf) is refused, so an import never stores a dangling ref. */

// resolvePageRefs checks the input's pages-field refs against the pages and
// rewrites each to its page id.
func (a *apiCall) resolvePageRefs(fields apiTypeFields, errs *apiErrors) error {
	values := asMap(a.input["fields"])
	for _, f := range fields {
		list, ok := values[f.key].([]any)
		if f.kind != "ref" || !ok || len(list) == 0 {
			continue
		}
		next, err := a.resolveRefList(f, "fields."+f.key, list, errs)
		if err != nil {
			return err
		}
		values[f.key] = next
	}

	return nil
}

func (a *apiCall) resolveRefList(f apiField, key string, list []any, errs *apiErrors) ([]any, error) {
	refs := make([]pageRef, len(list))
	var ids []int64
	var externals []string
	for i, item := range list {
		refs[i], _ = pageRefOf(item)
		if refs[i].externalID != "" {
			externals = append(externals, refs[i].externalID)
		} else {
			ids = append(ids, refs[i].id)
		}
	}
	var pages refPages
	pages, err := a.refPages(ids, externals)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(list))
	for i, ref := range refs {
		item := fmt.Sprintf("%s.%d", key, i)
		page, found := pages.find(ref)
		switch {
		case !found:
			errs.add(item, msgInvalid(item))
		case !f.pageTypes.accepts(page.Type, page.subtype()):
			errs.add(item, fmt.Sprintf("Page %d is not of a type this field offers (%s).", page.ID, strings.Join(f.pageTypes, ", ")))
		default:
			out[i] = page.ID
		}
	}

	return out, nil
}

type refPage struct {
	ID         int64   `db:"id"`
	Type       string  `db:"type"`
	Subtype    *string `db:"subtype"`
	ExternalID *string `db:"external_id"`
}

func (p refPage) subtype() string {
	if p.Subtype == nil {
		return ""
	}

	return *p.Subtype
}

type refPages []refPage

func (ps refPages) find(ref pageRef) (refPage, bool) {
	for _, p := range ps {
		if (ref.externalID == "" && p.ID == ref.id) || (ref.externalID != "" && p.ExternalID != nil && *p.ExternalID == ref.externalID) {
			return p, true
		}
	}

	return refPage{}, false
}

// refPages are the live and draft pages (not trashed) with these ids or
// external ids, in one query.
func (a *apiCall) refPages(ids []int64, externals []string) (refPages, error) {
	q := db.Table(tablePages).Select("id", "type", "subtype", "external_id").WhereNull("deleted_at").
		WhereGroup(func(g *db.Query) *db.Query {
			if len(ids) > 0 {
				g = g.OrWhereGroup(func(one *db.Query) *db.Query { return one.WhereIn("id", ids) })
			}
			if len(externals) > 0 {
				g = g.OrWhereGroup(func(one *db.Query) *db.Query { return one.WhereIn("external_id", externals) })
			}

			return g
		})

	return q.Get[refPage](a)
}
