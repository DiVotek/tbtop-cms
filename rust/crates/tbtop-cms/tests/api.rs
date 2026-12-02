//! The pages API past the golden calls: auth, the token's reach and abilities, the field
//! gate, validation, update, publish and delete.

#[allow(dead_code)]
mod golden;

use golden::site;
use pretty_assertions::assert_eq;
use serde_json::{Map, Value, json};
use tbtop_cms::Site;
use tbtop_cms::api::{ApiAnswer, ApiRequest, TokenAction, TokenScope};

const GOLDEN: &str = "1|golden-token";

async fn call(site: &Site, now: i64, bearer: &str, method: &str, path: &str, input: Value) -> ApiAnswer {
    let input: Map<String, Value> = input.as_object().cloned().unwrap_or_default();
    let request = ApiRequest { method: method.into(), path: path.into(), bearer: Some(bearer.into()), input };
    site.api(&request, now).await.unwrap()
}

async fn token(site: &Site, now: i64, abilities: &[&str]) -> String {
    let scope = TokenScope::from_abilities(&abilities.iter().map(|a| a.to_string()).collect::<Vec<_>>());
    site.issue_api_token("test", &scope, None, now).await.unwrap()
}

#[tokio::test]
async fn a_bad_or_expired_bearer_is_unauthenticated() {
    let (site, now) = site("blog");
    for bearer in ["1|wrong", "golden-token", "x|y"] {
        let answer = call(&site, now, bearer, "GET", "token", json!({})).await;
        assert_eq!(answer, ApiAnswer::message(401, "Unauthenticated."));
    }
    let expired = TokenScope::from_abilities(&["pages:read".into()]);
    let bearer = site.issue_api_token("old", &expired, Some(now - 1), now).await.unwrap();
    assert_eq!(call(&site, now, &bearer, "GET", "token", json!({})).await.status, 401);
    let fresh = site.issue_api_token("new", &expired, Some(now + 60), now).await.unwrap();
    assert_eq!(call(&site, now, &fresh, "GET", "token", json!({})).await.status, 200);
}

#[tokio::test]
async fn each_route_needs_its_action() {
    let (site, now) = site("blog");
    let reader = token(&site, now, &["pages:read", "pages:parent:10", "pages:type:article"]).await;
    let answer = call(&site, now, &reader, "POST", "pages", json!({ "parent_id": 10 })).await;
    assert_eq!(answer, ApiAnswer::message(403, "Invalid ability provided."));
    assert_eq!(call(&site, now, &reader, "GET", "pages/11", json!({})).await.status, 200);
    assert_eq!(call(&site, now, &reader, "GET", "nope", json!({})).await.status, 404);
}

#[tokio::test]
async fn a_page_out_of_reach_is_403_and_a_missing_one_404() {
    let (site, now) = site("blog");
    assert_eq!(call(&site, now, GOLDEN, "GET", "pages/1", json!({})).await.status, 403, "home is a system page");
    assert_eq!(call(&site, now, GOLDEN, "GET", "pages/999", json!({})).await, ApiAnswer::message(404, "No such page."));
    let named = token(&site, now, &["pages:read", "pages:page:1"]).await;
    assert_eq!(call(&site, now, &named, "GET", "pages/1", json!({})).await.status, 200);
    let list = call(&site, now, &named, "GET", "pages", json!({})).await.body.unwrap();
    assert_eq!(list["data"].as_array().unwrap().iter().map(|p| p["id"].clone()).collect::<Vec<_>>(), [json!(1)]);
}

#[tokio::test]
async fn the_list_filters_and_pages() {
    let (site, now) = site("blog");
    let answer = call(&site, now, GOLDEN, "GET", "pages", json!({ "status": "draft", "per_page": "1" })).await;
    let body = answer.body.unwrap();
    assert_eq!(body["data"][0]["id"], 13);
    assert_eq!(body["meta"], json!({ "current_page": 1, "last_page": 1, "per_page": 1, "total": 1 }));
    let second = call(&site, now, GOLDEN, "GET", "pages", json!({ "per_page": 2, "page": 2 })).await.body.unwrap();
    assert_eq!(
        second["data"].as_array().unwrap().iter().map(|p| p["id"].clone()).collect::<Vec<_>>(),
        [json!(12), json!(13)]
    );
    assert_eq!(second["meta"]["last_page"], 3);
    let invalid = call(&site, now, GOLDEN, "GET", "pages", json!({ "status": "gone", "per_page": 500 })).await;
    assert_eq!(invalid.status, 422);
    assert_eq!(
        invalid.body.unwrap()["errors"],
        json!({
            "per_page": ["The per page field must not be greater than 100."],
            "status": ["The selected status is invalid."],
        })
    );
}

