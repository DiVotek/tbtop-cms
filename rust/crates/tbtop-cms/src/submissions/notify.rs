//! The team's side of a submission: the `form.submission` notification, who gets it, the
//! delivery after the visitor's answer, and the admin's retry. A port of PHP
//! `SubmissionNotifier`, `FormSubmissionRecipients` and `SubmissionRetrier`.

use serde::{Deserialize, Serialize};
use serde_json::Value;

use super::{SubmitContext, lead_contact, lead_label, lead_name};
use crate::notifications::{
    Action, Audience, BellTo, Delivery, DeliveryStage, Format, NotificationType, Recipient, Rendered,
};
use crate::richtext::escape;
use crate::settings::SettingsMap;
use crate::site::{Site, SiteError};
use crate::store::{Claim, SubmissionChange, SubmissionRow, SubmissionStatus};

pub const FORM_SUBMISSION: &str = "form.submission";

/// A pending or sending submission untouched this long (seconds) is taken over by a retry:
/// the worker that should have finished it died.
pub const STALE_AFTER: i64 = 15 * 60;

/// The admin's UI locale: every recipient is staff. The panel has one locale for now.
const ADMIN_LOCALE: &str = "en";

const TITLE: &str = "New form submission";

/// What a `form.submission` template reads; plain values only.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct FormSubmissionPayload {
    /// `name · email`, or `—`.
    pub lead_identity: String,
    pub lead_name: String,
    /// The email, else a phone.
    pub lead_contact: String,
    pub page_name: String,
    /// The page's locale (data, not the reader's).
    pub locale: String,
    pub submitted_at: String,
    /// Each submitted value, in the form's order, with its label in the reader's locale.
    pub fields: Vec<SubmittedField>,
    pub action_url: String,
    pub action_label: String,
}

#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct SubmittedField {
    pub key: String,
    pub label: String,
    pub value: String,
}

/// `form.submission`: staff only, bell by default, an HTML mail and a short message.
pub struct FormSubmissionType;

impl NotificationType for FormSubmissionType {
    fn label(&self, _locale: &str) -> String {
        TITLE.into()
    }

    fn group(&self) -> &str {
        "forms"
    }

    fn render(&self, payload: &Value, format: Format, _locale: &str) -> Result<Option<Rendered>, String> {
        let p: FormSubmissionPayload = serde_json::from_value(payload.clone()).map_err(|e| e.to_string())?;
        let body = match format {
            Format::Html => html(&p),
            Format::Short => short(&p),
            Format::Text => return Ok(None),
        };
        let action = Some(Action { label: p.action_label.clone(), url: p.action_url.clone() });
        Ok(Some(Rendered { subject: TITLE.into(), body, action }))
    }
}

/// `notifications/form-submission/html.blade.php`.
fn html(p: &FormSubmissionPayload) -> String {
    let line = |label: &str, value: &str| format!("<p><strong>{}:</strong> {value}</p>\n", escape(label));
    let mut out = String::new();
    for field in &p.fields {
        out.push_str(&line(&field.label, &escape(&field.value).replace('\n', "<br />\n")));
    }
    out.push_str(&line("Page", &escape(&p.page_name)));
    out.push_str(&line("Locale", &escape(&p.locale)));
    out.push_str(&line("Submitted", &escape(&p.submitted_at)));
    out.push_str(&format!("<p><a href=\"{}\">View submission</a></p>\n", escape(&p.action_url)));
    out
}

/// `notifications/form-submission/short.blade.php` (Telegram HTML; the bell strips it).
fn short(p: &FormSubmissionPayload) -> String {
    let mut lines = vec![format!("<b>{TITLE}</b>")];
    if p.lead_name.is_empty() && p.lead_contact.is_empty() {
        lines.push(escape(&p.lead_identity));
    }
    lines.extend([&p.lead_name, &p.lead_contact].into_iter().filter(|s| !s.is_empty()).map(|s| escape(s)));
    lines.push(format!("Page: {}", escape(&p.page_name)));
    lines.push(escape(&p.action_url));
    lines.join("\n")
}

