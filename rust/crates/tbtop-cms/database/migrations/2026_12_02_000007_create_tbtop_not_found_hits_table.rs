//! `tbtop_not_found_hits`: the 404 log, a row per locale and path, in the shape PHP's
//! migration leaves it. Skipped when the table is already there.
use laravel::db::AnyTransaction;

pub async fn migrate(tx: &mut AnyTransaction<'_>) -> laravel::Result<()> {
    if tx.schema().has_table("tbtop_not_found_hits").await? {
        return Ok(());
    }
    tx.schema()
        .create("tbtop_not_found_hits", |t| {
            t.id();
            // Empty, never null, when the locale cannot be told: a null would not dedupe.
            t.string("locale").length(5);
            t.text("path");
            // sha256 of `path`: MySQL cannot index an unbounded text column.
            t.char("path_hash").length(64);
            t.big_integer("hits").unsigned().default(1);
            t.string("last_referer").length(2048).nullable();
            t.string("last_user_agent").length(512).nullable();
            t.timestamp("first_seen_at");
            t.timestamp("last_seen_at");
            t.boolean("is_ignored").default(false);
            t.timestamps();
            t.unique(["locale", "path_hash"]);
            t.index(["last_seen_at"]);
            t.index(["is_ignored"]);
        })
        .await
}
