package cms

import (
	"context"
	"maps"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
)

/* When a page last changed for a reader, per locale: the sitemap lastmod and
the schema dateModified. updated_at is the row's last write; a write that
changes what only some locales show leaves the others their earlier date in
unchanged_since. */

// addPageUnchangedSince: locale → when the page last changed there, for the
// locales the writes since did not change; every other locale is at updated_at.
func addPageUnchangedSince(ctx context.Context) error {
	exists, err := schema.HasColumn(ctx, tablePages, "unchanged_since")
	if err != nil || exists {
		return err
	}

	return schema.Alter(ctx, tablePages, func(t *schema.Blueprint) {
		t.JSON("unchanged_since").Nullable()
	})
}

// changedAt is when the page's row last changed what locale shows.
func (p *PageRow) changedAt(locale string) *time.Time {
	if text, ok := asMap(decodeJSON(p.RawUnchangedSince))[locale].(string); ok {
		if at, err := time.Parse(time.RFC3339, text); err == nil {
			return &at
		}
	}

	return p.UpdatedAt
}

// modifiedAt is when the page last changed for a reader of locale: changedAt,
// or published_at once a scheduled publish that came later has passed, so a
// page never claims its last change from before it went live (sitemap
// lastmod, dateModified).
func (p *PageRow) modifiedAt(locale string, now time.Time) *time.Time {
	changed := p.changedAt(locale)
	if p.PublishedAt != nil && !p.PublishedAt.After(now) {
		return latest(changed, p.PublishedAt)
	}

	return changed
}

// latest is the later of two times, either of them nil for none.
func latest(a, b *time.Time) *time.Time {
	if a == nil || (b != nil && b.After(*a)) {
		return b
	}

	return a
}

// listsChildren reports a page whose own content is the list of its children.
func (p *PageRow) listsChildren() bool { return p.Type == CategoryType{}.Key() }

// listsChangedAt is, per category among pages, when a child last came or went
// by its schedule: no write marks that moment. The writes themselves move the
// category's own date (store.updatePageAt).
func (store) listsChangedAt(ctx context.Context, pages []PageRow, at time.Time) (map[int64]*time.Time, error) {
	var ids []int64
	for i := range pages {
		if pages[i].listsChildren() {
			ids = append(ids, pages[i].ID)
		}
	}
	out := map[int64]*time.Time{}
	if len(ids) == 0 {
		return out, nil
	}
	children, err := db.Table(tablePages).Select("id", "parent_id", "published_at", "unpublish_at").
		WhereNull("deleted_at").WhereEq("status", "published").WhereIn("parent_id", ids).Get[PageRow](ctx)
	if err != nil {
		return nil, err
	}
	for _, child := range children {
		if child.PublishedAt != nil && child.PublishedAt.After(at) {
			continue
		}
		for _, t := range []*time.Time{child.PublishedAt, child.UnpublishAt} {
			if t != nil && !t.After(at) {
				out[*child.ParentID] = latest(out[*child.ParentID], t)
			}
		}
	}

	return out, nil
}

// pageBookkeeping are the columns every write sets, no change by themselves.
var pageBookkeeping = []string{"updated_at", "updated_by", "lock_version", "unchanged_since"}

// pageUnseenColumns never show on the page itself.
var pageUnseenColumns = []string{"sort_order", "starter_blocks", "external_id"}

// pageCardColumns are what a list of pages can show of a page, and what puts
// it in the list and at its place there.
var pageCardColumns = []string{
	"name", "title", "heading", "summary", "image", "fields", "type", "subtype",
	"parent_id", "sort_order", "status", "published_at", "unpublish_at", "deleted_at",
}

// changedLocales are the locales whose readers see the change from was to
// will in columns. differs is whether any of columns changed at all, a block's
// id or a hidden block included.
func changedLocales(was, will *PageRow, columns []string, languages []LanguageRow) (locales []string, differs bool) {
	for _, column := range columns {
		a, b := pageColumn(was, column), pageColumn(will, column)
		if sameColumn(column, a, b) {
			continue
		}
		differs = true
		if !pageJSONColumns[column] {
			locales = localeList(languages)

			continue
		}
		ra, _ := a.(*string)
		rb, _ := b.(*string)
		va, vb := decodeJSON(ra), decodeJSON(rb)
		if column == "content" {
			// Null renders the type's own blocks, an empty list none.
			if (va == nil) != (vb == nil) {
				locales = localeList(languages)

				continue
			}
			va, vb = shownBlocks(asList(va)), shownBlocks(asList(vb))
		}
		locales = append(locales, changedValueLocales(va, vb, languages)...)
	}
	slices.Sort(locales)

	return slices.Compact(locales), differs
}

// shownBlocks are the block rows a page shows, without the keys no reader
// sees: an agent that sends the whole list again gives every row a new id.
func shownBlocks(rows []any) []any {
	var out []any
	for _, raw := range rows {
		row := asMap(raw)
		if active, ok := row["active"].(bool); row == nil || (ok && !active) {
			continue
		}
		row = maps.Clone(row)
		delete(row, "id")
		delete(row, "sort")
		out = append(out, row)
	}

	return out
}

