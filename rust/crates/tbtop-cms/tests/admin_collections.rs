//! The Collections admin inside a panel: the "New" modal's fields go through their field
//! types like the entry editor's, and the `collection` field's picker sits under the panel's
//! prefix behind its sign-in.

use std::sync::Arc;

use laravel::auth::{Authenticatable, RememberToken, UserProvider};
use laravel::hash::PasswordHash;
use laravel::testing::prelude::*;
use serde_json::{Value, json};
use tbtop_admin::prelude::{AuthUser, PanelConfig, TabletopAdmin, TabletopServiceProvider};
use tbtop_cms::admin::CmsAdmin;
use tbtop_cms::prelude::*;
use tbtop_cms::registry::Discover;
use tbtop_cms::store::{EntryRow, LanguageRow, MemoryStore, PageRow};
use tbtop_cms::{CmsServiceProvider, Site, SiteConfig};

#[derive(Default)]
struct Reviews;

impl Collection for Reviews {
    fn label(&self) -> &str {
        "Reviews"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("author"), pages("about"), link("more"), collection("seeAlso", "reviews")]
    }
}

#[derive(Clone, Debug, Authenticatable)]
struct User {
    id: u64,
    name: String,
    email: String,
    password: Option<PasswordHash>,
    remember_token: Option<RememberToken>,
}

fn editor() -> User {
    User { id: 1, name: "Ed".into(), email: "ed@site.test".into(), password: None, remember_token: None }
}

/// No stored users: the tests sign in with `acting_as`.
#[derive(Default)]
struct NoUsers;

impl UserProvider for NoUsers {
    type User = User;

    async fn find(&self, _id: &u64) -> laravel::Result<Option<User>> {
        Ok(None)
    }

    async fn find_for_login(&self, _email: &str) -> laravel::Result<Option<User>> {
        Ok(None)
    }

    async fn update_password(&self, _user: &User, _password: &PasswordHash) -> laravel::Result<()> {
        Ok(())
    }

    async fn update_remember_token(&self, _user: &User, _token: &str) -> laravel::Result<()> {
        Ok(())
    }
}

fn entry(id: i64, title: &str, status: &str) -> EntryRow {
    EntryRow {
        id,
        collection: "reviews".into(),
        data: json!({ "author": title }).as_object().unwrap().clone(),
        title: title.into(),
        status: status.into(),
        ..EntryRow::default()
    }
}

fn store() -> MemoryStore {
    MemoryStore {
        languages: vec![LanguageRow {
            name: "English".into(),
            locale: "en".into(),
            og_locale: None,
            is_default: true,
            is_admin_active: true,
            is_frontend_active: true,
        }],
        pages: vec![PageRow {
            id: 5,
            page_type: "page".into(),
            status: "published".into(),
            name: Some(json!({ "en": "Services" })),
            ..PageRow::default()
        }]
        .into(),
        entries: vec![entry(1, "Bo", EntryRow::PUBLISHED), entry(2, "Cy", EntryRow::DRAFT)].into(),
        ..MemoryStore::default()
    }
}

/// An application with the cms panel at `/cp`, signed-in only.
async fn app() -> (laravel::Application, Site) {
    let _ = tracing_subscriber::fmt().with_test_writer().try_init();
    let cms = CmsServiceProvider::with_store(
        SiteConfig::default(),
        Arc::new(store()),
        &Discover::Crates(vec!["tbtop_cms".into()]),
    );
    cms.site().registries.collections.register("reviews", Reviews).unwrap();
    let site = cms.site().clone();
    let panel = TabletopAdmin::in_memory(PanelConfig::new("cp", "/cp").require_auth("/cp/login")).cms(cms.site());
    let admin = TabletopServiceProvider::new(panel).auth(|u: &User| AuthUser::new(u.id.to_string(), &u.name, &u.email));
    let app = laravel::Application::configure()
        .for_testing(env!("CARGO_MANIFEST_DIR"))
        // The cms tables plan their SQL on the page; the entries come from the memory store.
        .with_env("DB_CONNECTION", "sqlite")
        .with_env("DATABASE_URL", "sqlite::memory:")
        .with_env("DB_MAX_CONNECTIONS", "1")
        .with_services(|app| {
            app.instance_as(Arc::new(NoUsers));
        })
        .with_auth(|auth, _| {
            auth.session::<NoUsers>();
        })
        .with_providers(move |providers| {
            providers.add(admin);
            providers.add(cms);
        })
        .create();
    app.command("migrate").await;
    (app, site)
}

/// The first node under `node` whose `name` is `name` and `kind` is `kind`.
fn find<'a>(node: &'a Value, kind: &str, name: &str) -> Option<&'a Value> {
    if node["kind"] == kind && node["name"] == name {
        return Some(node);
    }
    match node {
        Value::Array(items) => items.iter().find_map(|n| find(n, kind, name)),
        Value::Object(map) => map.values().find_map(|n| find(n, kind, name)),
        _ => None,
    }
}

#[tokio::test]
async fn the_new_entry_modal_offers_pages_like_the_editor() {
    let (app, site) = app().await;
    let page = app
        .get("/cp/cms/collections")
        .header("x-inertia", "true")
        .header("x-inertia-version", "1")
        .acting_as(&editor())
        .await;
    page.assert_ok();
    let modal =
        find(&page.json()["props"]["structure"], "form", "entryCreate_reviews").expect("the New Review form").clone();
    let more = find(&modal, "link", "more").expect("the link field");
    assert_eq!(more["options"]["searchEndpoint"], "/cp/cms/collections/select-options/more", "{more}");
    // The `collection` field's picker under the panel's own prefix.
    let see_also = modal.to_string();
    assert!(see_also.contains("\"searchEndpoint\":\"/cp/entry-search\""), "{see_also}");

    // The pages field answers from the collections page, as on the entry editor.
    for field in ["about", "more"] {
        let options = app
            .post(format!("/cp/cms/collections/select-options/{field}"))
            .acting_as(&editor())
            .json(json!({ "search": "Serv" }))
            .await;
        options.assert_ok();
        assert_eq!(options.json()["options"][0]["value"], "5", "{field}: {}", options.text());
        assert_eq!(options.json()["options"][0]["label"], "Services");
    }

    // The picked page is saved with the new entry.
    let saved = app
        .post("/cp/cms/collections/actions/entryCreateSave_reviews")
        .acting_as(&editor())
        .json(json!({
            "formName": "entryCreate_reviews",
            "payload": { "form": { "author": "Al", "about": ["5"], "status": "published" } },
        }))
        .await;
    saved.assert_ok();
    let entries = site.store.entries("reviews", true).await.unwrap();
    let al = entries.iter().find(|e| e.title == "Al").expect("the new entry");
    assert_eq!(al.data["about"], json!(["5"]), "{:?}", al.data);
}

#[tokio::test]
async fn the_entry_picker_is_under_the_panel_behind_its_sign_in() {
    let (app, _) = app().await;
    let body = json!({ "collection": "reviews", "search": "" });

    let guest = app.post("/cp/entry-search").header("accept", "application/json").json(body.clone()).await;
    guest.assert_status(401);
    assert!(!guest.text().contains("Cy"), "{}", guest.text());
    app.post("/admin/entry-search").json(body.clone()).await.assert_status(404);

    let signed_in = app.post("/cp/entry-search").acting_as(&editor()).json(body).await;
    signed_in.assert_ok();
    let options = signed_in.json()["options"].clone();
    assert_eq!(options.as_array().map(Vec::len), Some(2), "{options}");
}
