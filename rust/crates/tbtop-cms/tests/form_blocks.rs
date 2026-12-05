//! Form blocks on a typed Request: validation from the Request and the block's data, what
//! `ctx.save` stores, and the answer when `handle` fails before or after the save.

#[allow(dead_code)]
mod golden;

use std::sync::Arc;

use golden::{fixture, form_post};
use pretty_assertions::assert_eq;
use serde::Serialize;
use serde_json::{Value, json};
use tbtop_cms::prelude::*;
use tbtop_cms::registry::{Discover, Registries};
use tbtop_cms::store::{MemoryStore, SubmissionStatus};
use tbtop_cms::submissions::{RetryOutcome, SubmitAnswer};
use tbtop_cms::{Site, SiteConfig};

/// A callback request: a phone, and a consent box that is checked but not kept (a skipped
/// field needs a default: a retry decodes the stored payload).
#[laravel::input]
#[validate(anyone)]
#[derive(Serialize)]
pub struct StoreCallback {
    #[validate(required, max_length(40))]
    pub phone: String,
    #[validate(accepted)]
    #[serde(default, skip_serializing)]
    pub consent: bool,
}

/// Nothing but a Request: validates and saves.
#[block(request = StoreCallback)]
#[derive(Default)]
pub struct CallbackBlock;

impl Block for CallbackBlock {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("heading")]
    }
}

/// A form built from its data: the topics an editor listed.
#[block]
#[derive(Default)]
pub struct TopicBlock;

impl Block for TopicBlock {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.tags("topics")]
    }
}

impl FormBlock for TopicBlock {
    type Request = Payload;

    async fn rules(&self, data: &Input, _: &SubmitContext, rules: SubmitRules) -> Result<SubmitRules, SubmitError> {
        Ok(rules.field("topic", [Rule::required(), Rule::one_of(data.strings("topics"))]).label("topic", "Topic"))
    }
}

/// Saves, then a CRM call fails.
#[block]
#[derive(Default)]
pub struct CrmDownBlock;

impl Block for CrmDownBlock {
    fn form(&self, _: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }
}

impl FormBlock for CrmDownBlock {
    type Request = StoreCallback;

    async fn handle(&self, input: StoreCallback, _: &Input, ctx: &SubmitContext) -> Result<(), SubmitError> {
        let submission = ctx.save(&input).await?;
        submission.mark(LeadStatus::Processed).await?;
        Err(SubmitError::new("CRM is down"))
    }
}

/// Fails before it saves anything.
#[block]
#[derive(Default)]
pub struct RefusesBlock;

impl Block for RefusesBlock {
    fn form(&self, _: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }
}

impl FormBlock for RefusesBlock {
    type Request = StoreCallback;

    async fn handle(&self, _: StoreCallback, _: &Input, _: &SubmitContext) -> Result<(), SubmitError> {
        Err(SubmitError::new("quota reached"))
    }
}

/// Keeps the lead in its own model, not in the inbox.
#[block]
#[derive(Default)]
pub struct ElsewhereBlock;

impl Block for ElsewhereBlock {
    fn form(&self, _: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }
}

impl FormBlock for ElsewhereBlock {
    type Request = StoreCallback;

    async fn handle(&self, _: StoreCallback, _: &Input, _: &SubmitContext) -> Result<(), SubmitError> {
        Ok(())
    }
}

const FORM: &str = "01JGOLDEN00000000000FORM01";

/// The golden `blog` site with the home page's form block swapped for `kind` with `data`.
fn site(kind: &str, data: Value) -> (Site, Arc<MemoryStore>, i64) {
    site_with(kind, data, |_| {})
}

/// [`site`], and `extend` registers more.
fn site_with(kind: &str, data: Value, extend: impl FnOnce(&Registries)) -> (Site, Arc<MemoryStore>, i64) {
    let mut input = fixture("blog", "input.json");
    let home = input["tables"]["tbtop_pages"].as_array_mut().unwrap().iter_mut().find(|p| p["id"] == 1).unwrap();
    let mut blocks: Value = serde_json::from_str(home["content"].as_str().unwrap()).unwrap();
    let form = blocks.as_array_mut().unwrap().iter_mut().find(|b| b["id"] == FORM).unwrap();
    form["kind"] = json!(kind);
    form["data"] = data;
    home["content"] = json!(blocks.to_string());

    let (store, now) = tbtop_cms::store::golden::load(&input);
    let store = Arc::new(store);
    let registries = Registries::default();
    registries.discover(&Discover::Crates(vec!["tbtop_cms".into(), "form_blocks".into()])).unwrap();
    extend(&registries);
    let config = SiteConfig { base_url: Some("http://localhost".into()), ..SiteConfig::default() };
    (Site { registries: Arc::new(registries), store: store.clone(), config }, store, now)
}