#[tokio::test]
async fn a_create_is_checked_before_anything_is_written() {
    let (site, now) = site("blog");
    let answer = call(
        &site,
        now,
        GOLDEN,
        "POST",
        "pages",
        json!({
            "parent_id": 10,
            "status": "published",
            "translations": { "en": { "summary": "x", "body": "<div onclick=\"x\">Hi</div>" }, "fr": {} },
        }),
    )
    .await;
    assert_eq!(answer.status, 422);
    assert_eq!(
        answer.body.unwrap()["errors"],
        json!({
            "translations": ["The translations field must be an array."],
            "translations.en.name": ["The translations.en.name field is required."],
            "translations.en.body": [
                "The HTML may use only p, h2, h3, h4, ul, ol, li, strong, em, a, blockquote; found: div.",
                "The HTML may carry no attributes but a link's href; found: div[onclick].",
            ],
            "status": ["The API does not accept status."],
        })
    );
    assert!(site.store.page(15).await.unwrap().is_none());

    let not_a_category = call(
        &site,
        now,
        GOLDEN,
        "POST",
        "pages",
        json!({ "parent_id": 11, "translations": { "en": { "name": "x" } } }),
    )
    .await;
    assert_eq!(not_a_category.status, 403, "11 is not one of the token's parents");
    let wide = token(&site, now, &["pages:write", "pages:tree:10", "pages:type:article"]).await;
    let under_article =
        call(&site, now, &wide, "POST", "pages", json!({ "parent_id": 11, "translations": { "en": { "name": "x" } } }))
            .await;
    assert_eq!(
        under_article.body.unwrap()["errors"]["parent_id"],
        json!(["Page type [article] cannot contain a [article] child."])
    );
}

#[tokio::test]
async fn a_token_writes_only_its_field_groups() {
    let (site, now) = site("blog");
    let seo_only = token(&site, now, &["pages:update", "pages:parent:10", "pages:type:article", "fields:seo"]).await;
    let body = json!({ "translations": { "en": { "name": "New", "seo": { "title": "T" } } }, "image": 3 });
    let answer = call(&site, now, &seo_only, "PATCH", "pages/11", body).await;
    assert_eq!(
        answer,
        ApiAnswer::json(
            403,
            json!({ "message": "This token may not write these fields.", "fields": ["translations.en.name", "image"] })
        )
    );
    let ok = call(
        &site,
        now,
        &seo_only,
        "PATCH",
        "pages/11",
        json!({ "translations": { "en": { "seo": { "title": "T" } } } }),
    )
    .await;
    assert_eq!(ok.body.unwrap()["translations"]["en"]["seo"]["title"], "T");
}

#[tokio::test]
async fn an_update_lays_only_the_sent_keys_over_the_page() {
    let (site, now) = site("blog");
    let body = json!({
        "translations": {
            "en": { "slug": "Renamed Post", "body": "<h2>New</h2><p>With <a href=\"/blog\">a link</a></p>", "heading": "" },
        },
    });
    let answer = call(&site, now, GOLDEN, "PATCH", "pages/11", body).await;
    assert_eq!(answer.status, 200, "{:?}", answer.body);
    let page = answer.body.unwrap();
    let en = &page["translations"]["en"];
    assert_eq!((en["name"].clone(), en["slug"].clone()), (json!("First post"), json!("renamed-post")));
    assert_eq!(en["body"], "<h2>New</h2><p>With <a href=\"/blog\">a link</a></p>");
    assert_eq!(page["translations"]["uk"]["body"], "<p>Усе почалося в гаражі.</p>", "uk kept");
    assert_eq!(page["url"]["en"], "http://localhost/blog/renamed-post");
    assert_eq!(site.store.page_id_by_path("en", "blog/renamed-post").await.unwrap(), Some(11));

    let taken =
        call(&site, now, GOLDEN, "PATCH", "pages/12", json!({ "translations": { "en": { "slug": "renamed-post" } } }))
            .await;
    assert_eq!(taken.body.unwrap()["translations"]["en"]["slug"], "renamed-post-2");

    let blank =
        call(&site, now, GOLDEN, "PATCH", "pages/11", json!({ "translations": { "en": { "name": " " } } })).await;
    assert_eq!(
        blank.body.unwrap()["errors"],
        json!({ "translations.en.name": ["The translations.en.name field is required."] })
    );
}

