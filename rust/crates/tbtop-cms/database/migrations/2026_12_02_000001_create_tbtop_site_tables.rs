//! The site's tables in their current shape (PHP's 45 migrations folded into one; spike:
//! the five tables a page render reads).
use laravel::db::AnyTransaction;

pub async fn migrate(tx: &mut AnyTransaction<'_>) -> laravel::Result<()> {
    tx.schema()
        .create("tbtop_languages", |t| {
            t.id();
            t.string("name");
            t.string("locale").length(5).unique();
            t.string("og_locale").length(10).nullable();
            t.boolean("is_default").default(false);
            t.boolean("is_admin_active").default(false);
            t.boolean("is_frontend_active").default(false);
            t.integer("sort_order").unsigned().default(0);
            t.timestamps();
            t.soft_deletes();
        })
        .await?;
    tx.schema()
        .create("tbtop_pages", |t| {
            t.id();
            t.string("type").index();
            t.string("subtype").nullable().index();
            t.string("source_id").nullable();
            t.big_integer("parent_id").nullable();
            t.string("status").default("draft");
            t.timestamp("published_at").nullable();
            t.timestamp("unpublish_at").nullable();
            t.json("content").nullable();
            t.json("starter_blocks").nullable();
            t.json("fields").nullable();
            t.json("name").nullable();
            t.json("title").nullable();
            t.json("heading").nullable();
            t.json("summary").nullable();
            t.json("body").nullable();
            t.string("image").nullable();
            t.json("seo").nullable();
            t.boolean("is_indexable").default(true);
            t.boolean("is_system").default(false);
            t.string("system_key").nullable().unique();
            t.string("error_class").nullable().unique();
            t.integer("sort_order").unsigned().default(0);
            t.integer("lock_version").unsigned().default(0);
            t.string("created_by").nullable();
            t.string("updated_by").nullable();
            t.timestamps();
            t.soft_deletes();
            t.index(["parent_id", "sort_order"]);
        })
        .await?;
    tx.schema()
        .create("tbtop_page_slugs", |t| {
            t.id();
            t.big_integer("page_id");
            t.string("locale").length(5);
            t.string("slug").length(160);
            t.string("path").length(600);
            t.timestamps();
            t.unique(["page_id", "locale"]);
            t.unique(["locale", "path"]);
        })
        .await?;
    tx.schema()
        .create("tbtop_layouts", |t| {
            t.id();
            t.string("slot").unique();
            t.json("content").nullable();
            t.json("data").nullable();
            t.timestamps();
        })
        .await?;
    tx.schema()
        .create("tbtop_settings", |t| {
            t.id();
            t.string("key").unique();
            t.text("value").nullable();
            t.timestamps();
        })
        .await
}