async fn submit(site: &Site, body: Value, now: i64) -> SubmitAnswer {
    let (target, request) = form_post(&format!("/_cms/forms/en/1/{FORM}"), &body).await;
    site.submit(&request, &target, now).await.unwrap()
}

fn rows(store: &MemoryStore) -> usize {
    store.submissions.read().unwrap().len()
}

#[tokio::test]
async fn a_block_with_only_a_request_validates_and_saves() {
    let (site, store, now) = site("Callback", json!({}));

    let SubmitAnswer::Invalid(errors) = submit(&site, json!({ "consent": true }), now).await else { panic!() };
    assert!(errors.errors().contains_key("phone"), "{errors:?}");
    assert_eq!(rows(&store), 0);

    let answer = submit(&site, json!({ "phone": "+380 44 000", "consent": true, "extra": "x" }), now).await;
    let SubmitAnswer::Accepted { submission: Some(id) } = answer else { panic!("{answer:?}") };
    let row = site.store.submission(id).await.unwrap().unwrap();
    // `consent` is checked but skipped on save; a field the Request does not know is dropped.
    assert_eq!(Value::Object(row.payload), json!({ "phone": "+380 44 000" }));
    assert_eq!((row.kind.as_str(), row.block_id.as_str(), row.locale.as_str()), ("Callback", FORM, "en"));
    assert!(row.handled_at.is_some());
}

#[tokio::test]
async fn a_rule_from_the_block_data_rejects_a_value_not_in_its_list() {
    let (site, store, now) = site("Topic", json!({ "topics": ["Sales", "Support"] }));

    let SubmitAnswer::Invalid(errors) = submit(&site, json!({ "topic": "Jobs" }), now).await else { panic!() };
    assert_eq!(errors.errors()["topic"], vec!["The selected Topic is invalid.".to_string()]);
    assert_eq!(rows(&store), 0);

    let answer = submit(&site, json!({ "topic": "Support", "spam": "x" }), now).await;
    let SubmitAnswer::Accepted { submission: Some(id) } = answer else { panic!("{answer:?}") };
    let row = site.store.submission(id).await.unwrap().unwrap();
    assert_eq!(Value::Object(row.payload.clone()), json!({ "topic": "Support" }), "only the named fields");
    assert_eq!(site.submission_labels(&row, "en").await.unwrap(), vec![("topic".into(), "Topic".into())]);
}

#[tokio::test]
async fn an_error_after_save_fails_the_row_and_looks_like_success() {
    let (site, store, now) = site("CrmDown", json!({}));
    let answer = submit(&site, json!({ "phone": "123", "consent": true }), now).await;
    let SubmitAnswer::Accepted { submission: Some(id) } = answer else { panic!("{answer:?}") };

    let row = site.store.submission(id).await.unwrap().unwrap();
    assert_eq!((row.status, row.error.as_deref()), (SubmissionStatus::Failed, Some("CRM is down")));
    assert_eq!(row.lead_status, LeadStatus::Processed);
    assert!(row.handled_at.is_none());
    // Delivery takes pending rows only: the failed one waits for an admin's retry.
    site.deliver_submission(id, now).await.unwrap();
    assert_eq!(site.store.submission(id).await.unwrap().unwrap().status, SubmissionStatus::Failed);

    // A retry runs `handle` on the stored row: `save` hands back that row, no second one.
    let outcome = site.retry_submission(id, now).await.unwrap();
    assert_eq!(outcome, RetryOutcome::Failed("CRM is down".into()));
    assert_eq!(rows(&store), 1);
}

#[tokio::test]
async fn an_error_before_save_keeps_nothing_and_shows_the_error() {
    let (site, store, now) = site("Refuses", json!({}));
    let answer = submit(&site, json!({ "phone": "123", "consent": true }), now).await;
    let SubmitAnswer::Failed { message } = answer else { panic!("{answer:?}") };
    assert_eq!(message, "Sorry, we could not process your submission. Please try again.");
    assert_eq!(rows(&store), 0);
}

#[tokio::test]
async fn a_block_that_does_not_save_leaves_no_rows() {
    let (site, store, now) = site("Elsewhere", json!({}));
    let answer = submit(&site, json!({ "phone": "123", "consent": true }), now).await;
    assert!(matches!(answer, SubmitAnswer::Accepted { submission: None }), "{answer:?}");
    assert_eq!(rows(&store), 0);
}

#[tokio::test]
async fn storing_off_saves_nothing_and_still_succeeds() {
    let (mut site, store, now) = site("Callback", json!({}));
    site.config.forms.store = false;
    let answer = submit(&site, json!({ "phone": "123", "consent": true }), now).await;
    assert!(matches!(answer, SubmitAnswer::Accepted { submission: None }), "{answer:?}");
    assert_eq!(rows(&store), 0);
}

