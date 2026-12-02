//! Replays the PHP golden `landing` scenario and compares the Inertia props.

use std::path::PathBuf;
use std::sync::Arc;

use pretty_assertions::assert_eq;
use serde_json::Value;
use tbtop_cms::registry::{Discover, Registries};
use tbtop_cms::store::golden;
use tbtop_cms::{Site, SiteConfig};

// Link the host classes so their registrations are in the binary.
use tbtop_cms_spike as _;

fn fixture(scenario: &str, name: &str) -> Value {
    let path =
        PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../tests/Golden/fixtures").join(scenario).join(name);
    serde_json::from_str(&std::fs::read_to_string(&path).unwrap_or_else(|e| panic!("{}: {e}", path.display()))).unwrap()
}

fn site(scenario: &str) -> (Site, i64) {
    let (store, now) = golden::load(&fixture(scenario, "input.json"));
    let registries = Registries::default();
    registries.discover(&Discover::All).unwrap();
    (Site { registries: Arc::new(registries), store: Arc::new(store), config: SiteConfig::default() }, now)
}

async fn replay(case: &str) {
    let (site, now) = site("landing");
    let expected = fixture("landing", case);
    let uri = expected["request"]["uri"].as_str().unwrap();
    let answer = site.page(uri, now).await.expect("page renders");
    let body = &expected["response"]["body"];
    assert_eq!(answer.component, body["component"]);
    assert_eq!(answer.url, body["url"]);
    assert_eq!(Value::Object(answer.props), body["props"]);
    assert_eq!(answer.link.as_deref(), expected["response"]["headers"]["link"].as_str());
}

#[tokio::test]
async fn landing_en() {
    replay("page-en.json").await;
}

#[tokio::test]
async fn landing_uk() {
    replay("page-uk.json").await;
}
