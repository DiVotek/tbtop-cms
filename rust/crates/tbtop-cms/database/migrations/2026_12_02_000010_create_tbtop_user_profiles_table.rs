//! `tbtop_user_profiles`: who of the host's users may use the cms admin (a row each, the
//! first one the owner), in the shape PHP's migrations leave it. `user_id` is a string so a
//! host's integer and uuid keys both fit. Skipped when the table is already there.
use laravel::db::AnyTransaction;

pub async fn migrate(tx: &mut AnyTransaction<'_>) -> laravel::Result<()> {
    if tx.schema().has_table("tbtop_user_profiles").await? {
        return Ok(());
    }
    tx.schema()
        .create("tbtop_user_profiles", |t| {
            t.id();
            t.string("user_id").unique();
            t.boolean("is_owner").default(false);
            t.string("locale").nullable();
            t.string("avatar_media_id").nullable();
            t.string("display_name").nullable();
            t.timestamps();
        })
        .await
}
