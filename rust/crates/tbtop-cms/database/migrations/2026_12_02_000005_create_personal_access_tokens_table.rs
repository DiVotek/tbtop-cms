//! `personal_access_tokens`: the API's tokens, in the shape Laravel Sanctum keeps them, so a
//! database the PHP cms shares keeps its tokens. Skipped when the table is already there.
use laravel::db::AnyTransaction;

pub async fn migrate(tx: &mut AnyTransaction<'_>) -> laravel::Result<()> {
    if tx.schema().has_table("personal_access_tokens").await? {
        return Ok(());
    }
    tx.schema()
        .create("personal_access_tokens", |t| {
            t.id();
            t.morphs("tokenable");
            t.text("name");
            t.string("token").length(64).unique();
            t.text("abilities").nullable();
            t.timestamp("last_used_at").nullable();
            t.timestamp("expires_at").nullable().index();
            t.timestamps();
        })
        .await
}
