package cms

import (
	"context"
	"fmt"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	"go.laravel.com/schema"

	"github.com/DiVotek/tbtop-cms/go/activitylog"
)

// Migrations are the cms tables: a table (or column) that is already there is
// skipped. The user columns (created_by, updated_by, user_id) take the
// key shape of Config.UserKey.
func (c *CMS) Migrations() []db.Migration {
	key := c.cfg.UserKey

	list := []db.Migration{
		{Name: "2026_12_02_000001_create_tbtop_site_tables", Run: func(ctx context.Context) error { return createSiteTables(ctx, key) }},
		{Name: "2026_12_02_000002_create_tbtop_redirects_table", Run: func(ctx context.Context) error { return createRedirects(ctx, key) }},
		{Name: "2026_12_02_000003_create_tbtop_form_submissions_table", Run: createSubmissions},
		{Name: "2026_12_02_000005_create_personal_access_tokens_table", Run: createTokens},
		{Name: "2026_12_02_000006_create_tbtop_entries_table", Run: createEntries},
		{Name: "2026_12_02_000007_create_tbtop_not_found_hits_table", Run: createNotFound},
		{Name: "2026_12_02_000008_add_created_via_token_id_to_tbtop_redirects", Run: addRedirectToken},
		{Name: "2026_12_02_000009_create_tbtop_shared_blocks_table", Run: createSharedBlocks},
		{Name: "2026_12_02_000010_create_tbtop_user_profiles_table", Run: func(ctx context.Context) error {
			return createProfiles(ctx, key, c.cfg.UsersTable)
		}},
		{Name: "2026_12_03_000001_create_tbtop_page_revisions_table", Run: func(ctx context.Context) error {
			return createPageRevisions(ctx, key)
		}},
		{Name: "2026_12_03_000002_create_tbtop_page_refs_table", Run: createPageRefs},
		{Name: "2026_12_03_000010_create_tbtop_media_tables", Run: createMediaTables},
		{Name: "2026_12_03_000020_create_notifications_table", Run: func(ctx context.Context) error {
			return createNotifications(ctx, key)
		}},
		// The audit log, spatie's activity_log.
		{Name: "2026_12_03_000030_create_activity_log_table", Run: func(ctx context.Context) error {
			return activitylog.CreateTable(ctx, activitylog.Table())
		}},
		{Name: "2026_12_03_000040_create_tbtop_seo_audit_snapshots_table", Run: createSeoSnapshots},
		{Name: "2026_12_03_000050_allow_negative_sort_order_and_exact_paths", Run: allowNegativeSortOrderAndExactPaths},
		{Name: "2026_12_04_000001_unique_source_page_per_object", Run: uniqueSourcePagePerObject},
		// tbtop/admin's media key column, which Panel.AddMedia's Key lives in.
		{Name: "2026_12_04_000002_add_source_key_to_tbtop_media", Run: admin.MediaKeyMigration.Run},
		{Name: "2026_12_07_000001_add_external_id_to_tbtop_pages", Run: addPageExternalID},
		{Name: "2026_12_14_000001_create_tbtop_sources_table", Run: createSources},
		{Name: "2026_12_16_000001_create_tbtop_telegram_links_table", Run: func(ctx context.Context) error {
			return createTelegramLinks(ctx, key, c.cfg.UsersTable)
		}},
		{Name: "2026_12_16_000002_add_notifications_to_tbtop_user_profiles", Run: addProfileNotifications},
		{Name: "2026_12_18_000001_create_tbtop_indexnow_urls_table", Run: createIndexNow},
		{Name: "2026_12_18_000002_repair_api_richtext_states", Run: repairRichtextStates},
		{Name: "2026_12_24_000001_add_unchanged_since_to_tbtop_pages", Run: addPageUnchangedSince},
		{Name: "2026_12_24_000002_decode_redirect_paths", Run: decodeRedirectPaths},
		{Name: "2026_12_24_000003_add_deleted_at_to_tbtop_entries", Run: addEntryTrash},
	}
	if c.cfg.Webhooks {
		list = append(list, db.Migration{Name: "2026_12_07_000002_create_tbtop_webhook_tables", Run: createWebhookTables})
	}
	if c.cfg.SiteCode.Enabled {
		list = append(list, db.Migration{Name: "2026_12_21_000001_create_tbtop_site_files_tables", Run: createSiteFiles})
	}

	return list
}

