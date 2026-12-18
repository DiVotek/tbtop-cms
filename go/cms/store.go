package cms

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
)

// The cms tables.
const (
	tableLanguages     = "tbtop_languages"
	tablePages         = "tbtop_pages"
	tableSlugs         = "tbtop_page_slugs"
	tableLayouts       = "tbtop_layouts"
	tableSettings      = "tbtop_settings"
	tableRedirects     = "tbtop_redirects"
	tableSubmissions   = "tbtop_form_submissions"
	tableNotifications = "notifications"
	tableTokens        = "personal_access_tokens"
	tableEntries       = "tbtop_entries"
	tableNotFound      = "tbtop_not_found_hits"
	tableSharedBlocks  = "tbtop_shared_blocks"
	tableProfiles      = "tbtop_user_profiles"
	tableMedia         = "tbtop_media"
)

// PageRow is a tbtop_pages row.
type PageRow struct {
	ID      int64   `db:"id"`
	Type    string  `db:"type"`
	Subtype *string `db:"subtype"`
	// SourceID is the object a page of a [SourceBacked] type stands for.
	SourceID    *string    `db:"source_id"`
	ParentID    *int64     `db:"parent_id"`
	Status      string     `db:"status"`
	PublishedAt *time.Time `db:"published_at"`
	UnpublishAt *time.Time `db:"unpublish_at"`
	CreatedAt   *time.Time `db:"created_at"`
	UpdatedAt   *time.Time `db:"updated_at"`
	DeletedAt   *time.Time `db:"deleted_at"`
	IsIndexable bool       `db:"is_indexable"`
	// IsSystem marks home and the error pages: never reached through a parent
	// or a tree, never deleted.
	IsSystem  bool    `db:"is_system"`
	SystemKey *string `db:"system_key"`
	// ErrorClass is an error page's HTTP class (404, 5xx).
	ErrorClass  *string `db:"error_class"`
	SortOrder   int64   `db:"sort_order"`
	LockVersion int64   `db:"lock_version"`
	Image       *string `db:"image"`
	RawContent  *string `db:"content"`
	RawFields   *string `db:"fields"`
	RawName     *string `db:"name"`
	RawTitle    *string `db:"title"`
	RawHeading  *string `db:"heading"`
	RawSummary  *string `db:"summary"`
	RawBody     *string `db:"body"`
	RawSeo      *string `db:"seo"`
	// RawStarter is a category's starter blocks per new-child type.
	RawStarter *string `db:"starter_blocks"`
	CreatedBy  *string `db:"created_by"`
	UpdatedBy  *string `db:"updated_by"`
	// ExternalID is the page's id in the system an API client syncs from.
	ExternalID *string `db:"external_id"`

	decoded map[string]any
}

var pageColumns = []string{
	"id", "type", "subtype", "source_id", "parent_id", "status", "published_at", "unpublish_at", "created_at", "updated_at",
	"deleted_at", "is_indexable", "is_system", "system_key", "sort_order", "lock_version", "image", "content",
	"fields", "name", "title", "heading", "summary", "body", "seo", "starter_blocks", "created_by", "updated_by", "external_id",
}

// IsLive reports published, past published_at and before unpublish_at.
func (p *PageRow) IsLive(now time.Time) bool {
	return p.Status == "published" &&
		(p.PublishedAt == nil || !p.PublishedAt.After(now)) &&
		(p.UnpublishAt == nil || p.UnpublishAt.After(now))
}

// modifiedAt is when the page last changed for a reader: updated_at, or
// published_at once a scheduled publish that came later has passed, so a
// page never claims its last change from before it went live (sitemap
// lastmod, dateModified).
func (p *PageRow) modifiedAt(now time.Time) *time.Time {
	if p.PublishedAt != nil && !p.PublishedAt.After(now) && (p.UpdatedAt == nil || p.PublishedAt.After(*p.UpdatedAt)) {
		return p.PublishedAt
	}

	return p.UpdatedAt
}

// IsHome reports the site root at /, whose slug is always empty.
func (p *PageRow) IsHome() bool { return p.SystemKey != nil && *p.SystemKey == "home" }

// isService marks a system page the site needs and nobody writes as content:
// the cart, the error pages; not home.
func (p *PageRow) isService() bool { return p.IsSystem && !p.IsHome() }

func (p *PageRow) systemKey() string {
	if p.SystemKey == nil {
		return ""
	}

	return *p.SystemKey
}

func (p *PageRow) isErrorPage() bool { return strings.HasPrefix(p.systemKey(), "error_") }

