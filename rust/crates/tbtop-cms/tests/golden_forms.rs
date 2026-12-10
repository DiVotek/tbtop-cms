//! Replays the PHP golden `blog` scenario's form cases: a valid submit of the home page's
//! `ContactForm` (302 back, the stored row) and an invalid one (the 422 errors).

#[allow(dead_code)]
mod golden;

use golden::{fixture, fixture_post, form_post, site};
use pretty_assertions::assert_eq;
use serde_json::{Value, json};
use tbtop_cms::store::SubmissionRow;
use tbtop_cms::submissions::SubmitAnswer;

/// A stored row as PHP's fixture prints it (`Y-m-d H:i:s` UTC, JSON text columns).
fn as_php_row(row: &SubmissionRow) -> Value {
    let time = |t: Option<i64>| {
        t.map(|t| chrono::DateTime::from_timestamp(t, 0).unwrap().format("%Y-%m-%d %H:%M:%S").to_string())
    };
    let order: Vec<&String> = row.payload.keys().collect();
    json!({
        "id": row.id,
        "page_id": row.page_id,
        "block_id": row.block_id,
        "kind": row.kind,
        "locale": row.locale,
        "payload": Value::Object(row.payload.clone()).to_string(),
        "status": row.status.as_str(),
        "error": row.error,
        "handled_at": time(row.handled_at),
        "created_at": time(row.created_at),
        "updated_at": time(row.updated_at),
        "lead_status": row.lead_status.as_str(),
        "payload_order": serde_json::to_string(&order).unwrap(),
    })
}

#[tokio::test]
async fn form_submit() {
    let (site, now) = site("blog");
    let expected = fixture("blog", "form-submit.json");
    let (target, request) = fixture_post(&expected).await;
    let answer = site.submit(&request, &target, now).await.unwrap();
    let SubmitAnswer::Accepted { submission: Some(id) } = answer else { panic!("not accepted: {answer:?}") };
    // The handler sends the visitor back (302); the team's side runs after the response.
    assert_eq!(expected["response"]["status"], 302);
    site.deliver_submission(id, now).await.unwrap();

    let row = site.store.submission(id).await.unwrap().unwrap();
    assert_eq!(vec![as_php_row(&row)], *expected["db"]["tbtop_form_submissions"].as_array().unwrap());
}

#[tokio::test]
async fn form_invalid() {
    let (site, now) = site("blog");
    let expected = fixture("blog", "form-invalid.json");
    let (target, request) = fixture_post(&expected).await;
    let SubmitAnswer::Invalid(errors) = site.submit(&request, &target, now).await.unwrap() else {
        panic!("not invalid");
    };
    assert_eq!(expected["response"]["status"], 422);
    let body = json!({ "message": errors.to_string(), "errors": errors.errors() });
    assert_eq!(body, expected["response"]["body"]);
}

#[tokio::test]
async fn honeypot_looks_accepted_and_keeps_nothing() {
    let (site, now) = site("blog");
    let expected = fixture("blog", "form-submit.json");
    let mut body = expected["request"]["body"].clone();
    body["website"] = json!("http://spam.example");
    let (target, request) = form_post(expected["request"]["uri"].as_str().unwrap(), &body).await;
    let answer = site.submit(&request, &target, now).await.unwrap();
    assert!(matches!(answer, SubmitAnswer::Accepted { submission: None }), "{answer:?}");
}

#[tokio::test]
async fn unknown_block_or_page_is_not_found() {
    let (site, now) = site("blog");
    let (mut target, request) = fixture_post(&fixture("blog", "form-submit.json")).await;
    target.block = "01JGOLDEN00000000000HERO02".into();
    assert!(matches!(site.submit(&request, &target, now).await.unwrap(), SubmitAnswer::NotFound));
    target.page = "999".into();
    assert!(matches!(site.submit(&request, &target, now).await.unwrap(), SubmitAnswer::NotFound));
}
