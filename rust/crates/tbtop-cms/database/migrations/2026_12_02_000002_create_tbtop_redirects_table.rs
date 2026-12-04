//! `tbtop_redirects`: a path no page answers sends the visitor on.
use laravel::db::AnyTransaction;

pub async fn migrate(tx: &mut AnyTransaction<'_>) -> laravel::Result<()> {
    tx.schema()
        .create("tbtop_redirects", |t| {
            t.id();
            t.string("locale").length(5).nullable();
            t.string("from_path").length(600);
            t.string("to_path").length(2048);
            t.integer("status_code").unsigned().default(301);
            t.boolean("is_auto").default(false);
            t.string("created_by").nullable();
            t.string("updated_by").nullable();
            t.unique(["locale", "from_path"]);
            t.timestamps();
        })
        .await
}
