//! The 404 log: what a miss records, noise and the switch, pruning, and the API's 404 log
//! and redirects endpoints.

#[allow(dead_code)]
mod golden;

use golden::site;
use pretty_assertions::assert_eq;
use serde_json::{Map, Value, json};
use tbtop_cms::Site;
use tbtop_cms::api::{ApiAnswer, ApiRequest, TokenScope};
use tbtop_cms::site::{Answer, SiteRequest};
use tbtop_cms::store::{NotFoundFilter, NotFoundHit, NotFoundRow};

async fn miss(site: &Site, now: i64, uri: &str) -> Option<NotFoundHit> {
    let request = SiteRequest {
        referer: Some("https://ref.test/".into()),
        user_agent: Some("bot".into()),
        ..SiteRequest::get(uri)
    };
    match site.answer(&request, now).await.unwrap() {
        Answer::Page(page) => page.miss,
        _ => None,
    }
}

async fn rows(site: &Site) -> Vec<NotFoundRow> {
    site.store.not_found_hits(&NotFoundFilter { limit: 100, ..NotFoundFilter::default() }).await.unwrap().0
}

#[tokio::test]
async fn a_miss_is_counted_per_locale_and_path() {
    let (site, now) = site("blog");
    let hit = miss(&site, now, "/uk/nema").await.unwrap();
    assert_eq!(
        hit,
        NotFoundHit {
            locale: "uk".into(),
            path: "nema".into(),
            referer: Some("https://ref.test/".into()),
            user_agent: Some("bot".into())
        }
    );
    assert_eq!(miss(&site, now, "/old-blog").await, None, "a redirect is not a miss");
    assert_eq!(miss(&site, now, "/blog/first-post").await, None);

    site.record_not_found(&hit, now).await.unwrap();
    let again = NotFoundHit { referer: None, ..hit.clone() };
    site.record_not_found(&again, now + 60).await.unwrap();
    let rows = rows(&site).await;
    assert_eq!(rows.len(), 1);
    let row = &rows[0];
    assert_eq!((row.hits, row.first_seen_at, row.last_seen_at), (2, now, now + 60));
    assert_eq!((row.last_referer.as_deref(), row.last_user_agent.as_deref()), (None, Some("bot")));
}

#[tokio::test]
async fn noise_and_the_switch_keep_a_miss_out() {
    let (site, now) = site("blog");
    let hit = |path: &str| NotFoundHit { locale: "en".into(), path: path.into(), ..NotFoundHit::default() };
    site.record_not_found(&hit("wp-admin/setup-config.PHP"), now).await.unwrap();
    assert!(rows(&site).await.is_empty(), "scanner noise");

    site.save_settings([("seo.not_found.enabled".to_string(), Value::Null)]).await.unwrap();
    site.record_not_found(&hit("gone"), now).await.unwrap();
    assert_eq!(rows(&site).await.len(), 1, "a stored null is on");
    site.save_settings([("seo.not_found.enabled".to_string(), json!(false))]).await.unwrap();
    site.record_not_found(&hit("gone-too"), now).await.unwrap();
    assert_eq!(rows(&site).await.len(), 1, "off");
}

#[tokio::test]
async fn prune_keeps_the_retention_window() {
    let (site, now) = site("blog");
    let day = 86_400;
    for (path, at) in [("old", now - 100 * day), ("recent", now - 10 * day)] {
        let hit = NotFoundHit { locale: "en".into(), path: path.into(), ..NotFoundHit::default() };
        site.record_not_found(&hit, at).await.unwrap();
    }
    site.save_settings([("seo.not_found.retention_days".to_string(), json!("0"))]).await.unwrap();
    assert_eq!(site.prune_not_found(now).await.unwrap(), (1, 90), "below a day reads as the default");
    site.save_settings([("seo.not_found.retention_days".to_string(), json!(5))]).await.unwrap();
    assert_eq!(site.prune_not_found(now).await.unwrap(), (1, 5));
    assert!(rows(&site).await.is_empty());
}

async fn call(site: &Site, now: i64, bearer: &str, method: &str, path: &str, input: Value) -> ApiAnswer {
    let input: Map<String, Value> = input.as_object().cloned().unwrap_or_default();
    let request = ApiRequest { method: method.into(), path: path.into(), bearer: Some(bearer.into()), input };
    site.api(&request, now).await.unwrap()
}

async fn token(site: &Site, now: i64, abilities: &[&str]) -> String {
    let scope = TokenScope::from_abilities(&abilities.iter().map(|a| a.to_string()).collect::<Vec<_>>());
    site.issue_api_token("test", &scope, None, now).await.unwrap()
}

async fn seed(site: &Site, now: i64) {
    for (locale, path, at) in [("en", "old-blog", now - 30), ("en", "gone", now - 20), ("uk", "nema", now - 10)] {
        let hit = NotFoundHit { locale: locale.into(), path: path.into(), ..NotFoundHit::default() };
        site.record_not_found(&hit, at).await.unwrap();
    }
}