// allowNegativeSortOrderAndExactPaths is for MySQL and MariaDB only (SQLite and
// Postgres already behave this way). sort_order was unsigned, so a strict
// server refused the -1 that lifts a page or a language above the rest; the
// default collations ignore case and accents, so /ABOUT served /about and
// unique(locale, from_path) refused "Old" beside "old". Both only loosen what
// the columns accept, so existing rows pass.
func allowNegativeSortOrderAndExactPaths(ctx context.Context) error {
	if d := db.From(ctx).Dialect(); d != db.MySQL && d != db.MariaDB {
		return nil
	}
	for _, table := range []string{tablePages, tableLanguages} {
		if err := schema.Alter(ctx, table, func(t *schema.Blueprint) {
			t.Integer("sort_order").Default(0).Change()
		}); err != nil {
			return err
		}
	}
	for _, c := range []struct{ table, column string }{{tableSlugs, "path"}, {tableRedirects, "from_path"}} {
		if err := schema.Alter(ctx, c.table, func(t *schema.Blueprint) {
			t.String(c.column).Length(600).Charset("utf8mb4").Collation("utf8mb4_bin").Change()
		}); err != nil {
			return err
		}
	}

	return nil
}

// uniqueSourcePagePerObject makes (type, source_id) unique, so two syncs
// racing through SourcePages.Ensure cannot write two pages of one object:
// the second insert fails and Ensure takes the page the first one wrote.
// Content pages (source_id null) are not constrained. A database that
// already holds two pages of one object (a trashed one included) stops the
// migration with their ids: which one stays is the host's call, so it
// force-deletes the others or clears their source_id and migrates again.
func uniqueSourcePagePerObject(ctx context.Context) error {
	if done, err := schema.HasUnique(ctx, tablePages, "type", "source_id"); err != nil || done {
		return err
	}
	dupes, err := db.Table(tablePages).Select("type", "source_id").WhereNotNull("source_id").
		GroupBy("type", "source_id").HavingRaw("count(*) > 1").OrderBy("type").OrderBy("source_id").
		Get[struct {
		Type     string `db:"type"`
		SourceID string `db:"source_id"`
	}](ctx)
	if err != nil {
		return err
	}
	if len(dupes) > 0 {
		list := make([]string, 0, len(dupes))
		for _, d := range dupes {
			ids, err := db.Table(tablePages).WhereEq("type", d.Type).WhereEq("source_id", d.SourceID).OrderBy("id").Pluck[int64](ctx, "id")
			if err != nil {
				return err
			}
			list = append(list, fmt.Sprintf("%s %q: pages %v", d.Type, d.SourceID, ids))
		}

		return fmt.Errorf("cms: %s holds more than one page per source object; keep one of each (force-delete the others or clear their source_id) and migrate again: %s",
			tablePages, strings.Join(list, "; "))
	}
	indexes, err := schema.Indexes(ctx, tablePages)
	if err != nil {
		return err
	}

	return schema.Alter(ctx, tablePages, func(t *schema.Blueprint) {
		for _, ix := range indexes {
			if !ix.Unique && !ix.Primary && len(ix.Columns) == 2 && ix.Columns[0] == "type" && ix.Columns[1] == "source_id" {
				t.DropIndex(ix.Name)
			}
		}
		t.Unique("type", "source_id")
	})
}

// createIfMissing creates table unless it is there already.
func createIfMissing(ctx context.Context, table string, define func(t *schema.Blueprint)) error {
	exists, err := schema.HasTable(ctx, table)
	if err != nil || exists {
		return err
	}

	return schema.Create(ctx, table, define)
}

// userKeyColumn adds a column holding a host user's key, in key's shape.
func userKeyColumn(t *schema.Blueprint, key UserKey, name string) *db.Column {
	switch key {
	case UserKeyUUID:
		return t.UUID(name)
	case UserKeyULID:
		return t.ULID(name)
	}

	return t.BigInteger(name).Unsigned()
}

