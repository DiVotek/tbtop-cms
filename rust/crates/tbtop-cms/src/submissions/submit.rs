//! `POST /_cms/forms/{locale}/{page}/{block}`: find the form, check it, store it, hand it to
//! the block. A port of PHP `FormSubmitController` and `FormBlockLocator`.

use std::sync::Arc;

use laravel::validation::{InvalidInput, ValidationError};
use serde_json::{Map, Value};
use tbtop_admin::dsl::S;

use super::SubmitContext;
use crate::blocks::{AnyBlock, Input};
use crate::forms::translatable_paths;
use crate::locale::Locales;
use crate::site::{Site, SiteError};
use crate::store::{PageRow, SubmissionChange, SubmissionRow, SubmissionStatus};

/// A visitor's submit: the route's segments and the request's input.
#[derive(Clone, Debug, Default)]
pub struct SubmitRequest {
    pub locale: String,
    /// The page's id, as the URL has it.
    pub page: String,
    /// The placed block's id.
    pub block: String,
    pub input: Map<String, Value>,
}

/// What the route answers.
#[derive(Debug)]
pub enum SubmitAnswer {
    /// 404: no live page of that id, or no active form block of that id on it or in a layout.
    NotFound,
    /// Back to the form: the submission is stored (`None` when storing is off, or a bot
    /// tripped the honeypot and nothing was kept).
    Accepted { submission: Option<i64> },
    /// Back to the form with the field errors (a JSON request gets them as a 422).
    Invalid(InvalidInput),
    /// The block's handler failed: back to the form with `message` under `form`.
    Failed { submission: Option<i64>, message: String },
}

/// A form block found for a submit.
struct Located {
    kind: String,
    block: Arc<dyn AnyBlock>,
    data: Input,
}

impl Site {
    /// Answers a submit at `now` (Unix seconds). The team's notifications are not sent
    /// here: run [`Site::deliver_submission`] after the response, as PHP does on terminate.
    pub async fn submit(&self, request: &SubmitRequest, now: i64) -> Result<SubmitAnswer, SiteError> {
        let languages = self.store.languages().await?;
        let default = languages.iter().find(|l| l.is_default).map(|l| l.locale.clone()).unwrap_or_default();
        let active = languages.iter().any(|l| l.is_frontend_active && l.locale == request.locale);
        let locale = if active { request.locale.clone() } else { default.clone() };
        let locales = Locales { locale, fallback: default, all: languages.iter().map(|l| l.locale.clone()).collect() };

        let page = match request.page.parse::<i64>() {
            Ok(id) => self.store.page(id).await?.filter(|p| p.is_live(now)),
            Err(_) => None,
        };
        let Some(page) = page else { return Ok(SubmitAnswer::NotFound) };
        let Some(located) = self.locate(&page, &request.block, &locales).await? else {
            return Ok(SubmitAnswer::NotFound);
        };
        if self.tripped_honeypot(&request.input) {
            // Looks exactly like success, so a bot learns nothing; nothing is kept.
            tracing::debug!(page = page.id, block = %request.block, "form.submit.honeypot_tripped");
            return Ok(SubmitAnswer::Accepted { submission: None });
        }
        let form = located.block.as_form().expect("located blocks are forms");
        let ctx = SubmitContext { locale: locales.locale.clone(), default_locale: locales.fallback.clone(), page };
        let rules = form.rules(&located.data, &ctx);
        match rules.rules().validate(&request.input).await {
            Ok(()) => {}
            Err(ValidationError::Invalid(errors)) => return Ok(SubmitAnswer::Invalid(errors)),
            Err(ValidationError::Failed(e)) => return Err(SiteError::Submit(e.to_string())),
        }
        let payload: Map<String, Value> = rules
            .names()
            .iter()
            .filter_map(|name| request.input.get(name).map(|value| (name.clone(), value.clone())))
            .collect();
        let submission = self.store_submission(&ctx, &request.block, &located.kind, &payload, now).await?;

        match form.handle(&payload, &located.data, &ctx).await {
            Ok(()) => {
                let handled = SubmissionChange { handled: true, ..SubmissionChange::default() };
                self.change_submission(submission, &handled, now).await?;
                Ok(SubmitAnswer::Accepted { submission })
            }
            Err(e) => {
                tracing::error!(page = ctx.page.id, block = %request.block, error = %e, "form.submit.failed");
                let failed = SubmissionChange {
                    status: Some(SubmissionStatus::Failed),
                    error: Some(Some(e.to_string())),
                    ..SubmissionChange::default()
                };
                self.change_submission(submission, &failed, now).await?;
                Ok(SubmitAnswer::Failed { submission, message: submit_failed(&ctx.locale).to_string() })
            }
        }
    }

