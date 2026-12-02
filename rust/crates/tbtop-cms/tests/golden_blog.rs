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
use tbtop_cms::site::{Answer, SiteRequest};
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

fn request(expected: &Value) -> SiteRequest {
    let request = &expected["request"];
    SiteRequest {
        uri: request["uri"].as_str().unwrap().to_string(),
        accept: request["headers"]["Accept"].as_str().map(str::to_string),
        inertia: !request["headers"]["X-Inertia"].is_null(),
    }
}

/// Drops the workbench `ContactForm` block's part from a markdown twin.
fn without_contact_form_markdown(body: &str) -> String {
    body.replace("## Write to us\n\nThis page has a contact form.\n\n", "")
}

async fn replay(case: &str) {
    let (site, now) = site();
    let expected = fixture(&format!("{case}.json"));
    let response = &expected["response"];
    let answer = site.answer(&request(&expected), now).await.expect("site answers");
    assert_eq!(answer.status(), response["status"].as_u64().unwrap() as u16, "{case}: status");
    for name in ["link", "x-robots-tag", "location"] {
        assert_eq!(answer.header(name), response["headers"][name].as_str(), "{case}: {name}");
    }
    match answer {
        Answer::Page(page) => {
            let body = &response["body"];
            assert_eq!(page.component, body["component"]);
            assert_eq!(page.url, body["url"]);
            assert_eq!(Value::Object(page.props), expected_props(body), "{case}");
        }
        Answer::Text(text) => {
            assert_eq!(Some(text.content_type), response["headers"]["content-type"].as_str(), "{case}");
            assert_eq!(text.body, without_contact_form_markdown(response["body"].as_str().unwrap()), "{case}");
        }
        Answer::Redirect { .. } => {}
    }
}

#[tokio::test]
async fn category() {
    replay("category-en").await;
}

#[tokio::test]
async fn article_en() {
    replay("article-en").await;
}

#[tokio::test]
async fn article_uk() {
    replay("article-uk").await;
}

#[tokio::test]
async fn article_noindex() {
    replay("article-noindex-en").await;
}

#[tokio::test]
async fn home_en() {
    replay("home-en").await;
}

#[tokio::test]
async fn home_uk() {
    replay("home-uk").await;
}

#[tokio::test]
async fn draft_404() {
    replay("draft-404").await;
}

#[tokio::test]
async fn scheduled_404() {
    replay("scheduled-404").await;
}

#[tokio::test]
async fn missing_404() {
    replay("missing-404").await;
}

#[tokio::test]
async fn redirect() {
    replay("redirect").await;
}

#[tokio::test]
async fn robots() {
    replay("robots").await;
}

#[tokio::test]
async fn sitemap_index() {
    replay("sitemap").await;
}

#[tokio::test]
async fn sitemap_chunk() {
    replay("sitemap-1").await;
}

#[tokio::test]
async fn llms_txt() {
    replay("llms").await;
}

#[tokio::test]
async fn article_md_suffix() {
    replay("article-en-md").await;
}

#[tokio::test]
async fn article_md_accept() {
    replay("article-en-accept-md").await;
}

#[tokio::test]
async fn home_md() {
    replay("home-md").await;
}

/// Not captured by PHP: the category twin lists its live articles (a draft and a
/// scheduled one are left out, the noindex one too).
#[tokio::test]
async fn category_md_lists_children() {
    let (site, now) = site();
    let Answer::Text(text) = site.answer(&SiteRequest::get("/blog.md"), now).await.unwrap() else {
        panic!("not markdown");
    };
    let section = text.body.split("## In this section\n\n").nth(1).expect("children section");
    let list: Vec<&str> = section.lines().take_while(|l| l.starts_with("- ")).collect();
    assert_eq!(list, ["- [First post](http://localhost/blog/first-post.md): The story of how Acme started"]);
}
