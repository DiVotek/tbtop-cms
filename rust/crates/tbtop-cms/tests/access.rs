//! Who may use the cms admin: a signed-in host user needs a profile row; the first admin is
//! the owner and keeps access; `cms:admin:*` work on the host's `users` table.

mod support;

use laravel::db;
use laravel::testing::prelude::*;
use support::{editor, stranger};
use tbtop_cms::access::Revoked;
use tbtop_cms::store::MemoryStore;

async fn app() -> (laravel::Application, tbtop_cms::Site) {
    support::app(MemoryStore { languages: vec![support::language()].into(), ..MemoryStore::default() }, |_| {}).await
}

#[tokio::test]
async fn a_signed_in_user_without_access_gets_a_403() {
    let (app, site) = app().await;
    app.get("/cp/cms/redirects").acting_as(&stranger()).await.assert_status(403);
    app.get("/cp/cms/redirects").acting_as(&editor()).await.assert_ok();
    app.get("/cp/cms/redirects").await.assert_status(302).assert_header("location", "/cp/login");

    assert_eq!(site.grant_admin("2", 0).await.unwrap(), Some(false), "the editor is already the owner");
    app.get("/cp/cms/redirects").acting_as(&stranger()).await.assert_ok();
}

#[tokio::test]
async fn the_owner_keeps_access_and_others_can_lose_it() {
    let (_, site) = app().await;
    site.grant_admin("2", 0).await.unwrap();
    assert_eq!(site.grant_admin("2", 0).await.unwrap(), None, "granted once");
    assert_eq!(site.revoke_admin("1").await.unwrap(), Revoked::Owner);
    assert_eq!(site.revoke_admin("2").await.unwrap(), Revoked::Revoked);
    assert_eq!(site.revoke_admin("2").await.unwrap(), Revoked::NotAdmin);
    assert!(site.is_admin("1").await.unwrap());
    assert!(!site.is_admin("2").await.unwrap());
}

#[tokio::test]
async fn the_admin_commands_work_on_the_hosts_users_table() {
    let (app, site) = app().await;
    app.scope(async || {
        db::query!("create table users (id integer primary key autoincrement, name varchar not null, email varchar not null unique, password varchar not null, remember_token varchar, created_at datetime, updated_at datetime)")
            .statement()
            .await
            .unwrap();
        // Id 1 is the editor, the owner the test app grants.
        db::query!("insert into users (name, email, password) values ('Ed', 'ed@site.test', 'x')").statement().await.unwrap();
    })
    .await;

    app.command("cms:admin:create nobody").await.assert_exit_code(1);
    app.command("cms:admin:create new@site.test --name=New --password=short").await.assert_exit_code(1);
    app.command("cms:admin:create new@site.test --name=New --password=long-enough").await.assert_exit_code(0);
    let id: i64 = app
        .scope(async || {
            #[derive(db::FromRow)]
            struct Row {
                id: i64,
                name: String,
            }
            let row: Row = db::table("users")
                .select(["id", "name"])
                .filter(db::col("email").eq("new@site.test"))
                .first()
                .await
                .unwrap()
                .unwrap();
            assert_eq!(row.name, "New");
            row.id
        })
        .await;
    assert!(site.is_admin(&id.to_string()).await.unwrap());

    app.command("cms:admin:revoke new@site.test").await.assert_exit_code(0);
    assert!(!site.is_admin(&id.to_string()).await.unwrap());
    app.command("cms:admin:grant new@site.test").await.assert_exit_code(0);
    app.command("cms:admin:grant ghost@site.test").await.assert_exit_code(1);
}