/// The recipients of `form.submission` for the enabled channels, and which enabled channel
/// has nobody to send to (an error, not a silent no-op).
struct Recipients {
    list: Vec<Recipient>,
    errors: Vec<String>,
}

fn recipients(enabled: &[String], settings: &SettingsMap) -> Recipients {
    let on = |key: &str| enabled.iter().any(|k| k == key);
    let staff = || Recipient::new(Audience::Staff, ADMIN_LOCALE);
    let mut out = Recipients { list: Vec::new(), errors: Vec::new() };
    if on("bell") {
        // No admin users in the panel yet: one entry every user sees.
        out.list.push(staff().bell(BellTo::Panel));
    }
    if on("mail") {
        let emails = list_setting(settings.get("notifications.mail.recipients"))
            .into_iter()
            .filter(|e| is_email(e))
            .collect::<Vec<_>>();
        if emails.is_empty() {
            out.errors.push("Mail notifications are enabled but no recipients are configured.".into());
        }
        out.list.extend(emails.into_iter().map(|email| staff().email(email)));
    }
    if on("telegram") {
        let token = settings.get("notifications.telegram.bot_token").and_then(Value::as_str).unwrap_or_default();
        let chats = chat_ids(settings.get("notifications.telegram.chat_ids"));
        if token.is_empty() || chats.is_empty() {
            out.errors
                .push("Telegram notifications are enabled but the bot token or chat IDs are not configured.".into());
        } else {
            out.list.extend(chats.into_iter().map(|chat| staff().chat(chat)));
        }
    }
    out
}

/// A list setting: a JSON array (the tags field), or text split on `,`, `;` and new lines.
pub(crate) fn list_setting(value: Option<&Value>) -> Vec<String> {
    let pieces: Vec<String> = match value {
        Some(Value::Array(items)) => items.iter().filter_map(Value::as_str).map(str::to_string).collect(),
        Some(Value::String(text)) => text.split([',', ';', '\n', '\r']).map(str::to_string).collect(),
        _ => Vec::new(),
    };
    pieces.into_iter().map(|p| p.trim().to_string()).filter(|p| !p.is_empty()).collect()
}

pub(crate) fn is_email(text: &str) -> bool {
    let Some((local, domain)) = text.split_once('@') else { return false };
    !local.is_empty() && domain.contains('.') && !domain.starts_with('.') && !text.contains(char::is_whitespace)
}

/// Chat ids, each maybe labelled after `#` (`123456789 # Dima`); a group id is negative.
pub(crate) fn chat_ids(value: Option<&Value>) -> Vec<String> {
    let mut ids = Vec::new();
    for piece in list_setting(value) {
        let id = piece.split('#').next().unwrap_or_default().trim().to_string();
        let digits = id.strip_prefix('-').unwrap_or(&id);
        if !digits.is_empty() && digits.chars().all(|c| c.is_ascii_digit()) && !ids.contains(&id) {
            ids.push(id);
        }
    }
    ids
}

/// What an admin's retry did.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum RetryOutcome {
    /// Gone, already being retried, or not failed (and not stale).
    NotRetryable,
    Handled,
    Failed(String),
}

impl Site {
    /// The team's side of a stored submission, after the visitor has their answer: the
    /// `form.submission` notification on every enabled channel. Takes the row only while it
    /// is pending (a failed handler already settled it); ends it `handled`, or `failed` with
    /// every distinct channel error.
    pub async fn deliver_submission(&self, id: i64, now: i64) -> Result<(), SiteError> {
        if !self.claim_submission(id, SubmissionStatus::Pending.into(), now).await? {
            return Ok(());
        }
        let error = match self.notify_submission(id, now).await {
            Ok(errors) => joined(errors),
            Err(e) => {
                tracing::error!(submission = id, error = %e, "form.notify.failed");
                Some(e.to_string())
            }
        };
        self.release_submission(id, error, now).await
    }

