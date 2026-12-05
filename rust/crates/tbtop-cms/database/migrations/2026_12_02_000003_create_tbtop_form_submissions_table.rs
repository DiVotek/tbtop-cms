//! `tbtop_form_submissions`: what visitors sent through a form block, and where its delivery
//! and the team's handling stand.
use laravel::db::AnyTransaction;

pub async fn migrate(tx: &mut AnyTransaction<'_>) -> laravel::Result<()> {
    tx.schema()
        .create("tbtop_form_submissions", |t| {
            t.id();
            t.big_integer("page_id").nullable().index();
            t.string("block_id");
            t.string("kind");
            t.string("locale");
            t.json("payload");
            // A JSON column may reorder keys (MySQL): the submit order, kept beside it.
            t.json("payload_order").nullable();
            t.string("status");
            t.string("lead_status").default("new").index();
            t.text("error").nullable();
            t.timestamp("handled_at").nullable();
            t.timestamps();
        })
        .await
}
