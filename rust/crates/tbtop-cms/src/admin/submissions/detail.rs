//! `/admin/cms/submissions/{submission}`: one submission. Opening a new one marks it read.

use serde_json::Value;
use tbtop_admin::prelude::*;

use super::{SubmissionsPage, lead_status_label};
use crate::site::Site;
use crate::store::{LeadStatus, SubmissionChange, SubmissionRow, SubmissionStatus};
use crate::submissions::RetryOutcome;

pub struct SubmissionPage {
    pub(in crate::admin) site: Site,
}

#[async_trait]
impl Page for SubmissionPage {
    fn path(&self) -> &str {
        "cms/submissions/{submission}"
    }

    fn title(&self) -> &str {
        "Submission"
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let id: i64 = s
            .ctx
            .param("submission")
            .and_then(|p| p.parse().ok())
            .ok_or_else(|| AdminError::not_found("No submission."))?;
        let mut row = self
            .site
            .store
            .submission(id)
            .await
            .map_err(internal)?
            .ok_or_else(|| AdminError::not_found("No submission."))?;
        if row.lead_status == LeadStatus::New {
            self.set_lead_status(id, LeadStatus::Read).await?;
            row.lead_status = LeadStatus::Read;
        }
        let reload = Self::url(&s.ctx, &[("submission", &id)])?;
        let inbox = SubmissionsPage::url(&s.ctx, &[])?;
        Ok(s.stack((
            self.meta(s, &row, &reload).await?,
            self.payload(s, &row).await?,
            self.status(s, &row, &reload),
            self.footer(s, id, &inbox),
        )))
    }
}

impl SubmissionPage {
    async fn meta(&self, s: &S, row: &SubmissionRow, reload: &str) -> Result<Node, AdminError> {
        let page = match row.page_id {
            Some(id) => self.site.store.page(id).await.map_err(internal)?,
            None => None,
        };
        let page = page.map_or_else(
            || "Deleted page".to_string(),
            |p| p.name_in("en").unwrap_or_else(|| format!("Page #{}", p.id)),
        );
        let submitted = row
            .created_at
            .and_then(|t| chrono::DateTime::from_timestamp(t, 0))
            .map(|t| t.format("%Y-%m-%d %H:%M UTC").to_string())
            .unwrap_or_default();
        let delivery = s.display_value(row.status.as_str()).badge([
            ("pending", BadgeSpec::new("Pending", Color::Warning)),
            ("processing", BadgeSpec::new("Sending", Color::Warning)),
            ("handled", BadgeSpec::new("Handled", Color::Success)),
            ("failed", BadgeSpec::new("Failed", Color::Danger)),
        ]);
        let mut rows = vec![
            meta_row(s, "Page", s.display_value(page).into_node()),
            meta_row(s, "Form", s.display_value(row.kind.clone()).into_node()),
            meta_row(s, "Locale", s.display_value(row.locale.clone()).into_node()),
            meta_row(s, "Submitted", s.display_value(submitted).into_node()),
            meta_row(s, "Delivery", delivery.into_node()),
        ];
        if row.status == SubmissionStatus::Failed {
            rows.push(meta_row(s, "Error", s.display_value(row.error.clone().unwrap_or_default()).into_node()));
        }
        if Site::is_retryable(row, laravel::now().timestamp().as_second()) {
            rows.push(s.actions_row([self.retry_action(s, row.id, reload)]).into_node());
        }
        Ok(s.section().title(format!("Submission #{}", row.id)).variant(SectionVariant::Card).schema(rows).into_node())
    }

    /// Runs the handler (unless it already succeeded) and the notifications again.
    fn retry_action(&self, s: &S, id: i64, reload: &str) -> ActionBuilder {
        let (site, reload) = (self.site.clone(), reload.to_string());
        s.action("retrySubmission").label("Retry").icon("refresh-cw").on_click(move |_| {
            let (site, reload) = (site.clone(), reload.clone());
            async move {
                let now = laravel::now().timestamp().as_second();
                let outcome = site.retry_submission(id, now).await.map_err(internal)?;
                Ok(retry_effects(outcome).redirect(reload))
            }
        })
    }