#[tokio::test]
async fn a_category_slug_change_moves_its_articles() {
    let (site, now) = site("blog");
    let editor = token(&site, now, &["pages:write", "pages:page:10"]).await;
    let answer =
        call(&site, now, &editor, "PATCH", "pages/10", json!({ "translations": { "uk": { "slug": "news" } } })).await;
    assert_eq!(answer.body.unwrap()["url"]["uk"], "http://localhost/uk/news");
    assert_eq!(site.store.page_id_by_path("uk", "news/persii-dopis").await.unwrap(), Some(11));
    assert_eq!(site.store.page_id_by_path("en", "blog/first-post").await.unwrap(), Some(11));
}

#[tokio::test]
async fn publish_needs_a_draft_with_a_name_in_every_shown_locale() {
    let (site, now) = site("blog");
    assert_eq!(
        call(&site, now, GOLDEN, "POST", "pages/11/publish", json!({})).await,
        ApiAnswer::message(409, "The page is already published.")
    );
    let created = call(
        &site,
        now,
        GOLDEN,
        "POST",
        "pages",
        json!({ "parent_id": 10, "translations": { "en": { "name": "Solo" } } }),
    )
    .await;
    let id = created.body.unwrap()["id"].clone();
    let missing = call(&site, now, GOLDEN, "POST", &format!("pages/{id}/publish"), json!({})).await;
    assert_eq!(
        missing.body.unwrap()["errors"],
        json!({ "translations.uk.name": ["The page has no name in \"uk\", which the site shows."] })
    );
    let named = json!({ "translations": { "uk": { "name": "Соло" } } });
    call(&site, now, GOLDEN, "PATCH", &format!("pages/{id}"), named).await;
    let at = "2026-02-01T09:00:00+00:00";
    let published =
        call(&site, now, GOLDEN, "POST", &format!("pages/{id}/publish"), json!({ "published_at": at })).await;
    let body = published.body.unwrap();
    assert_eq!(
        (body["status"].clone(), body["display_state"].clone(), body["published_at"].clone()),
        (json!("published"), json!("scheduled"), json!(at))
    );
    let bad = call(&site, now, GOLDEN, "POST", "pages/13/publish", json!({ "published_at": "soon" })).await;
    assert_eq!(bad.status, 422);
}

#[tokio::test]
async fn only_a_draft_is_deleted() {
    let (site, now) = site("blog");
    assert_eq!(call(&site, now, GOLDEN, "DELETE", "pages/11", json!({})).await.status, 409);
    assert_eq!(call(&site, now, GOLDEN, "DELETE", "pages/13", json!({})).await, ApiAnswer::no_content());
    assert!(site.store.page(13).await.unwrap().is_none());
    assert!(site.store.slugs(&[13]).await.unwrap().is_empty());
}

#[tokio::test]
async fn the_token_route_reports_the_scope() {
    let (site, now) = site("blog");
    let bearer =
        token(&site, now, &["pages:read", "pages:update", "pages:tree:10", "fields:seo", "redirects:read"]).await;
    let answer = call(&site, now, &bearer, "GET", "token", json!({})).await;
    assert_eq!(
        answer.body.unwrap(),
        json!({
            "pages": [], "trees": [10], "parents": [], "types": [],
            "actions": ["read", "update"], "fields": ["seo"], "site": ["redirects:read"],
        })
    );
    let scope = TokenScope::from_abilities(&["*".to_string()]);
    assert_eq!(scope.actions, TokenAction::ALL);
}
