package cms

import (
	"context"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// pageChanges are the columns the page editor writes.
type pageChanges struct {
	Name, Heading, Summary map[string]any
	// Body is nil when the form has no body field: the column is kept.
	Body        *map[string]any
	Status      string
	Fields, Seo map[string]any
	Content     []any
	// KeepContent leaves content as stored: a source-backed page's null
	// content renders its type's template.
	KeepContent bool
	// Image is the media id; "" clears it.
	Image       string
	IsIndexable bool
	SortOrder   int64
	// FirstPublish stamps published_at with now: the first publish of a page
	// with no date set.
	FirstPublish bool
	// Hierarchy writes Type, ParentID and the schedule; a system page keeps them.
	Hierarchy                bool
	Type                     string
	Subtype                  *string
	ParentID                 *int64
	PublishedAt, UnpublishAt *time.Time
	// ExpectedLock is the lock_version the form was loaded at, -1 for none:
	// the save is refused when someone saved in between.
	ExpectedLock int64
	UpdatedBy    string
}

// jsonColumn is a value as a JSON column stores it.
func jsonColumn(v any) string {
	raw, err := marshal(v)
	if err != nil {
		return "null"
	}

	return string(raw)
}

// savePage writes ch; false when the row moved past ch.ExpectedLock.
func (s store) savePage(ctx context.Context, id int64, ch pageChanges) (bool, error) {
	written, err := s.updatePageAt(ctx, id, ch.values(now(ctx)), ch.ExpectedLock)

	return written, s.bumped(ctx, err)
}

// values are the columns a save of ch writes at at.
func (ch pageChanges) values(at time.Time) db.Values {
	var image any
	if ch.Image != "" {
		image = ch.Image
	}
	values := db.Values{
		"name":         jsonColumn(orEmptyMap(ch.Name)),
		"heading":      jsonColumn(orEmptyMap(ch.Heading)),
		"summary":      jsonColumn(orEmptyMap(ch.Summary)),
		"status":       ch.Status,
		"fields":       jsonColumn(orEmptyMap(ch.Fields)),
		"seo":          jsonColumn(orEmptyMap(ch.Seo)),
		"image":        image,
		"is_indexable": ch.IsIndexable,
		"sort_order":   ch.SortOrder,
		"updated_at":   at,
		// Every write moves the version, so an open form loaded before it sees
		// the conflict.
		"lock_version": db.Raw("lock_version + 1"),
	}
	if !ch.KeepContent {
		values["content"] = jsonColumn(orEmptyList(ch.Content))
	}
	if ch.Body != nil {
		values["body"] = jsonColumn(*ch.Body)
	}
	if ch.UpdatedBy != "" {
		values["updated_by"] = userKeyValue(ch.UpdatedBy)
	}
	if ch.Hierarchy {
		values["type"], values["subtype"], values["parent_id"] = ch.Type, ch.Subtype, ch.ParentID
		values["published_at"], values["unpublish_at"] = ch.PublishedAt, ch.UnpublishAt
	}
	if ch.FirstPublish {
		values["published_at"] = at
	}

	return values
}

func orEmptyMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}

	return m
}

// layoutColumn is what a layout save writes: a block list into content (the
// row of an area, "{layout}.{field}") or the layout's own values into data.
type layoutColumn string

const (
	layoutContent layoutColumn = "content"
	layoutData    layoutColumn = "data"
)

func (s store) saveLayout(ctx context.Context, slot string, column layoutColumn, value any) error {
	at := now(ctx)
	encoded := jsonColumn(value)

	return s.bumped(ctx, audited(ctx, auditLayout, slot, "", nil, func() error {
		_, _, err := model.UpdateOrCreate[LayoutRow](ctx, db.Values{"slot": slot},
			db.Values{string(column): encoded, "updated_at": at})

		return err
	}))
}

func (store) sharedBlock(ctx context.Context, id int64) (*SharedBlockRow, error) {
	return firstRow[SharedBlockRow](ctx, db.Table(tableSharedBlocks).WhereEq("id", id))
}

