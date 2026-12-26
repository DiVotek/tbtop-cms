//! Replays the PHP golden `landing` scenario and compares the Inertia props.
//!
//! Known differences, agreed to drop: `cms.layout` (the pre-layouts block lists) and the
//! `site.contacts.*` lists in `cms.settings`. The demo's own `announcement` settings group
//! has no PHP counterpart and is left out of the Rust props.

use std::path::PathBuf;
use std::sync::Arc;

use pretty_assertions::assert_eq;
use serde_json::Value;
use tbtop_cms::registry::{Discover, Registries};
use tbtop_cms::site::{Answer, SiteRequest};
use tbtop_cms::store::golden;
use tbtop_cms::{Site, SiteConfig};

// Link the app so its blocks, layouts and page types are registered.
use app as _;

fn fixture(name: &str) -> Value {
    let path = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../tests/Golden/fixtures/landing").join(name);
    let text = std::fs::read_to_string(&path).unwrap_or_else(|e| panic!("{}: {e}", path.display()));
    serde_json::from_str(&text).unwrap()
}

fn site() -> (Site, i64) {
    let (store, now) = golden::load(&fixture("input.json"));
    let registries = Registries::default();
    registries.discover(&Discover::All).unwrap();
    let config = SiteConfig { base_url: Some("http://localhost".into()), debug: Some(false), ..SiteConfig::default() };
    (Site { registries: Arc::new(registries), store: Arc::new(store), config }, now)
}

/// PHP's props without what the Rust side no longer sends.
fn without_legacy(mut props: Value) -> Value {
    let cms = props["cms"].as_object_mut().unwrap();
    cms.remove("layout");
    let settings = cms["settings"].as_object_mut().unwrap();
    settings.retain(|key, _| !key.starts_with("site.contacts."));
    drop_blank_faq_rows(&mut props);
    props
}

/// The PHP workbench Faq overrides `resolve` to keep blank rows; the demo's uses the
/// default, which drops them like every repeater. Only `faq` elements' `items` are touched.
fn drop_blank_faq_rows(value: &mut Value) {
    let blank = serde_json::json!({ "question": "", "answer": "" });
    match value {
        Value::Array(items) => items.iter_mut().for_each(drop_blank_faq_rows),
        Value::Object(map) => {
            if map.get("type") == Some(&Value::from("faq"))
                && let Some(Value::Array(items)) = map.get_mut("props").and_then(|p| p.get_mut("items"))
            {
                items.retain(|item| *item != blank);
            }
            map.values_mut().for_each(drop_blank_faq_rows);
        }
        _ => {}
    }
}

async fn replay(case: &str) {
    let (site, now) = site();
    let expected = fixture(case);
    let uri = expected["request"]["uri"].as_str().unwrap();
    let Answer::Page(answer) = site.answer(&SiteRequest::get(uri), now).await.expect("site answers") else {
        panic!("{case}: not a page");
    };
    let body = &expected["response"]["body"];
    assert_eq!(answer.component, body["component"]);
    assert_eq!(answer.url, body["url"]);
    let mut props = Value::Object(answer.props);
    props["cms"]["settings"].as_object_mut().unwrap().remove("announcement");
    assert_eq!(props, without_legacy(body["props"].clone()));
    let link = answer.headers.iter().find(|(name, _)| *name == "link").map(|(_, value)| value.as_str());
    assert_eq!(link, expected["response"]["headers"]["link"].as_str());
}

#[tokio::test]
async fn landing_en() {
    replay("page-en.json").await;
}

#[tokio::test]
async fn landing_uk() {
    replay("page-uk.json").await;
}