func createSiteTables(ctx context.Context, key UserKey) error {
	steps := []struct {
		table  string
		define func(t *schema.Blueprint)
	}{
		{tableLanguages, func(t *schema.Blueprint) {
			t.ID()
			t.String("name")
			t.String("locale").Length(5).Unique()
			t.String("og_locale").Length(10).Nullable()
			t.Boolean("is_default").Default(false)
			t.Boolean("is_admin_active").Default(false)
			t.Boolean("is_frontend_active").Default(false)
			t.Integer("sort_order").Unsigned().Default(0)
			t.Timestamps()
			t.SoftDeletes()
		}},
		{tablePages, func(t *schema.Blueprint) {
			t.ID()
			t.String("type").Index()
			t.String("subtype").Nullable().Index()
			t.String("source_id").Nullable()
			t.BigInteger("parent_id").Nullable()
			t.String("status").Default("draft")
			t.Timestamp("published_at").Nullable()
			t.Timestamp("unpublish_at").Nullable()
			for _, c := range []string{"content", "starter_blocks", "fields", "name", "title", "heading", "summary", "body"} {
				t.JSON(c).Nullable()
			}
			t.String("image").Nullable()
			t.JSON("seo").Nullable()
			t.Boolean("is_indexable").Default(true)
			t.Boolean("is_system").Default(false)
			t.String("system_key").Nullable().Unique()
			t.String("error_class").Nullable().Unique()
			t.Integer("sort_order").Unsigned().Default(0)
			t.Integer("lock_version").Unsigned().Default(0)
			userKeyColumn(t, key, "created_by").Nullable()
			userKeyColumn(t, key, "updated_by").Nullable()
			t.Timestamps()
			t.SoftDeletes()
			t.Index("parent_id", "sort_order")
			t.Index("type", "source_id")
		}},
		{tableSlugs, func(t *schema.Blueprint) {
			t.ID()
			t.BigInteger("page_id")
			t.String("locale").Length(5)
			t.String("slug").Length(160)
			t.String("path").Length(600)
			t.Timestamps()
			t.Unique("page_id", "locale")
			t.Unique("locale", "path")
		}},
		{tableLayouts, func(t *schema.Blueprint) {
			t.ID()
			t.String("slot").Unique()
			t.JSON("content").Nullable()
			t.JSON("data").Nullable()
			t.Timestamps()
		}},
		{tableSettings, func(t *schema.Blueprint) {
			t.ID()
			t.String("key").Unique()
			t.Text("value").Nullable()
			t.Timestamps()
		}},
	}
	for _, step := range steps {
		if err := createIfMissing(ctx, step.table, step.define); err != nil {
			return err
		}
	}

	return nil
}

func createRedirects(ctx context.Context, key UserKey) error {
	return createIfMissing(ctx, tableRedirects, func(t *schema.Blueprint) {
		t.ID()
		t.String("locale").Length(5).Nullable()
		t.String("from_path").Length(600)
		t.String("to_path").Length(2048)
		t.Integer("status_code").Unsigned().Default(301)
		t.Boolean("is_auto").Default(false)
		userKeyColumn(t, key, "created_by").Nullable()
		userKeyColumn(t, key, "updated_by").Nullable()
		t.Unique("locale", "from_path")
		t.Timestamps()
	})
}

func createSubmissions(ctx context.Context) error {
	return createIfMissing(ctx, tableSubmissions, func(t *schema.Blueprint) {
		t.ID()
		t.BigInteger("page_id").Nullable().Index()
		t.String("block_id")
		t.String("kind")
		t.String("locale")
		t.JSON("payload")
		// A JSON column may reorder keys (MySQL): the submit order, kept beside it.
		t.JSON("payload_order").Nullable()
		t.String("status")
		t.String("lead_status").Default("new").Index()
		t.Text("error").Nullable()
		t.Timestamp("handled_at").Nullable()
		t.Timestamps()
	})
}

