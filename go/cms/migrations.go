package cms

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Migrations are the cms tables in the shape PHP's migrations leave them, so a
// database the PHP cms made works as is: a table (or column) that is already
// there is skipped.
func Migrations() []db.Migration {
	return []db.Migration{
		{Name: "2026_12_02_000001_create_tbtop_site_tables", Run: createSiteTables},
		{Name: "2026_12_02_000002_create_tbtop_redirects_table", Run: createRedirects},
		{Name: "2026_12_02_000003_create_tbtop_form_submissions_table", Run: createSubmissions},
		{Name: "2026_12_02_000004_create_tbtop_notification_tables", Run: createNotificationTables},
		{Name: "2026_12_02_000005_create_personal_access_tokens_table", Run: createTokens},
		{Name: "2026_12_02_000006_create_tbtop_entries_table", Run: createEntries},
		{Name: "2026_12_02_000007_create_tbtop_not_found_hits_table", Run: createNotFound},
		{Name: "2026_12_02_000008_add_created_via_token_id_to_tbtop_redirects", Run: addRedirectToken},
		{Name: "2026_12_02_000009_create_tbtop_shared_blocks_table", Run: createSharedBlocks},
		{Name: "2026_12_02_000010_create_tbtop_user_profiles_table", Run: createProfiles},
	}
}

// createIfMissing creates table unless it is there already.
func createIfMissing(ctx context.Context, table string, define func(t *schema.Blueprint)) error {
	exists, err := schema.HasTable(ctx, table)
	if err != nil || exists {
		return err
	}

	return schema.Create(ctx, table, define)
}

func createSiteTables(ctx context.Context) error {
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
			t.String("created_by").Nullable()
			t.String("updated_by").Nullable()
			t.Timestamps()
			t.SoftDeletes()
			t.Index("parent_id", "sort_order")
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

func createRedirects(ctx context.Context) error {
	return createIfMissing(ctx, tableRedirects, func(t *schema.Blueprint) {
		t.ID()
		t.String("locale").Length(5).Nullable()
		t.String("from_path").Length(600)
		t.String("to_path").Length(2048)
		t.Integer("status_code").Unsigned().Default(301)
		t.Boolean("is_auto").Default(false)
		t.String("created_by").Nullable()
		t.String("updated_by").Nullable()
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

func createNotificationTables(ctx context.Context) error {
	err := createIfMissing(ctx, tableNotifyLog, func(t *schema.Blueprint) {
		t.ID()
		t.String("type").Index()
		t.String("channel")
		t.String("audience")
		t.String("recipient")
		t.String("locale")
		t.String("status").Index()
		t.Text("error").Nullable()
		t.Timestamp("sent_at").Nullable()
		t.Timestamps()
	})
	if err != nil {
		return err
	}

	return createIfMissing(ctx, tableBell, func(t *schema.Blueprint) {
		t.String("id").Primary()
		t.String("user_id").Nullable().Index()
		t.String("title")
		t.Text("body").Nullable()
		t.JSON("actions").Nullable()
		t.Timestamp("read_at").Nullable()
		t.Timestamps()
	})
}

// createTokens is the API's tokens table in the shape Laravel Sanctum keeps
// it, so a database the PHP cms shares keeps its tokens.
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

func addRedirectToken(ctx context.Context) error {
	exists, err := schema.HasColumn(ctx, tableRedirects, "created_via_token_id")
	if err != nil || exists {
		return err
	}

	return schema.Alter(ctx, tableRedirects, func(t *schema.Blueprint) {
		t.BigInteger("created_via_token_id").Unsigned().Nullable()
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
// the first one the owner). user_id is a string so a host's integer and uuid
// keys both fit.
func createProfiles(ctx context.Context) error {
	return createIfMissing(ctx, tableProfiles, func(t *schema.Blueprint) {
		t.ID()
		t.String("user_id").Unique()
		t.Boolean("is_owner").Default(false)
		t.String("locale").Nullable()
		t.String("avatar_media_id").Nullable()
		t.String("display_name").Nullable()
		t.Timestamps()
	})
}
