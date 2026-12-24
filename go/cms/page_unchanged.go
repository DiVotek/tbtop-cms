package cms

import (
	"context"
	"reflect"
	"sync"
	"time"

	"go.laravel.com/db"
)

// pageJSONColumns are the page columns that hold JSON.
var pageJSONColumns = map[string]bool{
	"content": true, "fields": true, "name": true, "title": true, "heading": true,
	"summary": true, "body": true, "seo": true, "starter_blocks": true,
}

// pageWriteChanges reports whether writing values would change page p, its
// bookkeeping (updated_at, updated_by, lock_version) aside. A save that
// changes nothing writes nothing, so updated_at, the page's sitemap lastmod
// and dateModified, only moves on a real change. When unsure it answers true.
func pageWriteChanges(p *PageRow, values db.Values) bool {
	probe := db.Values{}
	for column, value := range values {
		switch column {
		case "updated_at", "updated_by", "lock_version":
		default:
			probe[column] = value
		}
	}
	next, err := rowOf[PageRow](probe)
	if err != nil {
		return true
	}
	for column := range probe {
		if !sameColumn(column, pageColumn(p, column), pageColumn(&next, column)) {
			return true
		}
	}

	return false
}

// pageFields are the PageRow fields by column.
var pageFields = sync.OnceValue(func() map[string][]int {
	fields := map[string][]int{}
	for _, f := range db.Fields(reflect.TypeFor[PageRow]()) {
		fields[f.Column] = f.Index
	}

	return fields
})

// pageColumn is p's value of column, one of pageFields.
func pageColumn(p *PageRow, column string) any {
	return reflect.ValueOf(p).Elem().FieldByIndex(pageFields()[column]).Interface()
}

// setPageColumn copies column, one of pageFields, from one row to another.
func setPageColumn(to, from *PageRow, column string) {
	index := pageFields()[column]
	reflect.ValueOf(to).Elem().FieldByIndex(index).Set(reflect.ValueOf(from).Elem().FieldByIndex(index))
}

// sameColumn compares a stored page column with the one a write would store:
// JSON by its decoded value (block rows without their sort keys), times by
// the instant.
func sameColumn(column string, a, b any) bool {
	if pageJSONColumns[column] {
		ra, _ := a.(*string)
		rb, _ := b.(*string)
		da, dbv := emptyAsNil(decodeJSON(ra)), emptyAsNil(decodeJSON(rb))
		if column == "content" && da != nil && dbv != nil {
			return sameBlocks(asList(da), asList(dbv))
		}

		return (da == nil) == (dbv == nil) && jsonColumn(da) == jsonColumn(dbv)
	}
	if ta, ok := a.(*time.Time); ok {
		tb, _ := b.(*time.Time)
		if ta == nil || tb == nil {
			return ta == tb
		}

		return ta.Equal(*tb)
	}

	return reflect.DeepEqual(a, b)
}

// emptyAsNil is v with every empty value (null, "", {} or []) left out of
// its objects, nil when nothing is left: the editor stores "" or {} where a
// page written elsewhere holds null or no key, and neither shows anything.
func emptyAsNil(v any) any {
	switch x := v.(type) {
	case string:
		if x == "" {
			return nil
		}
	case map[string]any:
		out := map[string]any{}
		for k, item := range x {
			if item = emptyAsNil(item); item != nil {
				out[k] = item
			}
		}
		if len(out) == 0 {
			return nil
		}

		return out
	case []any:
		if len(x) == 0 {
			return nil
		}
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = emptyAsNil(item)
		}

		return out
	}

	return v
}

// slugsMove reports whether the slug overrides would give page another slug
// in a locale it has one in, or a first one.
func (c *CMS) slugsMove(ctx context.Context, page *PageRow, overrides map[string]string) (bool, error) {
	if len(overrides) == 0 || page.IsHome() || page.isErrorPage() {
		return false, nil
	}
	stored, err := c.store.slugs(ctx, []int64{page.ID})
	if err != nil {
		return false, err
	}
	for locale, text := range overrides {
		base := pageSlug(text, locale)
		if base == "" {
			continue
		}
		if existing := findSlug(stored, locale); existing == nil || existing.Slug != base {
			return true, nil
		}
	}

	return false, nil
}
