package cms

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"go.laravel.com/db"
)

/* The audited cms records and their columns, PHP's auditFields(),
auditLabel(), auditMarkerFields() and auditBlockFields() per model. */

var (
	auditPage = &auditKind{
		typ: "page",
		fields: []string{
			"type", "subtype", "parent_id", "status", "published_at", "unpublish_at",
			"name", "title", "heading", "summary", "body", "image", "content",
			"fields", "seo", "is_indexable", "is_system", "system_key", "sort_order",
		},
		markers: []string{"body", "content", "fields", "seo"},
		load: func(ctx context.Context, id any) (map[string]any, error) {
			rows, err := db.Table(tablePages).Select(pageColumns...).WhereEq("id", id).Limit(1).Get[PageRow](ctx)
			if err != nil || len(rows) == 0 {
				return nil, err
			}

			return rowMap(rows[0], "name", "title", "heading", "summary", "body", "content", "fields", "seo"), nil
		},
		label: func(row map[string]any, id any, locale string) string {
			names := asMap(row["name"])
			if s := asString(names[locale]); s != "" {
				return s
			}
			for _, l := range slices.Sorted(maps.Keys(names)) {
				if s := asString(names[l]); s != "" {
					return s
				}
			}

			return fmt.Sprintf("Page #%v", id)
		},
	}
	auditRedirect = &auditKind{
		typ: "redirect", fields: []string{"locale", "from_path", "to_path", "status_code", "is_auto"},
		load: loadRow[RedirectRow](tableRedirects, "id"), label: labelOr("from_path", "Redirect #%v"),
	}
	auditLanguage = &auditKind{
		typ: "language", fields: []string{"name", "locale", "is_default", "is_admin_active", "is_frontend_active", "sort_order"},
		load: loadRow[LanguageRow](tableLanguages, "id"), label: func(row map[string]any, _ any, _ string) string {
			if s := asString(row["name"]); s != "" {
				return s
			}

			return asString(row["locale"])
		},
	}
	auditLayout = &auditKind{
		typ: "layout", fields: []string{"slot", "content", "data"}, blocks: []string{"content"},
		load: loadRow[LayoutRow](tableLayouts, "slot", "content", "data"), label: labelOr("slot", "%v"),
	}
	auditSharedBlock = &auditKind{
		typ: "shared_block", fields: []string{"name", "kind", "data"},
		load: loadRow[SharedBlockRow](tableSharedBlocks, "id", "data"), label: labelOr("name", "Shared block #%v"),
	}
	auditEntry = &auditKind{
		typ: "entry", fields: []string{"data", "status"},
		load: loadRow[EntryRow](tableEntries, "id", "data"), label: labelOr("title", "Entry #%v"),
	}
)

func reflectValue(row any) reflect.Value {
	v := reflect.ValueOf(row)
	for v.Kind() == reflect.Pointer {
		v = v.Elem()
	}

	return v
}

// derefAny is a pointer's value, nil for a nil one.
func derefAny(v any) any {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer {
		return v
	}
	if rv.IsNil() {
		return nil
	}

	return rv.Elem().Interface()
}
