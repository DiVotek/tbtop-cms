//! `tbtop_shared_blocks`: block content placed by reference in pages and layouts, in the shape
//! PHP's migrations leave it. Skipped when the table is already there.
use laravel::db::AnyTransaction;

pub async fn migrate(tx: &mut AnyTransaction<'_>) -> laravel::Result<()> {
    if tx.schema().has_table("tbtop_shared_blocks").await? {
        return Ok(());
    }
    tx.schema()
        .create("tbtop_shared_blocks", |t| {
            t.id();
            t.string("name");
            t.string("kind");
            // What a page row stores under `data`: it flattens and resolves the same way.
            t.json("data");
            t.integer("lock_version").unsigned().default(0);
            t.timestamps();
            t.index(["kind"]);
        })
        .await
}
