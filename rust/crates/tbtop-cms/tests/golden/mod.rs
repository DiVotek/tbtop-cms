//! Replays a PHP golden scenario (`tests/Golden/fixtures/<scenario>`) against the Rust site.
//!
//! Known differences, stripped from the PHP side before comparing: `cms.layout` and the
//! `site.contacts.*` settings, dropped on purpose.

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
