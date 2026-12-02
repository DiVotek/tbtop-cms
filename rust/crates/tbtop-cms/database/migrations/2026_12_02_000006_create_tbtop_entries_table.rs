//! `tbtop_entries`: collection entries, in the shape PHP's migration leaves them. Skipped
//! when the table is already there.
use laravel::db::AnyTransaction;

pub async fn migrate(tx: &mut AnyTransaction<'_>) -> laravel::Result<()> {
    if tx.schema().has_table("tbtop_entries").await? {
        return Ok(());
    }
    tx.schema()
        .create("tbtop_entries", |t| {
            t.id();
            t.string("collection").length(64);
            t.json("data");
            t.string("title").default("");
            t.string("status").length(16).default("draft");
            t.integer("sort_order").default(0);
            t.integer("lock_version").unsigned().default(0);
            t.timestamps();
            t.index(["collection", "sort_order"]);
        })
        .await
}