func (s store) insertSharedBlock(ctx context.Context, name, kind string, data map[string]any) (int64, error) {
	at := now(ctx)
	id, err := createRow[SharedBlockRow](ctx, db.Values{
		"name": name, "kind": kind, "data": jsonColumn(orEmptyMap(data)), "lock_version": 0,
		"created_at": at, "updated_at": at,
	})
	if err != nil {
		return 0, err
	}

	return id, s.bumped(ctx, auditCreated(ctx, auditSharedBlock, id, "", nil))
}

// updateSharedBlock saves name and data over the row at lockVersion; false
// when someone else saved it in between.
//
// New data is a change to every page the block is placed on, in the locales
// it reads differently in: their sitemap lastmod and dateModified move with it.
func (s store) updateSharedBlock(ctx context.Context, id, lockVersion int64, name string, data map[string]any) (bool, error) {
	changed := false
	var was any
	encoded := jsonColumn(orEmptyMap(data))
	err := audited(ctx, auditSharedBlock, id, "", nil, func() error {
		var err error
		changed, err = updateRow(ctx, id, db.Values{
			"name": name, "data": encoded, "lock_version": lockVersion + 1, "updated_at": now(ctx),
		}, func(b *SharedBlockRow) bool {
			was = orEmptyMap(asMap(decodeJSON(b.RawData)))

			return b.LockVersion == lockVersion
		})
		if err != nil || !changed || jsonColumn(was) == encoded {
			return err
		}
		languages, err := liveLanguages(ctx)
		if err != nil {
			return err
		}

		return s.touchPagesPlacing(ctx, id, changedValueLocales(was, decodeJSON(&encoded), languages), languages)
	})

	return changed, s.bumped(ctx, err)
}

// touchPagesPlacing moves the date of each page shared block id is placed on,
// for locales; none is a change no reader sees.
func (s store) touchPagesPlacing(ctx context.Context, id int64, locales []string, languages []LanguageRow) error {
	if len(locales) == 0 {
		return nil
	}
	placements, err := s.sharedPlacements(ctx)
	if err != nil {
		return err
	}
	at := now(ctx)
	for _, p := range placements {
		if p.Shared != id || p.PageID == 0 || p.Draft {
			continue
		}
		if err := s.touchPage(ctx, p.PageID, locales, languages, at); err != nil {
			return err
		}
	}

	return nil
}

func (s store) deleteSharedBlock(ctx context.Context, id int64) error {
	return s.bumped(ctx, audited(ctx, auditSharedBlock, id, "", nil, func() error {
		_, err := deleteRow[SharedBlockRow](ctx, id, nil)

		return err
	}))
}

// sharedPlacement is where a shared block is placed: a page (soft-deleted ones
// too) or a layout slot.
type sharedPlacement struct {
	Shared   int64
	PageID   int64
	PageName map[string]any
	Slot     string
	// Draft: only the page's draft places it, the site does not show it there.
	Draft bool
}

type contentScan struct {
	ID      int64   `db:"id"`
	Name    *string `db:"name"`
	Content *string `db:"content"`
}

// sharedPlacements scans pages, their drafts and layouts for shared refs.
func (s store) sharedPlacements(ctx context.Context) ([]sharedPlacement, error) {
	pages, err := db.Table(tablePages).Select("id", "name", "content").OrderBy("sort_order").OrderBy("id").Get[contentScan](ctx)
	if err != nil {
		return nil, err
	}
	drafts, err := db.Table(tablePageDrafts).Get[pageDraft](ctx)
	if err != nil {
		return nil, err
	}
	drafted := map[int64][]int64{}
	for _, d := range drafts {
		drafted[d.PageID] = sharedRefs(asList(asMap(decodeJSON(d.RawPayload))["content"]))
	}
	var out []sharedPlacement
	for _, page := range pages {
		name, placed := asMap(decodeJSON(page.Name)), sharedRefs(asList(decodeJSON(page.Content)))
		for _, shared := range placed {
			out = append(out, sharedPlacement{Shared: shared, PageID: page.ID, PageName: name})
		}
		for _, shared := range drafted[page.ID] {
			if !slices.Contains(placed, shared) {
				out = append(out, sharedPlacement{Shared: shared, PageID: page.ID, PageName: name, Draft: true})
			}
		}
	}
	layouts, err := s.layouts(ctx)
	if err != nil {
		return nil, err
	}
	for _, layout := range layouts {
		for _, shared := range sharedRefs(asList(decodeJSON(layout.RawContent))) {
			out = append(out, sharedPlacement{Shared: shared, Slot: layout.Slot})
		}
	}

	return out, nil
}