// createTokens is the API's tokens table in the shape Laravel Sanctum keeps
// it.
func createTokens(ctx context.Context) error {
	return createIfMissing(ctx, tableTokens, func(t *schema.Blueprint) {
		t.ID()
		t.Morphs("tokenable")
		t.Text("name")
		t.String("token").Length(64).Unique()
		t.Text("abilities").Nullable()
		t.Timestamp("last_used_at").Nullable()
		t.Timestamp("expires_at").Nullable().Index()
		t.Timestamps()
	})
}

func createEntries(ctx context.Context) error {
	return createIfMissing(ctx, tableEntries, func(t *schema.Blueprint) {
		t.ID()
		t.String("collection").Length(64)
		t.JSON("data")
		t.String("title").Default("")
		t.String("status").Length(16).Default("draft")
		t.Integer("sort_order").Default(0)
		t.Integer("lock_version").Unsigned().Default(0)
		t.Timestamps()
		t.Index("collection", "sort_order")
	})
}

func createNotFound(ctx context.Context) error {
	return createIfMissing(ctx, tableNotFound, func(t *schema.Blueprint) {
		t.ID()
		// Empty, never null, when the locale cannot be told: a null would not dedupe.
		t.String("locale").Length(5)
		t.Text("path")
		// sha256 of path: MySQL cannot index an unbounded text column.
		t.Char("path_hash").Length(64)
		t.BigInteger("hits").Unsigned().Default(1)
		t.String("last_referer").Length(2048).Nullable()
		t.String("last_user_agent").Length(512).Nullable()
		t.Timestamp("first_seen_at")
		t.Timestamp("last_seen_at")
		t.Boolean("is_ignored").Default(false)
		t.Timestamps()
		t.Unique("locale", "path_hash")
		t.Index("last_seen_at")
		t.Index("is_ignored")
	})
}

// addPageExternalID: the id a page has in the system an API client syncs
// from, unique, so a POST repeated with it finds the page it made.
func addPageExternalID(ctx context.Context) error {
	exists, err := schema.HasColumn(ctx, tablePages, "external_id")
	if err != nil || exists {
		return err
	}

	return schema.Alter(ctx, tablePages, func(t *schema.Blueprint) {
		t.String("external_id").Length(191).Nullable().Unique()
	})
}

func addRedirectToken(ctx context.Context) error {
	exists, err := schema.HasColumn(ctx, tableRedirects, "created_via_token_id")
	if err != nil || exists {
		return err
	}

	return schema.Alter(ctx, tableRedirects, func(t *schema.Blueprint) {
		t.BigInteger("created_via_token_id").Unsigned().Nullable().Index()
	})
}

func createSharedBlocks(ctx context.Context) error {
	return createIfMissing(ctx, tableSharedBlocks, func(t *schema.Blueprint) {
		t.ID()
		t.String("name")
		t.String("kind")
		// What a page row stores under data: it flattens and resolves the same way.
		t.JSON("data")
		t.Integer("lock_version").Unsigned().Default(0)
		t.Timestamps()
		t.Index("kind")
	})
}

// createProfiles: who of the host's users may use the cms admin (a row each,
// the first one the owner). The row goes with its user: a reused id never
// inherits admin access.
func createProfiles(ctx context.Context, key UserKey, users string) error {
	return createIfMissing(ctx, tableProfiles, func(t *schema.Blueprint) {
		t.ID()
		userKeyColumn(t, key, "user_id").Unique()
		t.Foreign("user_id").References(users, "id").CascadeOnDelete()
		t.Boolean("is_owner").Default(false)
		t.String("locale").Nullable()
		t.String("avatar_media_id").Nullable()
		t.String("display_name").Nullable()
		t.Timestamps()
	})
}

// createNotifications is Laravel's notifications table, the admin bell's:
// notifiable_id takes the host's user key shape. A host's own table is left as
// it is.
func createNotifications(ctx context.Context, key UserKey) error {
	return createIfMissing(ctx, tableNotifications, func(t *schema.Blueprint) {
		t.UUID("id").Primary()
		t.String("type")
		t.String("notifiable_type")
		userKeyColumn(t, key, "notifiable_id")
		t.Index("notifiable_type", "notifiable_id")
		t.Text("data")
		t.Timestamp("read_at").Nullable()
		t.Timestamps()
	})
}
