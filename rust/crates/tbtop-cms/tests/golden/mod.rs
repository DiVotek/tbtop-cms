//! Replays a PHP golden scenario (`tests/Golden/fixtures/<scenario>`) against the Rust site.
//!
//! Known differences, stripped from the PHP side before comparing: `cms.layout` and the
//! `site.contacts.*` settings, dropped on purpose. Forms: a block's `handle` saves the
//! submission (`ctx.save`) and an error after the save marks the row `Failed` while the
//! visitor sees success; PHP stores before `handle` and shows the error. The fixtures do not
//! cover a failing handler, so no case differs.

use std::path::PathBuf;
use std::sync::Arc;

use pretty_assertions::assert_eq;
use serde_json::Value;
use tbtop_cms::registry::{Discover, Registries};
use tbtop_cms::site::{Answer, SiteRequest};
use tbtop_cms::store::golden;
use tbtop_cms::{Site, SiteConfig};

pub fn fixture(scenario: &str, name: &str) -> Value {
    let path =
        PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../tests/Golden/fixtures").join(scenario).join(name);
    let text = std::fs::read_to_string(&path).unwrap_or_else(|e| panic!("{}: {e}", path.display()));
    serde_json::from_str(&text).unwrap()
}

pub fn site(scenario: &str) -> (Site, i64) {
    let (store, now) = golden::load(&fixture(scenario, "input.json"));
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
    props
}

fn request(expected: &Value) -> SiteRequest {
    let request = &expected["request"];
    SiteRequest {
        uri: request["uri"].as_str().unwrap().to_string(),
        accept: request["headers"]["Accept"].as_str().map(str::to_string),
        inertia: !request["headers"]["X-Inertia"].is_null(),
        ..SiteRequest::default()
    }
}

pub async fn replay(scenario: &str, case: &str) {
    let (site, now) = site(scenario);
    let expected = fixture(scenario, &format!("{case}.json"));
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
            assert_eq!(text.body, response["body"].as_str().unwrap(), "{case}");
        }
        Answer::Redirect { .. } => {}
    }
}

/// A form post: its target from `/_cms/forms/{locale}/{page}/{block}` and the HTTP request with
/// `body` as its loaded JSON input.
#[allow(dead_code, reason = "only the form tests post")]
pub async fn form_post(uri: &str, body: &Value) -> (tbtop_cms::submissions::SubmitTarget, laravel::http::Request) {
    let segments: Vec<&str> = uri.trim_start_matches("/_cms/forms/").split('/').collect();
    let target = tbtop_cms::submissions::SubmitTarget {
        locale: segments[0].into(),
        page: segments[1].into(),
        block: segments[2].into(),
    };
    let http = laravel::axum::http::Request::builder()
        .method("POST")
        .uri(uri)
        .header("content-type", "application/json")
        .header("accept", "application/json")
        .body(laravel::axum::body::Body::from(body.to_string()))
        .unwrap();
    let mut request = laravel::http::Request::from_http(http);
    request.load_input().await.unwrap();
    (target, request)
}

/// The fixture's form post.
#[allow(dead_code, reason = "only the form tests post")]
pub async fn fixture_post(expected: &Value) -> (tbtop_cms::submissions::SubmitTarget, laravel::http::Request) {
    form_post(expected["request"]["uri"].as_str().unwrap(), &expected["request"]["body"]).await
}
