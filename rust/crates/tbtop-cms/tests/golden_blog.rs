//! Replays the PHP golden `blog` scenario: a home page, a category with articles (live,
//! noindex, draft, scheduled), a redirect and the site files (sitemap, robots, llms.txt,
//! markdown twins).
//!
//! Known differences:
//! - dropped on purpose: `cms.layout` and the `site.contacts.*` settings;
//! - not ported yet: the workbench `ContactForm` block (forms), so the home page renders
//!   its Hero only.

use std::path::PathBuf;
use std::sync::Arc;

use pretty_assertions::assert_eq;
use serde_json::Value;
use tbtop_cms::registry::{Discover, Registries};
use tbtop_cms::store::golden;
use tbtop_cms::{Site, SiteConfig};

fn fixture(name: &str) -> Value {
    let path = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../tests/Golden/fixtures/blog").join(name);
    let text = std::fs::read_to_string(&path).unwrap_or_else(|e| panic!("{}: {e}", path.display()));
    serde_json::from_str(&text).unwrap()
}

fn site() -> (Site, i64) {
    let (store, now) = golden::load(&fixture("input.json"));
    let registries = Registries::default();
    registries.discover(&Discover::Crates(vec!["tbtop_cms".into()])).unwrap();
    let config = SiteConfig { base_url: Some("http://localhost".into()), debug: Some(false), ..SiteConfig::default() };
    (Site { registries: Arc::new(registries), store: Arc::new(store), config }, now)
}

/// PHP's props without what the Rust side does not send.
fn expected_props(body: &Value) -> Value {
    let mut props = body["props"].clone();
    let cms = props["cms"].as_object_mut().unwrap();
    cms.remove("layout");
    cms["settings"].as_object_mut().unwrap().retain(|key, _| !key.starts_with("site.contacts."));
    without_contact_form(&mut props["render"]);
    props
}

/// Drops the workbench `ContactForm` block (forms are not ported) from a render spec.
fn without_contact_form(render: &mut Value) {
    let elements = render["elements"].as_object_mut().unwrap();
    let forms: Vec<String> =
        elements.iter().filter(|(_, e)| e["type"] == "ContactForm").map(|(id, _)| id.clone()).collect();
    for id in &forms {
        elements.remove(id);
    }
    for element in elements.values_mut() {
        if let Some(children) = element.get_mut("children").and_then(Value::as_array_mut) {
            children.retain(|c| !forms.iter().any(|f| c == f));
        }
    }
}

async fn page(case: &str) {
    let (site, now) = site();
    let expected = fixture(&format!("{case}.json"));
    let uri = expected["request"]["uri"].as_str().unwrap();
    let body = &expected["response"]["body"];
    let answer = site.page(uri, now).await.expect("page renders");
    assert_eq!(answer.component, body["component"]);
    assert_eq!(Value::Object(answer.props), expected_props(body), "{case}");
}

#[tokio::test]
async fn category() {
    page("category-en").await;
}

#[tokio::test]
async fn article_en() {
    page("article-en").await;
}

#[tokio::test]
async fn article_uk() {
    page("article-uk").await;
}

#[tokio::test]
async fn article_noindex() {
    page("article-noindex-en").await;
}

#[tokio::test]
async fn home_en() {
    page("home-en").await;
}

#[tokio::test]
async fn home_uk() {
    page("home-uk").await;
}