#[tokio::test]
async fn storing_off_and_an_error_after_save_shows_the_error() {
    let (mut site, store, now) = site("CrmDown", json!({}));
    site.config.forms.store = false;
    let answer = submit(&site, json!({ "phone": "123", "consent": true }), now).await;
    assert!(matches!(answer, SubmitAnswer::Failed { .. }), "nothing to retry, so the visitor may resend: {answer:?}");
    assert_eq!(rows(&store), 0);
}

/// A topic picked from a list, lowercased by the Request before any rule sees it.
#[laravel::input]
#[validate(anyone)]
#[derive(Serialize)]
pub struct PickTopic {
    #[transform(lowercase)]
    #[validate(required, one_of("sales", "support"))]
    pub topic: String,
}

/// The same list again as a block rule from its data.
#[block(request = PickTopic)]
#[derive(Default)]
pub struct PickBlock;

impl Block for PickBlock {
    fn form(&self, _: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }
}

/// Checks the transformed value against the editor's list.
#[derive(Default)]
pub struct ListedPickBlock;

impl Block for ListedPickBlock {
    fn form(&self, _: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }
}

impl FormBlock for ListedPickBlock {
    type Request = PickTopic;

    async fn rules(&self, data: &Input, _: &SubmitContext, rules: SubmitRules) -> Result<SubmitRules, SubmitError> {
        Ok(rules.field("topic", [Rule::one_of(data.strings("topics"))]))
    }
}

#[tokio::test]
async fn the_request_transforms_before_its_rules_and_the_blocks() {
    let (site, _, now) = site("Pick", json!({}));
    let answer = submit(&site, json!({ "topic": "Sales" }), now).await;
    let SubmitAnswer::Accepted { submission: Some(id) } = answer else { panic!("{answer:?}") };
    assert_eq!(Value::Object(site.store.submission(id).await.unwrap().unwrap().payload), json!({ "topic": "sales" }));

    let (site, _, now) = site_with("ListedPick", json!({ "topics": ["sales"] }), |r| {
        r.blocks.register_form("ListedPick", ListedPickBlock).unwrap();
    });
    assert!(matches!(submit(&site, json!({ "topic": "Sales" }), now).await, SubmitAnswer::Accepted { .. }));
    let SubmitAnswer::Invalid(errors) = submit(&site, json!({ "topic": "Support" }), now).await else { panic!() };
    assert_eq!(errors.errors()["topic"], vec!["The selected topic is invalid.".to_string()], "one message, not two");
}

/// Only members (an `X-Member` header) may send it.
#[laravel::input]
#[derive(Serialize)]
pub struct MembersOnly {
    #[validate(required)]
    pub note: String,
}

impl laravel::validation::ValidatesRequest for MembersOnly {
    async fn authorize(request: &laravel::http::Request) -> laravel::Result<bool> {
        Ok(request.header("x-member").is_some())
    }
}

#[block(request = MembersOnly)]
#[derive(Default)]
pub struct MembersBlock;

impl Block for MembersBlock {
    fn form(&self, _: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }
}

#[tokio::test]
async fn a_refused_authorize_is_forbidden_and_keeps_nothing() {
    let (site, store, now) = site("Members", json!({}));
    let answer = submit(&site, json!({ "note": "hi" }), now).await;
    assert!(matches!(answer, SubmitAnswer::Forbidden), "{answer:?}");
    assert_eq!(rows(&store), 0);
}

/// Keeps a consent box out of the inbox but forgets `#[serde(default)]`.
#[laravel::input]
#[validate(anyone)]
#[derive(Serialize)]
pub struct NoDefault {
    #[validate(required)]
    pub phone: String,
    #[validate(accepted)]
    #[serde(skip_serializing)]
    pub consent: bool,
}

/// Saves, then fails, so the row waits for a retry.
#[block]
#[derive(Default)]
pub struct NoDefaultBlock;

impl Block for NoDefaultBlock {
    fn form(&self, _: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }
}

impl FormBlock for NoDefaultBlock {
    type Request = NoDefault;

    async fn handle(&self, input: NoDefault, _: &Input, ctx: &SubmitContext) -> Result<(), SubmitError> {
        ctx.save(&input).await?;
        Err(SubmitError::new("CRM is down"))
    }
}

#[tokio::test]
async fn a_retry_names_a_skipped_field_without_a_default() {
    let (site, _, now) = site("NoDefault", json!({}));
    let answer = submit(&site, json!({ "phone": "123", "consent": true }), now).await;
    let SubmitAnswer::Accepted { submission: Some(id) } = answer else { panic!("{answer:?}") };
    let RetryOutcome::Failed(error) = site.retry_submission(id, now).await.unwrap() else { panic!() };
    assert!(error.contains("no `consent`") && error.contains("#[serde(default)]"), "{error}");
}
