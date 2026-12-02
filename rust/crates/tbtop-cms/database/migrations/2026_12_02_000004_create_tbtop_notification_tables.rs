//! `tbtop_notification_log`: every notification to every recipient on every channel, and how
//! it went. `tbtop_bell_notifications`: the admin header bell's entries.
use laravel::db::AnyTransaction;

pub async fn migrate(tx: &mut AnyTransaction<'_>) -> laravel::Result<()> {
    tx.schema()
        .create("tbtop_notification_log", |t| {
            t.id();
            t.string("type").index();
            t.string("channel");
            t.string("audience");
            t.string("recipient");
            t.string("locale");
            t.string("status").index();
            t.text("error").nullable();
            t.timestamp("sent_at").nullable();
            t.timestamps();
        })
        .await?;
    tx.schema()
        .create("tbtop_bell_notifications", |t| {
            t.string("id").primary();
            t.string("user_id").nullable().index();
            t.string("title");
            t.text("body").nullable();
            t.json("actions").nullable();
            t.timestamp("read_at").nullable();
            t.timestamps();
        })
        .await
}