    /// The team's side of a stored submission, after the visitor has their answer. Takes
    /// it only while it is still pending (a failed handler already settled it).
    pub async fn deliver_submission(&self, id: i64, now: i64) -> Result<(), SiteError> {
        let claim = SubmissionChange { status: Some(SubmissionStatus::Processing), ..SubmissionChange::default() };
        if self.store.update_submissions(&[id], &claim, Some(SubmissionStatus::Pending), now).await? == 0 {
            return Ok(());
        }
        // No delivery channels are ported yet: nothing can fail.
        let outcome = SubmissionChange {
            status: Some(SubmissionStatus::Handled),
            error: Some(None),
            ..SubmissionChange::default()
        };
        self.store.update_submissions(&[id], &outcome, Some(SubmissionStatus::Processing), now).await?;
        Ok(())
    }

    /// The submitted fields' labels in `locale` from the block that took the submission;
    /// empty when the page or the block is gone.
    pub async fn submission_labels(
        &self,
        row: &SubmissionRow,
        locale: &str,
    ) -> Result<Vec<(String, String)>, SiteError> {
        let Some(page) = (match row.page_id {
            Some(id) => self.store.page(id).await?,
            None => None,
        }) else {
            return Ok(Vec::new());
        };
        let languages = self.store.languages().await?;
        let default = languages.iter().find(|l| l.is_default).map(|l| l.locale.clone()).unwrap_or_default();
        let all = languages.iter().map(|l| l.locale.clone()).collect();
        let locales = Locales { locale: locale.to_string(), fallback: default, all };
        let Some(located) = self.locate(&page, &row.block_id, &locales).await? else { return Ok(Vec::new()) };
        let form = located.block.as_form().expect("located blocks are forms");
        Ok(form.field_labels(&located.data, locale))
    }

    /// The page's own blocks first, then the layouts' blocks areas; inactive rows, shared
    /// rows and blocks that are not forms do not count.
    async fn locate(&self, page: &PageRow, block_id: &str, locales: &Locales) -> Result<Option<Located>, SiteError> {
        let mut raw = page.content.as_ref().and_then(|c| find_block(c, block_id)).cloned();
        if raw.is_none() {
            let layouts = self.store.layouts().await?;
            raw = layouts.iter().filter_map(|l| l.content.as_ref()).find_map(|c| find_block(c, block_id)).cloned();
        }
        let Some(raw) = raw else { return Ok(None) };
        if raw.get("shared").is_some_and(|s| !s.is_null()) {
            return Ok(None);
        }
        let kind = raw.get("kind").and_then(Value::as_str).unwrap_or_default().to_string();
        let Some(block) = self.registries.blocks.get(&kind).filter(|b| b.as_form().is_some()) else {
            return Ok(None);
        };
        let data = raw.get("data").and_then(Value::as_object).cloned().unwrap_or_default();
        let paths = translatable_paths(&block.form(&S::new()));
        Ok(Some(Located { kind, data: Input::new(locales.flatten(&data, Some(&paths))), block }))
    }

    fn tripped_honeypot(&self, input: &Map<String, Value>) -> bool {
        let Some(field) = self.config.forms.honeypot_field.as_deref().filter(|f| !f.is_empty()) else {
            return false;
        };
        match input.get(field) {
            Some(Value::String(text)) => !text.trim().is_empty(),
            Some(Value::Null) | None => false,
            Some(_) => true,
        }
    }

    async fn store_submission(
        &self,
        ctx: &SubmitContext,
        block_id: &str,
        kind: &str,
        payload: &Map<String, Value>,
        now: i64,
    ) -> Result<Option<i64>, SiteError> {
        if !self.config.forms.store {
            return Ok(None);
        }
        let row = SubmissionRow {
            page_id: Some(ctx.page.id),
            block_id: block_id.to_string(),
            kind: kind.to_string(),
            locale: ctx.locale.clone(),
            payload: payload.clone(),
            ..SubmissionRow::default()
        };
        Ok(Some(self.store.insert_submission(&row, now).await?))
    }

    async fn change_submission(&self, id: Option<i64>, change: &SubmissionChange, now: i64) -> Result<(), SiteError> {
        if let Some(id) = id {
            self.store.update_submissions(&[id], change, None, now).await?;
        }
        Ok(())
    }
}

/// The active row of `id` in a block list.
fn find_block<'a>(content: &'a Value, id: &str) -> Option<&'a Value> {
    content
        .as_array()?
        .iter()
        .find(|raw| raw.get("id").and_then(Value::as_str) == Some(id) && raw.get("active") != Some(&Value::Bool(false)))
}

/// `tbtop-cms::forms.submit_failed`.
fn submit_failed(locale: &str) -> &'static str {
    match locale {
        "uk" => "Вибачте, не вдалося обробити вашу заявку. Спробуйте ще раз.",
        _ => "Sorry, we could not process your submission. Please try again.",
    }
}
