use laravel::db::AnyTransaction;

/// The host's users (Laravel's default shape). The cms keeps who may use the panel in
/// `tbtop_user_profiles`, keyed by this table's `id`.
pub async fn migrate(tx: &mut AnyTransaction<'_>) -> laravel::Result<()> {
    tx.schema()
        .create("users", |table| {
            table.id();
            table.string("name");
            table.string("email").unique();
            table.timestamp("email_verified_at").nullable();
            table.string("password");
            table.remember_token();
            table.timestamps();
        })
        .await
}
