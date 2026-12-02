//! A cms panel at `/cp` on a memory store, signed in with `acting_as`.

#![allow(dead_code)]

use std::sync::Arc;

use laravel::auth::{Authenticatable, RememberToken, UserProvider};
use laravel::hash::PasswordHash;
use laravel::testing::prelude::*;
use serde_json::Value;
use tbtop_admin::prelude::{AuthUser, PanelConfig, TabletopAdmin, TabletopServiceProvider};
use tbtop_cms::admin::CmsAdmin;
use tbtop_cms::registry::Discover;
use tbtop_cms::store::{LanguageRow, MemoryStore};
use tbtop_cms::{CmsServiceProvider, Site, SiteConfig};

#[derive(Clone, Debug, Authenticatable)]
pub struct User {
    id: u64,
    name: String,
    email: String,
    password: Option<PasswordHash>,
    remember_token: Option<RememberToken>,
}

pub fn editor() -> User {
    user(1, "Ed", "ed@site.test")
}

/// A signed-in user of the host who is not a cms admin.
pub fn stranger() -> User {
    user(2, "Customer", "customer@site.test")
}

fn user(id: u64, name: &str, email: &str) -> User {
    User { id, name: name.into(), email: email.into(), password: None, remember_token: None }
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

pub fn language() -> LanguageRow {
    LanguageRow {
        name: "English".into(),
        locale: "en".into(),
        og_locale: None,
        is_default: true,
        is_admin_active: true,
        is_frontend_active: true,
    }
}

/// An application with the cms panel at `/cp`, signed-in only.
/// `register` adds the test's own blocks, layouts or collections.
pub async fn app(store: MemoryStore, register: impl FnOnce(&Site)) -> (laravel::Application, Site) {
    let _ = tracing_subscriber::fmt().with_test_writer().try_init();
    let cms = CmsServiceProvider::with_store(
        SiteConfig::default(),
        Arc::new(store),
        &Discover::Crates(vec!["tbtop_cms".into()]),
    );
    register(cms.site());
    let site = cms.site().clone();
    let panel = TabletopAdmin::in_memory(PanelConfig::new("cp", "/cp").require_auth("/cp/login").locales(["en", "uk"]))
        .cms(cms.site());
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
    site.grant_admin(&editor().id.to_string(), 0).await.expect("the editor is a cms admin");
    (app, site)
}

/// The first node under `node` whose `name` is `name` and `kind` is `kind`.
pub fn find<'a>(node: &'a Value, kind: &str, name: &str) -> Option<&'a Value> {
    if node["kind"] == kind && node["name"] == name {
        return Some(node);
    }
    match node {
        Value::Array(items) => items.iter().find_map(|n| find(n, kind, name)),
        Value::Object(map) => map.values().find_map(|n| find(n, kind, name)),
        _ => None,
    }
}