func (p *PageRow) subtype() string {
	if p.Subtype == nil {
		return ""
	}

	return *p.Subtype
}

// pageJSONMu guards every PageRow's decoded cache: blocks resolve
// concurrently and share the rows the request read.
var pageJSONMu sync.Mutex

func (p *PageRow) json(column string) any {
	pageJSONMu.Lock()
	defer pageJSONMu.Unlock()
	if p.decoded == nil {
		p.decoded = map[string]any{}
	}
	if v, ok := p.decoded[column]; ok {
		return v
	}
	var raw *string
	switch column {
	case "content":
		raw = p.RawContent
	case "fields":
		raw = p.RawFields
	case "starter_blocks":
		raw = p.RawStarter
	case "name":
		raw = p.RawName
	case "title":
		raw = p.RawTitle
	case "heading":
		raw = p.RawHeading
	case "summary":
		raw = p.RawSummary
	case "body":
		raw = p.RawBody
	case "seo":
		raw = p.RawSeo
	}
	v := decodeJSON(raw)
	p.decoded[column] = v

	return v
}

// Translations is a translatable column's locale map ({"en": ...}); empty when unset.
func (p *PageRow) Translations(column string) map[string]any {
	if m := asMap(p.json(column)); m != nil {
		return m
	}

	return map[string]any{}
}

// Content is the stored block envelope list ({id, kind, active, sort, data}).
func (p *PageRow) Content() []any { return asList(p.json("content")) }

// Fields are the stored type fields.
func (p *PageRow) Fields() map[string]any { return asMap(p.json("fields")) }

// Seo is the stored seo blob.
func (p *PageRow) Seo() map[string]any { return asMap(p.json("seo")) }

// NameIn is the name in locale, else any filled one.
func (p *PageRow) NameIn(locale string) string {
	names := p.Translations("name")
	if s := asString(names[locale]); strings.TrimSpace(s) != "" {
		return s
	}
	for _, k := range sortedKeys(names) {
		if s := asString(names[k]); strings.TrimSpace(s) != "" {
			return s
		}
	}

	return ""
}

// LanguageRow is a tbtop_languages row.
type LanguageRow struct {
	ID       int64   `db:"id"`
	Name     string  `db:"name"`
	Locale   string  `db:"locale"`
	OgLocale *string `db:"og_locale"`
	// IsDefault marks the locale every lookup falls back to.
	IsDefault bool `db:"is_default"`
	// IsAdminActive: editable in the admin (a locale may be written before
	// the site shows it).
	IsAdminActive    bool       `db:"is_admin_active"`
	IsFrontendActive bool       `db:"is_frontend_active"`
	SortOrder        int64      `db:"sort_order"`
	CreatedAt        *time.Time `db:"created_at"`
	UpdatedAt        *time.Time `db:"updated_at"`
	// DeletedAt is set on a language in the trash.
	DeletedAt *time.Time `db:"deleted_at"`
}

// TableName is the model's table.
func (LanguageRow) TableName() string { return tableLanguages }

// LayoutRow is a tbtop_layouts row: a layout's own values (data) or a blocks
// area (content).
type LayoutRow struct {
	ID         int64      `db:"id"`
	Slot       string     `db:"slot"`
	RawContent *string    `db:"content"`
	RawData    *string    `db:"data"`
	CreatedAt  *time.Time `db:"created_at"`
	UpdatedAt  *time.Time `db:"updated_at"`
}

// TableName is the model's table.
func (LayoutRow) TableName() string { return tableLayouts }

// SlugRow is a tbtop_page_slugs row: the page's own segment and its full path.
type SlugRow struct {
	ID     int64  `db:"id"`
	PageID int64  `db:"page_id"`
	Locale string `db:"locale"`
	Slug   string `db:"slug"`
	Path   string `db:"path"`
}

// RedirectRow is a tbtop_redirects row: from_path to to_path (a path or an absolute URL).
type RedirectRow struct {
	ID int64 `db:"id"`
	// Locale nil applies to every locale.
	Locale     *string `db:"locale"`
	FromPath   string  `db:"from_path"`
	ToPath     string  `db:"to_path"`
	StatusCode int     `db:"status_code"`
	// IsAuto marks a redirect a slug change created rather than an editor.
	IsAuto bool `db:"is_auto"`
	// CreatedViaTokenID is the API token that created it: only that token may
	// delete it through the API.
	CreatedViaTokenID *int64     `db:"created_via_token_id"`
	CreatedBy         *string    `db:"created_by"`
	UpdatedBy         *string    `db:"updated_by"`
	CreatedAt         *time.Time `db:"created_at"`
	UpdatedAt         *time.Time `db:"updated_at"`
}