    /// Whether a retry would take the row now: failed, or pending/sending and left stale.
    pub fn is_retryable(row: &SubmissionRow, now: i64) -> bool {
        match row.status {
            SubmissionStatus::Failed => true,
            SubmissionStatus::Pending | SubmissionStatus::Processing => {
                row.updated_at.is_some_and(|at| at < now - STALE_AFTER)
            }
            SubmissionStatus::Handled => false,
        }
    }

    /// Runs both sides again: the block's handler unless it already succeeded (it is not
    /// idempotent), then the notification. A failing handler stops there: the team is not
    /// told about a submission the block did not take.
    pub async fn retry_submission(&self, id: i64, now: i64) -> Result<RetryOutcome, SiteError> {
        let stale = Some(now - STALE_AFTER);
        let claims = [
            SubmissionStatus::Failed.into(),
            Claim { status: SubmissionStatus::Pending, updated_before: stale },
            Claim { status: SubmissionStatus::Processing, updated_before: stale },
        ];
        let mut taken = false;
        for claim in claims {
            if self.claim_submission(id, claim, now).await? {
                taken = true;
                break;
            }
        }
        if !taken {
            return Ok(RetryOutcome::NotRetryable);
        }
        let error = match self.rerun_submission(id, now).await {
            Ok(error) => error,
            Err(e) => {
                tracing::error!(submission = id, error = %e, "form.retry.failed");
                Some(e.to_string())
            }
        };
        self.release_submission(id, error.clone(), now).await?;
        Ok(error.map_or(RetryOutcome::Handled, RetryOutcome::Failed))
    }

    async fn rerun_submission(&self, id: i64, now: i64) -> Result<Option<String>, SiteError> {
        let Some(row) = self.store.submission(id).await? else {
            return Ok(Some("Submission no longer exists.".into()));
        };
        let page = match row.page_id {
            Some(page_id) => self.store.page(page_id).await?,
            None => None,
        };
        let Some(page) = page else { return Ok(Some("Page no longer exists.".into())) };
        let locales = self.locales_for(&row.locale).await?;
        let Some(located) = self.locate(&page, &row.block_id, &locales).await? else {
            return Ok(Some("Form block no longer exists on the page.".into()));
        };
        if row.handled_at.is_none() {
            let form = located.block.as_form().expect("located blocks are forms");
            let ctx = SubmitContext::retry(self.origin(page, &locales, &row.block_id, &located.kind, now), id);
            if let Err(e) = form.rerun(&row.payload, &located.data, &ctx).await {
                return Ok(Some(e.to_string()));
            }
            let handled = SubmissionChange { handled: true, ..SubmissionChange::default() };
            self.store.update_submissions(&[id], &handled, None, now).await?;
        }
        Ok(joined(self.notify_submission(id, now).await?))
    }

    /// Sends `form.submission` for the row; returns every distinct error, misconfigured
    /// channels first.
    async fn notify_submission(&self, id: i64, now: i64) -> Result<Vec<String>, SiteError> {
        let Some(row) = self.store.submission(id).await? else { return Ok(Vec::new()) };
        let enabled = self.enabled_channels(FORM_SUBMISSION).await?;
        let built = recipients(&enabled, &self.settings_map().await?);
        let payload = serde_json::to_value(self.submission_payload(&row, now).await?)
            .map_err(|e| SiteError::Notification(e.to_string()))?;
        let deliveries = self.notify(FORM_SUBMISSION, &payload, &built.list, now).await?;
        let mut errors = built.errors;
        for error in deliveries.iter().filter(|d| d.failed()).map(|d| self.delivery_error(d)) {
            if !errors.contains(&error) {
                errors.push(error);
            }
        }
        Ok(errors)
    }