// changedValueLocales are the locales that show was and will differently.
func changedValueLocales(was, will any, languages []LanguageRow) []string {
	all := localeList(languages)
	var out []string
	for _, locale := range all {
		l := Locales{Locale: locale, Fallback: defaultLocale(languages), All: all}
		if jsonColumn(shownValue(l.walk(was, nil, "", true))) != jsonColumn(shownValue(l.walk(will, nil, "", true))) {
			out = append(out, locale)
		}
	}

	return out
}

// shownValue is v without its empty values, in lists too: a list item with no
// text in a locale shows nothing there. nil when nothing is left.
func shownValue(v any) any {
	switch x := v.(type) {
	case string:
		if x == "" {
			return nil
		}
	case map[string]any:
		out := map[string]any{}
		for k, item := range x {
			if item = shownValue(item); item != nil {
				out[k] = item
			}
		}
		if len(out) == 0 {
			return nil
		}

		return out
	case []any:
		var out []any
		for _, item := range x {
			if item = shownValue(item); item != nil {
				out = append(out, item)
			}
		}
		if len(out) == 0 {
			return nil
		}

		return out
	}

	return v
}

// unchangedSince is the unchanged_since a write at now leaves on p that
// changed only locales; nil when it changed every one.
func (p *PageRow) unchangedSince(locales []string, languages []LanguageRow) any {
	kept := map[string]any{}
	for _, locale := range localeList(languages) {
		if at := p.changedAt(locale); at != nil && !slices.Contains(locales, locale) {
			kept[locale] = at.UTC().Format(time.RFC3339)
		}
	}
	if len(kept) == 0 {
		return nil
	}

	return jsonColumn(kept)
}

// pageAfter is p once values are written.
func pageAfter(p *PageRow, values db.Values) (*PageRow, []string, error) {
	probe := db.Values{}
	columns := make([]string, 0, len(values))
	for column, value := range values {
		if !slices.Contains(pageBookkeeping, column) {
			probe[column] = value
			columns = append(columns, column)
		}
	}
	next, err := rowOf[PageRow](probe)
	if err != nil {
		return nil, nil, err
	}
	after := *p
	after.decoded = nil
	for _, column := range columns {
		setPageColumn(&after, &next, column)
	}

	return &after, columns, nil
}

// datePageWrite sets unchanged_since beside a write's updated_at, and moves the
// date of the categories whose list the write changes. A write that changes no
// column it names (a new slug, a source object's change) counts for every
// locale; one no reader sees counts for none.
func (s store) datePageWrite(ctx context.Context, before *PageRow, values db.Values) (db.Values, error) {
	at, moves := values["updated_at"].(time.Time)
	if _, set := values["unchanged_since"]; !moves || set {
		return values, nil
	}
	languages, err := liveLanguages(ctx)
	if err != nil {
		return nil, err
	}
	after, columns, err := pageAfter(before, values)
	if err != nil {
		return nil, err
	}
	dated := make(db.Values, len(values)+1)
	for column, value := range values {
		dated[column] = value
	}
	_, differs := changedLocales(before, after, columns, languages)
	locales := localeList(languages)
	if differs {
		seen := slices.DeleteFunc(columns, func(column string) bool { return slices.Contains(pageUnseenColumns, column) })
		locales, _ = changedLocales(before, after, seen, languages)
	}
	dated["unchanged_since"] = before.unchangedSince(locales, languages)
	listed := localeList(languages)
	if differs {
		listed, _ = changedLocales(before, after, pageCardColumns, languages)
	}

	return dated, s.touchLists(ctx, before, after, listed, languages, at)
}

// touchLists moves the date of the categories that list a page, before or
// after a write (before is nil for a page just made): for locales, those that
// see its card change, or for all when it enters or leaves a list. The
// category itself was not edited, so its listeners (IndexNow, webhooks) hear
// nothing.
func (s store) touchLists(ctx context.Context, before, after *PageRow, locales []string, languages []LanguageRow, at time.Time) error {
	listed := func(p *PageRow) bool {
		return p != nil && p.ParentID != nil && p.DeletedAt == nil && p.IsLive(at)
	}
	if listed(before) != listed(after) {
		locales = localeList(languages)
	}
	if len(locales) == 0 {
		return nil
	}
	var parents []int64
	for _, p := range []*PageRow{before, after} {
		if listed(p) && !slices.Contains(parents, *p.ParentID) {
			parents = append(parents, *p.ParentID)
		}
	}
	for _, id := range parents {
		rows, err := model.Query[PageRow]().WhereEq("id", id).LockForUpdate().Get(ctx)
		if err != nil {
			return err
		}
		if len(rows) == 0 || !rows[0].listsChildren() {
			continue
		}
		if _, err := db.Table(tablePages).WhereEq("id", id).Update(ctx, db.Values{
			"updated_at": at, "unchanged_since": rows[0].unchangedSince(locales, languages),
		}); err != nil {
			return err
		}
	}

	return nil
}

// touchPage moves the date of page id for locales, through the model, so the
// page's listeners (IndexNow) hear it; its lock_version stays, so an editor
// open on it keeps saving.
func (s store) touchPage(ctx context.Context, id int64, locales []string, languages []LanguageRow, at time.Time) error {
	_, err := updateRowWith(ctx, id, nil, func(_ context.Context, p *PageRow) (db.Values, error) {
		return db.Values{"updated_at": at, "unchanged_since": p.unchangedSince(locales, languages)}, nil
	})

	return err
}