#[tokio::test]
async fn the_api_lists_and_ignores_404s() {
    let (site, now) = site("blog");
    seed(&site, now).await;
    let pages = token(&site, now, &["*"]).await;
    let answer = call(&site, now, &pages, "GET", "not-found", json!({})).await;
    assert_eq!(answer, ApiAnswer::message(403, "This token lacks the ability this endpoint needs."), "* grants none");

    let reader = token(&site, now, &["notfound:read"]).await;
    let list = call(&site, now, &reader, "GET", "not-found", json!({ "per_page": "2" })).await.body.unwrap();
    let paths: Vec<&str> = list["data"].as_array().unwrap().iter().map(|h| h["path"].as_str().unwrap()).collect();
    assert_eq!(paths, ["nema", "gone"], "newest first");
    assert_eq!(list["meta"], json!({ "current_page": 1, "last_page": 2, "per_page": 2, "total": 3 }));
    let redirected = call(&site, now, &reader, "GET", "not-found", json!({ "has_redirect": "1" })).await.body.unwrap();
    assert_eq!(redirected["data"][0]["path"], "old-blog");
    assert_eq!(redirected["data"][0]["has_redirect"], true);
    let invalid = call(&site, now, &reader, "GET", "not-found", json!({ "state": "x", "since": "soon" })).await;
    assert_eq!(
        invalid.body.unwrap()["errors"],
        json!({ "state": ["The selected state is invalid."], "since": ["The since field must be a valid date."] })
    );

    let id = list["data"][0]["id"].as_i64().unwrap();
    let path = format!("not-found/{id}/ignore");
    assert_eq!(call(&site, now, &reader, "POST", &path, json!({})).await.status, 403);
    let writer = token(&site, now, &["notfound:read", "notfound:write"]).await;
    let ignored = call(&site, now, &writer, "POST", &path, json!({})).await.body.unwrap();
    assert_eq!(ignored["is_ignored"], true);
    let active = call(&site, now, &writer, "GET", "not-found", json!({})).await.body.unwrap();
    assert_eq!(active["meta"]["total"], 2);
    let all = call(&site, now, &writer, "GET", "not-found", json!({ "state": "ignored" })).await.body.unwrap();
    assert_eq!(all["data"][0]["id"], id);
    assert_eq!(call(&site, now, &writer, "POST", "not-found/999/unignore", json!({})).await.status, 404);
}

#[tokio::test]
async fn a_token_makes_redirects_to_published_pages_and_deletes_only_its_own() {
    let (site, now) = site("blog");
    seed(&site, now).await;
    let writer = token(&site, now, &["redirects:read", "redirects:write"]).await;

    let bad = call(
        &site,
        now,
        &writer,
        "POST",
        "redirects",
        json!({
            "from_path": "gone", "to_path": "blog/draft-post", "locale": "en", "extra": 1,
        }),
    )
    .await;
    assert_eq!(bad.status, 422);
    assert_eq!(
        bad.body.unwrap()["errors"],
        json!({
            "extra": ["The API does not accept extra."],
            "to_path": ["The target must be the path of a published page of this site with an address in this locale."],
        })
    );

    let made = call(
        &site,
        now,
        &writer,
        "POST",
        "redirects",
        json!({
            "from_path": "/gone/", "to_path": "blog/first-post", "locale": "en",
        }),
    )
    .await;
    assert_eq!(made.status, 201);
    let made = made.body.unwrap();
    assert_eq!(
        (&made["from_path"], &made["to_path"], &made["status_code"], &made["is_own"]),
        (&json!("gone"), &json!("blog/first-post"), &json!(301), &json!(true))
    );
    let ignored = NotFoundFilter { ignored: Some(true), limit: 10, ..NotFoundFilter::default() };
    assert_eq!(site.store.not_found_hits(&ignored).await.unwrap().0[0].path, "gone", "the miss it answers is ignored");

    let list = call(&site, now, &writer, "GET", "redirects", json!({ "locale": "en" })).await.body.unwrap();
    let owned: Vec<(i64, bool)> =
        list["data"].as_array().unwrap().iter().map(|r| (r["id"].as_i64().unwrap(), r["is_own"] == true)).collect();
    assert_eq!(owned, [(made["id"].as_i64().unwrap(), true), (1, false)]);

    let admin_made = call(&site, now, &writer, "DELETE", "redirects/1", json!({})).await;
    assert_eq!(admin_made.status, 403);
    let path = format!("redirects/{}", made["id"]);
    assert_eq!(call(&site, now, &writer, "DELETE", &path, json!({})).await, ApiAnswer::no_content());
    assert_eq!(call(&site, now, &writer, "DELETE", &path, json!({})).await.status, 404);
}
