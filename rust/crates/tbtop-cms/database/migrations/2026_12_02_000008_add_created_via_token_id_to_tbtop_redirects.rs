//! `tbtop_redirects.created_via_token_id`: the API token that created a redirect, the only
//! one that may delete it. Skipped when PHP's migration already added it.
use laravel::db::AnyTransaction;

pub async fn migrate(tx: &mut AnyTransaction<'_>) -> laravel::Result<()> {
    if tx.schema().has_column("tbtop_redirects", "created_via_token_id").await? {
        return Ok(());
    }
    tx.schema()
        .alter("tbtop_redirects", |t| {
            t.big_integer("created_via_token_id").unsigned().nullable();
        })
        .await
}