// MediaRow is a tbtop_media row of tbtop/admin's media library.
type MediaRow struct {
	ID       int64   `db:"id"`
	Disk     string  `db:"disk"`
	Path     string  `db:"path"`
	Mime     *string `db:"mime"`
	Alt      *string `db:"alt"`
	Width    *int64  `db:"width"`
	Height   *int64  `db:"height"`
	RawSizes *string `db:"sizes"`
}

// SharedBlockRow is a tbtop_shared_blocks row: block content placed by reference.
type SharedBlockRow struct {
	ID          int64      `db:"id"`
	Name        string     `db:"name"`
	Kind        string     `db:"kind"`
	RawData     *string    `db:"data"`
	LockVersion int64      `db:"lock_version"`
	CreatedAt   *time.Time `db:"created_at"`
	UpdatedAt   *time.Time `db:"updated_at"`
}

// TableName is the model's table.
func (SharedBlockRow) TableName() string { return tableSharedBlocks }

// TableName is the model's table.
func (RedirectRow) TableName() string { return tableRedirects }

// Data is what a page row stores under a block's data.
func (r SharedBlockRow) Data() map[string]any {
	if m := asMap(decodeJSON(r.RawData)); m != nil {
		return m
	}

	return map[string]any{}
}

// store reads and writes the cms tables on the context's connection.
// store reads and writes the cms tables; content is the cache its content
// writes move the version of.
type store struct{ content contentCache }

func now(ctx context.Context) time.Time { return date.Now(ctx).UTC().Truncate(time.Second) }

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// languages are the languages not in the trash, in their order, cached under
// the content version for the admin and the site alike: every language write
// moves it.
func (s store) languages(ctx context.Context) ([]LanguageRow, error) {
	return rememberContent(ctx, s.content, "languages", liveLanguages)
}

// liveLanguages are the languages read from the database, past the cache.
func liveLanguages(ctx context.Context) ([]LanguageRow, error) {
	return db.Table(tableLanguages).WhereNull("deleted_at").OrderBy("sort_order").OrderBy("id").Get[LanguageRow](ctx)
}

func (store) pageIDByPath(ctx context.Context, locale, path string) (int64, bool, error) {
	rows, err := db.Table(tableSlugs).WhereEq("locale", locale).WhereEq("path", path).Limit(1).Get[SlugRow](ctx)
	if err != nil || len(rows) == 0 {
		return 0, false, err
	}

	return rows[0].PageID, true, nil
}

// pageByPath is the page whose slug in locale is path, in one query; nil
// when none.
func (store) pageByPath(ctx context.Context, locale, path string) (*PageRow, error) {
	slug := db.Table(tableSlugs).Select("page_id").WhereEq("locale", locale).WhereEq("path", path)

	return firstRow[PageRow](ctx, pagesQuery().WhereIn("id", slug))
}

// firstRow is q's first row as T; nil when there is none.
func firstRow[T any](ctx context.Context, q *db.Query) (*T, error) {
	rows, err := q.Limit(1).Get[T](ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}

	return &rows[0], nil
}

func pagesQuery() *db.Query {
	return db.Table(tablePages).Select(pageColumns...).WhereNull("deleted_at")
}

func (store) page(ctx context.Context, id int64) (*PageRow, error) {
	return firstRow[PageRow](ctx, pagesQuery().WhereEq("id", id))
}

func (store) pages(ctx context.Context, ids []int64) ([]PageRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	return pagesQuery().WhereIn("id", ids).Get[PageRow](ctx)
}

func (store) children(ctx context.Context, parent int64) ([]PageRow, error) {
	return pagesQuery().WhereEq("parent_id", parent).OrderBy("sort_order").OrderBy("id").Get[PageRow](ctx)
}

// pageBySystemKey is the row behind a system page key, live or not; nil
// before it exists.
func (s store) pageBySystemKey(ctx context.Context, key string) (*PageRow, error) {
	id, ok, err := s.systemPageID(ctx, key)
	if err != nil || !ok {
		return nil, err
	}

	return s.page(ctx, id)
}

