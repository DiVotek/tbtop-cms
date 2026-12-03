package cms

import (
	"cmp"
	"context"
	"slices"

	"go.laravel.com/db"
)

/* Unpaged lists of live pages for a resolve: a page's children and every
page of some types (a menu of solutions, a cases grid). The lookups of a
wave go out in one query each, as ReferencedBy's. */

// childSource reads the children of a wave's parents in one query, live or
// not; trashed pages stay out.
var childSource = NewSource(func(ctx context.Context, parents []int64) (map[int64][]int64, error) {
	rows, err := db.Table(tablePages).Select("id", "parent_id").WhereNull("deleted_at").WhereIn("parent_id", parents).OrderBy("id").Get[struct {
		ID       int64 `db:"id"`
		ParentID int64 `db:"parent_id"`
	}](ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int64][]int64, len(parents))
	for _, p := range parents {
		out[p] = []int64{}
	}
	for _, r := range rows {
		out[r.ParentID] = append(out[r.ParentID], r.ID)
	}

	return out, nil
})

// typeSource reads the pages whose type or subtype is one of a wave's keys
// in one query, live or not; trashed pages stay out.
var typeSource = NewSource(func(ctx context.Context, keys []string) (map[string][]int64, error) {
	rows, err := db.Table(tablePages).Select("id", "type", "subtype").WhereNull("deleted_at").
		WhereGroup(func(q *db.Query) *db.Query {
			return q.WhereIn("type", keys).OrWhereGroup(func(g *db.Query) *db.Query { return g.WhereIn("subtype", keys) })
		}).
		OrderBy("id").Get[struct {
		ID      int64   `db:"id"`
		Type    string  `db:"type"`
		Subtype *string `db:"subtype"`
	}](ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]int64, len(keys))
	for _, k := range keys {
		out[k] = []int64{}
	}
	for _, r := range rows {
		if _, ok := out[r.Type]; ok {
			out[r.Type] = append(out[r.Type], r.ID)
		}
		if r.Subtype != nil && *r.Subtype != r.Type {
			if _, ok := out[*r.Subtype]; ok {
				out[*r.Subtype] = append(out[*r.Subtype], r.ID)
			}
		}
	}

	return out, nil
})

// Children are the live children of page (a category's articles), all of
// them, optionally only those whose type or subtype is one of from; by sort
// order, then name in this locale (natural order), then id, as ReferencedBy.
// A nil page has none. For an archive that pages, use ChildrenPaged.
func (rc *ResolveContext) Children(page *PageRow, from ...string) ([]PageRow, error) {
	if page == nil {
		return []PageRow{}, nil
	}
	ids, _, err := rc.Load(childSource, page.ID)
	if err != nil {
		return nil, err
	}

	return rc.liveInOrder(ids, from)
}

// ChildrenLinks is Children as the {id, name, url} list a pages field
// resolves to; a page with no name or no slug in the locale is left out.
func (rc *ResolveContext) ChildrenLinks(page *PageRow, from ...string) ([]PageRef, error) {
	pages, err := rc.Children(page, from...)
	if err != nil {
		return nil, err
	}

	return rc.pageLinks(pages)
}

// PagesOf are the live pages whose type or subtype is one of types, wherever
// they sit in the tree (rc.PagesOf("solutions", "cases")); order as
// Children. No types is none, not every page.
func (rc *ResolveContext) PagesOf(types ...string) ([]PageRow, error) {
	if len(types) == 0 {
		return []PageRow{}, nil
	}
	found, err := rc.LoadMany(typeSource, types)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, key := range types {
		for _, id := range found[key] {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}

	return rc.liveInOrder(ids, nil)
}

// PagesOfLinks is PagesOf as {id, name, url} links.
func (rc *ResolveContext) PagesOfLinks(types ...string) ([]PageRef, error) {
	pages, err := rc.PagesOf(types...)
	if err != nil {
		return nil, err
	}

	return rc.pageLinks(pages)
}

// liveInOrder are the live pages among ids whose type or subtype is one of
// from (any for none), by sort order, natural name, then id.
func (rc *ResolveContext) liveInOrder(ids []int64, from []string) ([]PageRow, error) {
	found, err := rc.LoadMany(pageSource, ids)
	if err != nil {
		return nil, err
	}
	out := []PageRow{}
	for _, id := range ids {
		p := found[id]
		if p == nil || !p.IsLive(rc.now) {
			continue
		}
		if len(from) > 0 && !slices.ContainsFunc(from, func(key string) bool { return isOfType(p, key) }) {
			continue
		}
		out = append(out, *p)
	}
	rc.sortListed(out)

	return out, nil
}

// sortListed orders pages by sort order, then name in this locale (natural
// order), then id.
func (rc *ResolveContext) sortListed(pages []PageRow) {
	slices.SortStableFunc(pages, func(a, b PageRow) int {
		if c := cmp.Compare(a.SortOrder, b.SortOrder); c != 0 {
			return c
		}
		if c := naturalCompareFold(pageName(&a, rc.Locales.Locale, rc.Locales.Fallback), pageName(&b, rc.Locales.Locale, rc.Locales.Fallback)); c != 0 {
			return c
		}

		return cmp.Compare(a.ID, b.ID)
	})
}