// sharedRefs are the distinct shared refs in a block list, in order.
func sharedRefs(content []any) []int64 {
	var out []int64
	seen := map[int64]bool{}
	for _, raw := range content {
		if id, ok := sharedRef(asMap(raw)); ok && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}

	return out
}

func (store) redirectByID(ctx context.Context, id int64) (*RedirectRow, error) {
	return firstRow[RedirectRow](ctx, db.Table(tableRedirects).WhereEq("id", id))
}

// redirectsFrom are every redirect from from, in any locale.
func (store) redirectsFrom(ctx context.Context, from string) ([]RedirectRow, error) {
	return db.Table(tableRedirects).WhereEq("from_path", from).OrderBy("id").Get[RedirectRow](ctx)
}

// redirectsFromAny are the redirects from any of froms, in any locale.
func (store) redirectsFromAny(ctx context.Context, froms []any) ([]RedirectRow, error) {
	return db.Table(tableRedirects).WhereIn("from_path", froms).OrderBy("id").Get[RedirectRow](ctx)
}

// saveRedirect inserts row (ID 0) or updates it; an editor's save clears is_auto.
func (store) saveRedirect(ctx context.Context, row RedirectRow) (int64, error) {
	at := now(ctx)
	values := db.Values{
		"locale": row.Locale, "from_path": row.FromPath, "to_path": row.ToPath,
		"status_code": row.StatusCode, "is_auto": row.IsAuto, "updated_at": at,
	}
	if row.ID == 0 {
		values["created_at"] = at
		id, err := createRow[RedirectRow](ctx, values)
		if err != nil {
			return 0, err
		}

		return id, auditCreated(ctx, auditRedirect, id, "", nil)
	}
	err := audited(ctx, auditRedirect, row.ID, "", nil, func() error {
		written, err := updateRow[RedirectRow](ctx, row.ID, values, nil)
		if err == nil && !written {
			// Deleted between the check and the write.
			return ErrNotFound
		}

		return err
	})
	if err != nil {
		return 0, err
	}

	return row.ID, nil
}

// redirectLocales are the distinct locales of the locale-specific redirects.
func (store) redirectLocales(ctx context.Context) ([]string, error) {
	return db.Table(tableRedirects).WhereNotNull("locale").Distinct().OrderBy("locale").Pluck[string](ctx, "locale")
}

// slugPathTaken reports a live page's slug at path in locale, any locale for
// nil. A trashed page keeps its path but 404s, so a redirect may take it.
func (store) slugPathTaken(ctx context.Context, locale *string, path string) (bool, error) {
	q := db.Table(tableSlugs).WhereEq("path", path).WhereExists(db.Table(tablePages).
		WhereColumn(tablePages+".id", "=", tableSlugs+".page_id").WhereNull(tablePages + ".deleted_at"))
	if locale != nil {
		q = q.WhereEq("locale", *locale)
	}

	return q.Exists(ctx)
}

func (store) deleteRedirect(ctx context.Context, id int64) error {
	return audited(ctx, auditRedirect, id, "", nil, func() error {
		_, err := deleteRow[RedirectRow](ctx, id, nil)

		return err
	})
}

// settingsMap is every stored setting, JSON-decoded; a value that fails to
// decode is left out.
func (s store) settingsMap(ctx context.Context) (map[string]any, error) {
	rows, err := s.settings(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, row := range rows {
		if row.Value == nil {
			out[row.Key] = nil

			continue
		}
		if v := decodeJSON(row.Value); v != nil || *row.Value == "null" {
			out[row.Key] = v
		}
	}

	return out, nil
}
