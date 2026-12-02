//! The team's side of a form submission: `form.submission` on the enabled channels, the
//! delivery log, misconfigured channels, a host channel, and the admin's retry.

#[allow(dead_code)]
mod golden;

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use golden::fixture;
use pretty_assertions::assert_eq;
use serde_json::{Value, json};
use tbtop_cms::notifications::{Channel, ChannelContext, Format, Recipient, Rendered};
use tbtop_cms::registry::{Discover, Registries};
use tbtop_cms::store::{MemoryStore, SubmissionStatus};
use tbtop_cms::submissions::{RetryOutcome, STALE_AFTER, SubmitAnswer, SubmitRequest};
use tbtop_cms::{Site, SiteConfig};

/// A host channel that records what it got and fails while `fail` is set.
#[derive(Default)]
struct Pager {
    fail: Arc<AtomicBool>,
    sent: Arc<std::sync::Mutex<Vec<Rendered>>>,
}

impl Channel for Pager {
    fn label(&self) -> &str {
        "Pager"
    }

    fn format(&self) -> Format {
        Format::Short
    }

    fn supports(&self, to: &Recipient) -> bool {
        to.bell.is_some()
    }

    async fn send(&self, message: &Rendered, _to: &Recipient, _ctx: &ChannelContext<'_>) -> Result<(), String> {
        if self.fail.load(Ordering::SeqCst) {
            return Err("pager offline".into());
        }
        self.sent.lock().unwrap().push(message.clone());
        Ok(())
    }
}

async fn submitted(site: &Site, now: i64) -> i64 {
    let expected = fixture("blog", "form-submit.json");
    let uri = expected["request"]["uri"].as_str().unwrap();
    let segments: Vec<&str> = uri.trim_start_matches("/_cms/forms/").split('/').collect();
    let request = SubmitRequest {
        locale: segments[0].into(),
        page: segments[1].into(),
        block: segments[2].into(),
        input: expected["request"]["body"].as_object().unwrap().clone(),
    };
    let SubmitAnswer::Accepted { submission: Some(id) } = site.submit(&request, now).await.unwrap() else {
        panic!("not accepted");
    };
    id
}

/// The golden `blog` site, its store (for the log), and `now`; `extend` adds host entries.
fn site_with(extend: impl FnOnce(&Registries)) -> (Site, Arc<MemoryStore>, i64) {
    let (store, now) = tbtop_cms::store::golden::load(&fixture("blog", "input.json"));
    let store = Arc::new(store);
    let registries = Registries::default();
    registries.discover(&Discover::Crates(vec!["tbtop_cms".into()])).unwrap();
    extend(&registries);
    let config = SiteConfig { base_url: Some("http://localhost".into()), debug: Some(false), ..SiteConfig::default() };
    (Site { registries: Arc::new(registries), store: store.clone(), config }, store, now)
}

fn site() -> (Site, i64) {
    let (site, _, now) = site_with(|_| {});
    (site, now)
}

async fn channels(site: &Site, keys: &[&str]) {
    site.save_settings([("notifications.form.submission.channels".to_string(), json!(keys))]).await.unwrap();
}

#[tokio::test]
async fn a_submission_rings_the_bell_by_default() {
    let (site, store, now) = site_with(|_| {});
    let id = submitted(&site, now).await;
    site.deliver_submission(id, now).await.unwrap();

    let row = site.store.submission(id).await.unwrap().unwrap();
    assert_eq!((row.status, row.error), (SubmissionStatus::Handled, None));
    let bells = site.store.bells(None, 10).await.unwrap();
    assert_eq!(bells.len(), 1);
    assert_eq!(bells[0].title, "New form submission");
    assert_eq!(bells[0].user_id, None);
    let body = bells[0].body.clone().unwrap();
    assert!(!body.contains('<') && !body.contains("http"), "plain text without the link: {body}");
    assert!(body.contains("Page: "), "{body}");
    assert_eq!(
        bells[0].actions,
        json!([{ "label": "View submission", "url": format!("http://localhost/admin/cms/submissions/{id}") }])
    );
    let log = store.notification_log.read().unwrap().clone();
    assert_eq!(log.len(), 1);
    assert_eq!((log[0].channel.as_str(), log[0].recipient.as_str(), log[0].status.as_str()), ("bell", "panel", "sent"));
}

#[tokio::test]
async fn an_enabled_channel_with_nobody_to_send_to_fails_the_submission() {
    let (site, now) = site();
    channels(&site, &["bell", "mail", "telegram"]).await;
    let id = submitted(&site, now).await;
    site.deliver_submission(id, now).await.unwrap();

    let row = site.store.submission(id).await.unwrap().unwrap();
    assert_eq!(row.status, SubmissionStatus::Failed);
    assert_eq!(
        row.error.as_deref(),
        Some(
            "Mail notifications are enabled but no recipients are configured. | \
             Telegram notifications are enabled but the bot token or chat IDs are not configured."
        )
    );
    // The bell still went out.
    assert_eq!(site.store.bells(None, 10).await.unwrap().len(), 1);
}