    async fn submission_payload(&self, row: &SubmissionRow, now: i64) -> Result<FormSubmissionPayload, SiteError> {
        let page = match row.page_id {
            Some(id) => self.store.page(id).await?,
            None => None,
        };
        let page_name = page
            .as_ref()
            .and_then(|p| p.name_in(ADMIN_LOCALE))
            .unwrap_or_else(|| format!("Page #{}", row.page_id.unwrap_or_default()));
        let labels = self.submission_labels(row, ADMIN_LOCALE).await?;
        let fields = row
            .payload
            .iter()
            .map(|(key, value)| SubmittedField {
                key: key.clone(),
                label: labels
                    .iter()
                    .find(|(k, label)| k == key && !label.trim().is_empty())
                    .map_or_else(|| key.clone(), |(_, label)| label.clone()),
                value: display(value),
            })
            .collect();
        let submitted = chrono::DateTime::from_timestamp(row.created_at.unwrap_or(now), 0).unwrap_or_default();
        let admin = format!("{}/{}", self.config.base_url(), self.config.admin_path.trim_matches('/'));
        Ok(FormSubmissionPayload {
            lead_identity: lead_label(&row.payload).unwrap_or_else(|| "—".into()),
            lead_name: lead_name(&row.payload).unwrap_or_default(),
            lead_contact: lead_contact(&row.payload).unwrap_or_default(),
            page_name,
            locale: row.locale.clone(),
            submitted_at: submitted.format("%b %-d, %Y %H:%M").to_string(),
            fields,
            action_url: format!("{admin}/cms/submissions/{}", row.id),
            action_label: "View submission".into(),
        })
    }

    /// A failed delivery as the inbox shows it.
    fn delivery_error(&self, delivery: &Delivery) -> String {
        let error = delivery.error.as_deref().unwrap_or_default();
        let name = match delivery.channel.as_str() {
            "mail" => "Mail".to_string(),
            "telegram" => "Telegram".to_string(),
            "bell" => "Bell".to_string(),
            key => self.registries.channels.get(key).map_or_else(|| key.to_string(), |c| c.label().to_string()),
        };
        match (delivery.stage, delivery.channel.as_str()) {
            (DeliveryStage::Render, _) => format!("Couldn't render the {name} notification: {error}"),
            (DeliveryStage::Send, "mail") => format!("Mail delivery failed: {error}"),
            (DeliveryStage::Send, "telegram") => format!("Telegram delivery failed: {error}"),
            (DeliveryStage::Send, "bell") => format!("Bell notification failed: {error}"),
            (DeliveryStage::Send, _) => format!("{name} delivery failed: {error}"),
        }
    }

    async fn claim_submission(&self, id: i64, claim: Claim, now: i64) -> Result<bool, SiteError> {
        let processing = SubmissionChange { status: Some(SubmissionStatus::Processing), ..SubmissionChange::default() };
        Ok(self.store.update_submissions(&[id], &processing, Some(claim), now).await? > 0)
    }

    async fn release_submission(&self, id: i64, error: Option<String>, now: i64) -> Result<(), SiteError> {
        let status = if error.is_some() { SubmissionStatus::Failed } else { SubmissionStatus::Handled };
        let outcome = SubmissionChange { status: Some(status), error: Some(error), ..SubmissionChange::default() };
        self.store.update_submissions(&[id], &outcome, Some(SubmissionStatus::Processing.into()), now).await?;
        Ok(())
    }
}

fn joined(errors: Vec<String>) -> Option<String> {
    (!errors.is_empty()).then(|| errors.join(" | "))
}

/// A submitted value as text: a scalar as is, a list or an object as JSON.
fn display(value: &Value) -> String {
    match value {
        Value::String(s) => s.clone(),
        Value::Null => String::new(),
        Value::Bool(b) => if *b { "1" } else { "" }.into(),
        Value::Number(n) => n.to_string(),
        other => other.to_string(),
    }
}
