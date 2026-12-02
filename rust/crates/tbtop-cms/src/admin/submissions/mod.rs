//! `/admin/cms/submissions`: the inbox of form submissions, and a page per submission.
//! A port of PHP `FormSubmissionsPage` and `FormSubmissionPage` without the retry (it comes
//! with the notifications), comments and the audit log.

mod detail;

use std::sync::Arc;

use serde::Deserialize;
use serde_json::Value;
use tbtop_admin::prelude::*;

use crate::admin::driver::SubmissionsDriver;
use crate::site::Site;
use crate::store::{LeadStatus, SubmissionChange};
use crate::submissions::lead_label;

pub use detail::SubmissionPage;

/// The inbox table's source name.
pub const SUBMISSIONS_SOURCE: &str = "cms_submissions";

pub struct SubmissionsPage {
    pub(in crate::admin) site: Site,
}

/// The clicked row's key.
#[derive(Deserialize)]
struct RowKey {
    id: i64,
}

#[async_trait]
impl Page for SubmissionsPage {
    fn path(&self) -> &str {
        "cms/submissions"
    }

    fn title(&self) -> &str {
        "Form submissions"
    }

    fn nav_group(&self) -> Option<&str> {
        Some("Content")
    }

    fn icon(&self) -> Option<&str> {
        Some("inbox")
    }

    fn nav_sort(&self) -> i32 {
        30
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let detail = SubmissionPage::url(&s.ctx, &[("submission", &"__id__")])?;
        let mut tabs = vec![Tab::new("all").label("All")];
        tabs.extend(LeadStatus::ALL.iter().map(|&status| {
            Tab::new(status.as_str()).label(lead_status_label(status)).where_eq("lead_status", status.as_str())
        }));
        let table = s
            .table(SUBMISSIONS_SOURCE)
            .source(crate::admin::driver::source("tbtop_form_submissions"))
            .driver(Arc::new(SubmissionsDriver::new(&self.site, "en")))
            .columns([
                Column::new("payload").label("Lead").emphasized().format_using(|payload, _| {
                    let payload = match payload {
                        Value::String(raw) => serde_json::from_str(raw).unwrap_or(Value::Null),
                        other => other.clone(),
                    };
                    Value::from(payload.as_object().and_then(lead_label).unwrap_or_else(|| "Unknown lead".into()))
                }),
                Column::new("kind").label("Form"),
                Column::new("page").label("Page").uses(["page_id"]),
                Column::new("lead_status").label("Status").badge(lead_badges()),
                Column::new("created_at").label("Submitted").datetime("Y-m-d H:i").muted(),
            ])
            .tabs(tabs)
            .default_sort("created_at", SortDir::Desc)
            .empty_state("No submissions yet", Some("Form submissions will appear here."), Some("inbox"))
            .record_url(move |row| {
                let id = row.get("id").map(|id| id.to_string()).unwrap_or_default();
                Value::from(detail.replace("__id__", &id))
            })
            .row_actions([self.delete_action(s)])
            .bulk_actions([
                self.lead_bulk_action(s, "markProcessedSelected", "Mark processed", LeadStatus::Processed),
                self.lead_bulk_action(s, "discardSelected", "Discard", LeadStatus::Discarded),
                self.delete_bulk_action(s),
            ]);
        Ok(s.stack((
            s.display_text("Everything visitors sent through the site's forms.").variant(TextVariant::Muted),
            table,
        )))
    }
}

impl SubmissionsPage {
    fn delete_action(&self, s: &S) -> ActionBuilder {
        let site = self.site.clone();
        s.action("deleteSubmission")
            .label("Delete")
            .icon("trash")
            .color(Color::Danger)
            .confirm("Delete this submission permanently?", Some("This cannot be undone."))
            .on_row(move |ctx: RowCtx<RowKey>| {
                let site = site.clone();
                async move {
                    let id = ctx.row.map(|r| r.id).ok_or_else(|| AdminError::not_found("No submission."))?;
                    site.store.delete_submissions(&[id]).await.map_err(AdminError::internal)?;
                    Ok(Effects::new().notify("Submission deleted").refresh_table(SUBMISSIONS_SOURCE))
                }
            })
    }

    fn lead_bulk_action(&self, s: &S, name: &str, label: &str, status: LeadStatus) -> ActionBuilder {
        let site = self.site.clone();
        let confirm = format!("Mark the selected submissions as {}?", lead_status_label(status).to_lowercase());
        s.action(name).label(label).confirm(confirm, None).on_selection(move |ctx: SelectionCtx<Value>| {
            let site = site.clone();
            async move {
                let change = SubmissionChange { lead_status: Some(status), ..SubmissionChange::default() };
                let now = laravel::now().timestamp().as_second();
                site.store
                    .update_submissions(&keys(&ctx.selection), &change, None, now)
                    .await
                    .map_err(AdminError::internal)?;
                let message = format!("Marked as {}", lead_status_label(status).to_lowercase());
                Ok(Effects::new().notify(message).refresh_table(SUBMISSIONS_SOURCE))
            }
        })
    }

    fn delete_bulk_action(&self, s: &S) -> ActionBuilder {
        let site = self.site.clone();
        s.action("deleteSelected")
            .label("Delete")
            .color(Color::Danger)
            .confirm("Delete selected submissions permanently?", Some("This cannot be undone."))
            .on_selection(move |ctx: SelectionCtx<Value>| {
                let site = site.clone();
                async move {
                    let deleted =
                        site.store.delete_submissions(&keys(&ctx.selection)).await.map_err(AdminError::internal)?;
                    Ok(Effects::new()
                        .notify(format!("Deleted {deleted} submission(s)"))
                        .refresh_table(SUBMISSIONS_SOURCE))
                }
            })
    }
}

/// Selected row keys as ids (the client may send them as text).
fn keys(selection: &[Value]) -> Vec<i64> {
    selection
        .iter()
        .filter_map(|key| match key {
            Value::Number(n) => n.as_i64(),
            Value::String(text) => text.parse().ok(),
            _ => None,
        })
        .collect()
}

pub(super) fn lead_status_label(status: LeadStatus) -> &'static str {
    match status {
        LeadStatus::New => "New",
        LeadStatus::Read => "Read",
        LeadStatus::Processed => "Processed",
        LeadStatus::Discarded => "Discarded",
    }
}

fn lead_badges() -> Vec<(&'static str, BadgeSpec)> {
    LeadStatus::ALL
        .iter()
        .map(|&status| {
            let color = match status {
                LeadStatus::New => Color::Danger,
                LeadStatus::Read => Color::Info,
                LeadStatus::Processed => Color::Success,
                LeadStatus::Discarded => Color::Gray,
            };
            (status.as_str(), BadgeSpec::new(lead_status_label(status), color))
        })
        .collect()
}