#[tokio::test]
async fn no_channel_at_all_is_a_complete_delivery() {
    let (site, now) = site();
    channels(&site, &[]).await;
    let id = submitted(&site, now).await;
    site.deliver_submission(id, now).await.unwrap();
    assert_eq!(site.store.submission(id).await.unwrap().unwrap().status, SubmissionStatus::Handled);
    assert!(site.store.bells(None, 10).await.unwrap().is_empty());
}

#[tokio::test]
async fn a_failing_host_channel_fails_the_submission_and_a_retry_sends_again() {
    let pager = Pager::default();
    let (fail, sent) = (pager.fail.clone(), pager.sent.clone());
    let (site, store, now) = site_with(|registries| registries.channels.register("pager", pager).unwrap());
    // A host channel reaches the recipients the bell has.
    channels(&site, &["bell", "pager"]).await;

    fail.store(true, Ordering::SeqCst);
    let id = submitted(&site, now).await;
    site.deliver_submission(id, now).await.unwrap();
    let row = site.store.submission(id).await.unwrap().unwrap();
    assert_eq!(row.status, SubmissionStatus::Failed);
    assert_eq!(row.error.as_deref(), Some("Pager delivery failed: pager offline"));
    assert!(Site::is_retryable(&row, now));
    let log = store.notification_log.read().unwrap().clone();
    let pager_log: Vec<_> = log.iter().filter(|r| r.channel == "pager").collect();
    assert_eq!((pager_log[0].status.as_str(), pager_log[0].error.as_deref()), ("failed", Some("pager offline")));

    fail.store(false, Ordering::SeqCst);
    assert_eq!(site.retry_submission(id, now).await.unwrap(), RetryOutcome::Handled);
    let row = site.store.submission(id).await.unwrap().unwrap();
    assert_eq!((row.status, row.error), (SubmissionStatus::Handled, None));
    let sent = sent.lock().unwrap().clone();
    assert_eq!(sent.len(), 1);
    assert!(sent[0].body.starts_with("<b>New form submission</b>\n"), "{}", sent[0].body);

    // Nothing left to retry.
    assert_eq!(site.retry_submission(id, now).await.unwrap(), RetryOutcome::NotRetryable);
}

#[tokio::test]
async fn a_pending_submission_is_retried_only_once_stale() {
    let (site, now) = site();
    let id = submitted(&site, now).await;
    // The worker that should deliver it never ran.
    let row = site.store.submission(id).await.unwrap().unwrap();
    assert_eq!(row.status, SubmissionStatus::Pending);
    assert!(!Site::is_retryable(&row, now));
    assert_eq!(site.retry_submission(id, now).await.unwrap(), RetryOutcome::NotRetryable);

    let later = now + STALE_AFTER + 1;
    assert!(Site::is_retryable(&row, later));
    assert_eq!(site.retry_submission(id, later).await.unwrap(), RetryOutcome::Handled);
    assert_eq!(site.store.bells(None, 10).await.unwrap().len(), 1);
}

#[tokio::test]
async fn the_mail_template_lists_the_fields_with_their_labels() {
    let (site, now) = site();
    let id = submitted(&site, now).await;
    let kind = site.registries.notification_types.get("form.submission").unwrap();
    let row = site.store.submission(id).await.unwrap().unwrap();
    let payload = json!({
        "leadIdentity": "Ada · ada@example.test",
        "leadName": "Ada",
        "leadContact": "ada@example.test",
        "pageName": "Home",
        "locale": row.locale,
        "submittedAt": "Dec 2, 2026 12:00",
        "fields": [{ "key": "message", "label": "Message", "value": "Hi <there>\nsecond line" }],
        "actionUrl": "http://localhost/admin/cms/submissions/1",
        "actionLabel": "View submission",
    });
    let mail = kind.render(&payload, Format::Html, "en").unwrap().unwrap();
    assert_eq!(mail.subject, "New form submission");
    assert_eq!(
        mail.body,
        "<p><strong>Message:</strong> Hi &lt;there&gt;<br />\nsecond line</p>\n\
         <p><strong>Page:</strong> Home</p>\n\
         <p><strong>Locale:</strong> en</p>\n\
         <p><strong>Submitted:</strong> Dec 2, 2026 12:00</p>\n\
         <p><a href=\"http://localhost/admin/cms/submissions/1\">View submission</a></p>\n"
    );
    assert_eq!(kind.render(&payload, Format::Text, "en").unwrap(), None);
    assert!(kind.render(&Value::Null, Format::Html, "en").is_err());
}
