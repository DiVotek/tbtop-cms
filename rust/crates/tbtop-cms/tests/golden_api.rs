//! Replays the PHP golden `blog` scenario's pages API calls: the token, the locales, the
//! list, one page, an article type's fields and a create, with the rows the create wrote.
//! Known difference: `preview_url` is null (the port has no signed draft preview yet).

#[allow(dead_code)]
mod golden;

use golden::{fixture, site};
use pretty_assertions::assert_eq;
use serde_json::{Map, Value, json};
use tbtop_cms::api::{ApiRequest, PREFIX};
use tbtop_cms::store::SlugRow;

fn request(expected: &Value) -> ApiRequest {
    let request = &expected["request"];
    let uri = request["uri"].as_str().unwrap();
    let (path, query) =
        uri.strip_prefix(PREFIX).unwrap().split_once('?').unwrap_or((uri.strip_prefix(PREFIX).unwrap(), ""));
    let mut input: Map<String, Value> = query
        .split('&')
        .filter(|p| !p.is_empty())
        .filter_map(|p| p.split_once('=').map(|(k, v)| (k.to_string(), json!(v))))
        .collect();
    input.extend(request["body"].as_object().cloned().unwrap_or_default());
    let bearer =
        request["headers"]["Authorization"].as_str().and_then(|h| h.strip_prefix("Bearer ")).map(str::to_string);
    ApiRequest { method: request["method"].as_str().unwrap().into(), path: path.into(), bearer, input }
}

/// PHP's body without what the port does not send.
fn expected_body(body: &Value) -> Value {
    let mut body = body.clone();
    let mut null_previews = |page: &mut Value| {
        if let Some(previews) = page.get_mut("preview_url").and_then(Value::as_object_mut) {
            previews.values_mut().for_each(|v| *v = Value::Null);
        }
    };
    match body.get_mut("data").and_then(Value::as_array_mut) {
        Some(pages) => pages.iter_mut().for_each(&mut null_previews),
        None => null_previews(&mut body),
    }
    body
}

async fn replay(case: &str) -> (tbtop_cms::Site, Value) {
    let (site, now) = site("blog");
    let expected = fixture("blog", &format!("{case}.json"));
    let answer = site.api(&request(&expected), now).await.expect("api answers");
    let response = &expected["response"];
    assert_eq!(answer.status, response["status"].as_u64().unwrap() as u16, "{case}: status {:?}", answer.body);
    assert_eq!(answer.body.unwrap_or(Value::Null), expected_body(&response["body"]), "{case}");
    (site, expected)
}

#[tokio::test]
async fn token() {
    replay("api-token").await;
}

#[tokio::test]
async fn locales() {
    replay("api-locales").await;
}

#[tokio::test]
async fn pages() {
    replay("api-pages").await;
}

#[tokio::test]
async fn page() {
    replay("api-page").await;
}

#[tokio::test]
async fn type_fields() {
    replay("api-type-fields").await;
}

#[tokio::test]
async fn create() {
    let (site, expected) = replay("api-create").await;
    let db = &expected["db"];
    let row = db["tbtop_pages"].as_array().unwrap().iter().find(|r| r["id"] == 15).unwrap();
    let page = site.store.page(15).await.unwrap().unwrap();
    let json_col = |v: &Value| v.as_str().map(|s| serde_json::from_str::<Value>(s).unwrap());
    assert_eq!((page.page_type.as_str(), page.parent_id, page.status.as_str()), ("article", Some(10), "draft"));
    assert_eq!(page.name, json_col(&row["name"]));
    assert_eq!(page.summary, json_col(&row["summary"]));
    assert_eq!((page.heading.clone(), page.body.clone(), page.seo.clone()), (None, None, None));
    assert_eq!(page.content, json_col(&row["content"]));

    let slugs: Vec<SlugRow> = site.store.slugs(&[15]).await.unwrap();
    let expected_slugs: Vec<(String, String, String)> = db["tbtop_page_slugs"]
        .as_array()
        .unwrap()
        .iter()
        .filter(|r| r["page_id"] == 15)
        .map(|r| {
            (
                r["locale"].as_str().unwrap().into(),
                r["slug"].as_str().unwrap().into(),
                r["path"].as_str().unwrap().into(),
            )
        })
        .collect();
    assert_eq!(slugs.into_iter().map(|s| (s.locale, s.slug, s.path)).collect::<Vec<_>>(), expected_slugs);
}