    async fn payload(&self, s: &S, row: &SubmissionRow) -> Result<Node, AdminError> {
        let labels = self.site.submission_labels(row, "en").await.map_err(internal)?;
        let entries: Vec<(String, Value)> = row
            .payload
            .iter()
            .map(|(name, value)| {
                let label = labels.iter().find(|(n, _)| n == name).map_or(name.as_str(), |(_, l)| l.as_str());
                let text = match value {
                    Value::String(text) => text.clone(),
                    other => other.to_string(),
                };
                (label.to_string(), Value::from(text))
            })
            .collect();
        Ok(s.section()
            .title("Submitted values")
            .variant(SectionVariant::Card)
            .schema(s.display_key_value(entries))
            .into_node())
    }

    /// The current status, and a button for each other one.
    fn status(&self, s: &S, row: &SubmissionRow, reload: &str) -> Node {
        let buttons: Vec<ActionBuilder> = LeadStatus::ALL
            .iter()
            .filter(|&&status| status != row.lead_status)
            .map(|&status| {
                let (site, reload, id) = (self.site.clone(), reload.to_string(), row.id);
                s.action(format!("lead_{}", status.as_str()))
                    .label(format!("Mark as {}", lead_status_label(status).to_lowercase()))
                    .on_click(move |_| {
                        let (site, reload) = (site.clone(), reload.clone());
                        async move {
                            SubmissionPage { site }.set_lead_status(id, status).await?;
                            let message = format!("Status updated to {}", lead_status_label(status).to_lowercase());
                            Ok(Effects::new().notify(message).redirect(reload))
                        }
                    })
            })
            .collect();
        let current = format!("Status: {}", lead_status_label(row.lead_status));
        s.section()
            .title("Status")
            .variant(SectionVariant::Card)
            .schema((s.display_text(current), s.actions_row(buttons)))
            .into_node()
    }

    fn footer(&self, s: &S, id: i64, inbox: &str) -> Node {
        let (site, back_to) = (self.site.clone(), inbox.to_string());
        let delete = s
            .action("deleteSubmission")
            .label("Delete")
            .icon("trash")
            .color(Color::Danger)
            .confirm("Delete this submission permanently?", Some("This cannot be undone."))
            .on_click(move |_| {
                let (site, back_to) = (site.clone(), back_to.clone());
                async move {
                    site.store.delete_submissions(&[id]).await.map_err(internal)?;
                    Ok(Effects::new().notify("Submission deleted").redirect(back_to))
                }
            });
        let back = s.action("back").label("Back to inbox").url(inbox);
        s.flex().justify(Justify::End).gap(2).schema((delete, s.spacer(), back)).into_node()
    }

    async fn set_lead_status(&self, id: i64, status: LeadStatus) -> Result<(), AdminError> {
        let change = SubmissionChange { lead_status: Some(status), ..SubmissionChange::default() };
        let now = laravel::now().timestamp().as_second();
        self.site.store.update_submissions(&[id], &change, None, now).await.map_err(internal)?;
        Ok(())
    }
}

fn meta_row(s: &S, label: &str, value: Node) -> Node {
    s.flex().gap(2).align(Align::Center).schema((s.display_text(label).variant(TextVariant::Muted), value)).into_node()
}

fn internal(e: impl std::error::Error + Send + Sync + 'static) -> AdminError {
    AdminError::internal(e)
}

/// The toast of a retry: success only when the retry ran and went through.
fn retry_effects(outcome: RetryOutcome) -> Effects {
    match outcome {
        RetryOutcome::Handled => Effects::new().notify("Submission retried successfully"),
        RetryOutcome::Failed(error) => {
            Effects::new().notify_level(format!("Retry failed: {error}"), NotifyLevel::Error)
        }
        RetryOutcome::NotRetryable => Effects::new()
            .notify_level("This submission is already being retried or no longer needs a retry", NotifyLevel::Warning),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn level(outcome: RetryOutcome) -> Value {
        retry_effects(outcome).to_value()[0]["level"].clone()
    }

    #[test]
    fn only_a_retry_that_went_through_is_a_success_toast() {
        assert_eq!(level(RetryOutcome::Handled), "success");
        assert_eq!(level(RetryOutcome::Failed("smtp down".into())), "error");
        assert_eq!(level(RetryOutcome::NotRetryable), "warning");
    }
}
