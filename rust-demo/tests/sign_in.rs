//! The panel behind the host's sign-in: guests go to the login page, the seeded admin gets
//! in, a user the cms never granted is refused at the door.

use laravel::testing::TestResponse;
use laravel::testing::prelude::*;
use serde_json::json;

async fn app() -> laravel::Application {
    let app = app::testing::create();
    app.command("migrate").await.assert_successful();
    app.command("db:seed").await.assert_successful();
    app
}

async fn sign_in(app: &laravel::Application, email: &str, password: &str) -> TestResponse {
    app.post("/admin/login/forms/login")
        .header("x-inertia", "true")
        .header("x-inertia-version", "1")
        .header("referer", "/admin/login")
        .json(json!({ "email": email, "password": password }))
        .await
}

#[tokio::test]
async fn guests_are_sent_to_the_login_page() {
    let app = app().await;
    app.get("/admin/cms/pages").await.assert_status(302).assert_header("location", "/admin/login");
}

#[tokio::test]
async fn the_seeded_admin_signs_in_and_a_user_without_access_is_refused() {
    let app = app().await;
    let admin = sign_in(&app, "admin@admin.com", "password").await;
    admin.assert_status(303).assert_header("location", "/admin");
    app.get("/admin/profile").with_cookies_from(&admin).await.assert_ok();

    app.command("cms:admin:create bob@site.test --name Bob --password secret123").await.assert_successful();
    app.command("cms:admin:revoke bob@site.test").await.assert_successful();
    let bob = sign_in(&app, "bob@site.test", "secret123").await;
    bob.assert_status(303).assert_header("location", "/admin/login");
    app.get("/admin/cms/pages")
        .with_cookies_from(&bob)
        .await
        .assert_status(302)
        .assert_header("location", "/admin/login");
}

#[tokio::test]
async fn signing_out_revokes_the_session_cookie_on_the_database_driver() {
    let app = app::testing::configure().with_envs([("SESSION_DRIVER", "database")]).create();
    app.command("migrate").await.assert_successful();
    app.command("db:seed").await.assert_successful();

    let admin = sign_in(&app, "admin@admin.com", "password").await;
    admin.assert_status(303).assert_header("location", "/admin");
    app.get("/admin/profile").with_cookies_from(&admin).await.assert_ok();

    app.post("/admin/logout").with_cookies_from(&admin).await.assert_status(302);

    // The cookie a thief copied before the sign-out no longer opens the panel.
    app.get("/admin/profile")
        .with_cookies_from(&admin)
        .await
        .assert_status(302)
        .assert_header("location", "/admin/login");
}