// systemPageID is the id of the page behind a system page key, from the
// key → id map cached with the content: a page write moves it.
func (s store) systemPageID(ctx context.Context, key string) (int64, bool, error) {
	ids, err := rememberContent(ctx, s.content, "system-page-ids", func(ctx context.Context) (map[string]int64, error) {
		rows, err := db.Table(tablePages).Select("id", "system_key").WhereNull("deleted_at").WhereNotNull("system_key").
			OrderBy("id").Get[systemKeyRow](ctx)
		out := make(map[string]int64, len(rows))
		for _, r := range rows {
			if _, taken := out[r.Key]; !taken {
				out[r.Key] = r.ID
			}
		}

		return out, err
	})
	id, ok := ids[key]

	return id, ok, err
}

type systemKeyRow struct {
	ID  int64  `db:"id"`
	Key string `db:"system_key"`
}

// indexablePages are live, indexable pages at now, by id: what the sitemap
// and llms.txt list.
func (s store) indexablePages(ctx context.Context, at time.Time) ([]PageRow, error) {
	rows, err := pagesQuery().WhereEq("status", "published").WhereEq("is_indexable", true).OrderBy("id").Get[PageRow](ctx)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(rows, func(p PageRow) bool { return !p.IsLive(at) }), nil
}

// paths are page_id → path in one locale.
func (store) paths(ctx context.Context, locale string, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.Table(tableSlugs).WhereEq("locale", locale).WhereIn("page_id", ids).Get[SlugRow](ctx)
	for _, r := range rows {
		out[r.PageID] = r.Path
	}

	return out, err
}

func (store) slugs(ctx context.Context, ids []int64) ([]SlugRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	return db.Table(tableSlugs).WhereIn("page_id", ids).OrderBy("id").Get[SlugRow](ctx)
}

// redirects are the redirects from from in locale and in any locale (at
// most one of each).
func (store) redirects(ctx context.Context, from, locale string) ([]RedirectRow, error) {
	return db.Table(tableRedirects).WhereEq("from_path", from).WhereGroup(func(q *db.Query) *db.Query {
		return q.WhereEq("locale", locale).OrWhereRaw("locale is null")
	}).Get[RedirectRow](ctx)
}

func (store) layouts(ctx context.Context) ([]LayoutRow, error) {
	return db.Table(tableLayouts).OrderBy("id").Get[LayoutRow](ctx)
}

type settingRow struct {
	Key   string  `db:"key"`
	Value *string `db:"value"`
}

// settings are tbtop_settings as (key, raw JSON value), in id order, cached
// under the content version for the admin and the site alike: every settings
// write moves it. Secrets stay sealed in the cache.
func (s store) settings(ctx context.Context) ([]settingRow, error) {
	return rememberContent(ctx, s.content, "settings", func(ctx context.Context) ([]settingRow, error) {
		return db.Table(tableSettings).Select("key", "value").OrderBy("id").Get[settingRow](ctx)
	})
}

// saveSettings upserts settings: key → value (JSON-encoded here).
func (s store) saveSettings(ctx context.Context, values map[string]any) error {
	if len(values) == 0 {
		return nil
	}
	at := now(ctx)
	// One model write per key: a host hears model.Created or model.Updated of
	// each key that changed.
	err := db.Transaction(ctx, func(ctx context.Context) error {
		for _, key := range sortedKeys(values) {
			raw, err := json.Marshal(values[key])
			if err != nil {
				return err
			}
			if _, _, err := model.UpdateOrCreate[SettingRow](ctx, db.Values{"key": key},
				db.Values{"value": string(raw), "updated_at": at}); err != nil {
				return err
			}
		}

		return nil
	})

	return s.bumped(ctx, err)
}

// forgetSettings deletes keys, so they read as never saved.
func (s store) forgetSettings(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		rows, err := model.Query[SettingRow]().WhereIn("key", keys).Get(ctx)
		for i := 0; err == nil && i < len(rows); i++ {
			err = model.Delete(ctx, &rows[i])
		}

		return err
	})

	return s.bumped(ctx, err)
}

func (store) media(ctx context.Context, ids []int64) ([]MediaRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	ok, err := hasTable(ctx, tableMedia)
	if err != nil || !ok {
		return nil, err
	}

	return db.Table(tableMedia).Select("id", "disk", "path", "mime", "alt", "width", "height", "sizes").
		WhereIn("id", ids).Get[MediaRow](ctx)
}

func (store) sharedBlocks(ctx context.Context) ([]SharedBlockRow, error) {
	return db.Table(tableSharedBlocks).OrderBy("name").OrderBy("id").Get[SharedBlockRow](ctx)
}

func hasTable(ctx context.Context, table string) (bool, error) { return schema.HasTable(ctx, table) }
