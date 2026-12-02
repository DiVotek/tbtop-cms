//! Not a parity gate: how far the spike gets on the `blog` scenario (out of spike scope).
use std::path::PathBuf;
use std::sync::Arc;

use serde_json::Value;
use tbtop_cms::registry::{Discover, Registries};
use tbtop_cms::store::golden;
use tbtop_cms::{Site, SiteConfig};
use tbtop_cms_spike as _;

fn fixture(name: &str) -> Value {
    let p = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../tests/Golden/fixtures/blog").join(name);
    serde_json::from_str(&std::fs::read_to_string(p).unwrap()).unwrap()
}

fn diff(a: &Value, b: &Value, path: &str, out: &mut Vec<String>) {
    match (a, b) {
        (Value::Object(x), Value::Object(y)) => {
            for k in x.keys().chain(y.keys().filter(|k| !x.contains_key(*k))) {
                match (x.get(k), y.get(k)) {
                    (Some(p), Some(q)) => diff(p, q, &format!("{path}.{k}"), out),
                    _ => out.push(format!("{path}.{k} missing on one side")),
                }
            }
        }
        _ if a != b => out.push(format!("{path}: got {} want {}", short(a), short(b))),
        _ => {}
    }
}

fn short(v: &Value) -> String {
    let s = v.to_string();
    if s.len() > 90 { format!("{}…", &s[..90]) } else { s }
}

#[tokio::test]
#[ignore = "probe: run with --ignored --nocapture"]
async fn blog_probe() {
    let (store, now) = golden::load(&fixture("input.json"));
    let registries = Registries::default();
    registries.discover(&Discover::All).unwrap();
    let site = Site { registries: Arc::new(registries), store: Arc::new(store), config: SiteConfig::default() };
    for case in [
        "home-en.json",
        "home-uk.json",
        "category-en.json",
        "article-en.json",
        "article-uk.json",
        "article-noindex-en.json",
    ] {
        let exp = fixture(case);
        let uri = exp["request"]["uri"].as_str().unwrap();
        match site.page(uri, now).await {
            Ok(ans) => {
                let mut out = Vec::new();
                diff(&Value::Object(ans.props), &exp["response"]["body"]["props"], "props", &mut out);
                println!("== {case} {uri}: {} diffs", out.len());
                out.iter().take(12).for_each(|d| println!("   {d}"));
            }
            Err(e) => println!("== {case} {uri}: ERROR {e}"),
        }
    }
}
