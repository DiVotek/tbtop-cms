//! An editor's redirect saves: the checks PHP runs, then the site follows what was saved.

use std::sync::Arc;

use tbtop_cms::redirects::{RedirectError, RedirectInput};
use tbtop_cms::registry::Registries;
use tbtop_cms::site::{Answer, SiteRequest};
use tbtop_cms::store::{LanguageRow, MemoryStore, PageRow, RedirectRow, SlugRow};
use tbtop_cms::{Site, SiteConfig};

fn language(locale: &str, is_default: bool) -> LanguageRow {
    LanguageRow {
        name: locale.into(),
        locale: locale.into(),
        og_locale: None,
        is_default,
        is_admin_active: true,
        is_frontend_active: true,
    }
}

fn site() -> Site {
    let store = MemoryStore {
        languages: vec![language("en", true), language("uk", false)].into(),
        pages: vec![PageRow { id: 1, page_type: "page".into(), status: "published".into(), ..PageRow::default() }]
            .into(),
        page_slugs: vec![SlugRow { page_id: 1, locale: "en".into(), path: "about".into(), ..SlugRow::default() }]
            .into(),
        redirects: vec![RedirectRow {
            id: 7,
            from_path: "a".into(),
            to_path: "b".into(),
            status_code: 301,
            ..RedirectRow::default()
        }]
        .into(),
        ..MemoryStore::default()
    };
    let config = SiteConfig {
        base_url: Some("http://localhost".into()),
        allowed_external_hosts: vec!["example.com".into()],
        ..SiteConfig::default()
    };
    Site { registries: Arc::new(Registries::default()), store: Arc::new(store), config }
}

fn input(from: &str, to: &str) -> RedirectInput {
    RedirectInput { locale: None, from: from.into(), to: to.into(), status: 301 }
}

async fn rejected(site: &Site, input: RedirectInput, id: Option<i64>) -> (&'static str, &'static str) {
    match site.save_redirect(&input, id, 0).await {
        Err(RedirectError::Invalid { field, message }) => (field, message),
        other => panic!("{} → {}: expected a rejection, got {other:?}", input.from, input.to),
    }
}

#[tokio::test]
async fn a_saved_redirect_is_normalized_and_followed_by_the_site() {
    let site = site();
    let id = site.save_redirect(&input("/old-page/", "/about/"), None, 0).await.unwrap();

    let row = site.store.redirect_by_id(id).await.unwrap().unwrap();
    assert_eq!((row.from_path.as_str(), row.to_path.as_str(), row.locale), ("old-page", "about", None));
    let Answer::Redirect { location, status } = site.answer(&SiteRequest::get("/old-page"), 0).await.unwrap() else {
        panic!("not a redirect");
    };
    assert_eq!((location.as_str(), status), ("http://localhost/about", 301));
}

#[tokio::test]
async fn an_edit_overwrites_its_row_and_may_keep_its_own_path() {
    let site = site();
    site.save_redirect(&RedirectInput { status: 302, ..input("a", "about") }, Some(7), 0).await.unwrap();

    let row = site.store.redirect_by_id(7).await.unwrap().unwrap();
    assert_eq!((row.to_path.as_str(), row.status_code), ("about", 302));
}

#[tokio::test]
async fn each_rule_names_the_field_at_fault() {
    let site = site();
    assert_eq!(rejected(&site, input("", "b"), None).await.0, "from_path");
    assert_eq!(rejected(&site, input("https://evil.example/x", "b"), None).await.0, "from_path");
    assert_eq!(rejected(&site, input("x", "https://evil.example/"), None).await.0, "to_path");
    assert_eq!(rejected(&site, input("x", "//example.com/path"), None).await.0, "to_path");
    assert_eq!(rejected(&site, RedirectInput { status: 307, ..input("x", "b") }, None).await.0, "status_code");
    assert_eq!(rejected(&site, input("a", "c"), None).await.1, "A redirect already exists for this path and locale.");
    assert_eq!(rejected(&site, input("about", "c"), None).await.1, "A page already exists at this path.");
    assert_eq!(rejected(&site, input("b", "a"), None).await.1, "This redirect would create a loop.");
}

#[tokio::test]
async fn an_allow_listed_host_and_a_locale_of_its_own_pass() {
    let site = site();
    site.save_redirect(&input("x", "https://Example.com/path"), None, 0).await.unwrap();
    let uk = RedirectInput { locale: Some("uk".into()), ..input("a", "c") };
    site.save_redirect(&uk, None, 0).await.expect("`a` is taken in every locale, not in uk alone");
}

#[tokio::test]
async fn delete_removes_the_row() {
    let site = site();
    site.store.delete_redirect(7).await.unwrap();
    assert!(site.store.redirect_by_id(7).await.unwrap().is_none());
}
