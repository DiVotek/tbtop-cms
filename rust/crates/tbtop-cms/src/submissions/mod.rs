//! Visitor forms: a block that takes submissions ([`FormBlock`]), the submit route, and the
//! rows it stores. A port of PHP `HandlesFormSubmission`, `FormSubmitController`,
//! `FormBlockLocator` and `FormActionBinder`.
//!
//! A form block names its typed Request, like a Laravel form request: the fields, their
//! rules and labels are declared once. Without more, the block validates and saves:
//!
//! ```ignore
//! #[laravel::input]
//! #[validate(anyone)]
//! #[derive(Serialize)]
//! pub struct StoreCallback {
//!     #[validate(required, max_length(40))]
//!     pub phone: String,
//! }
//!
//! #[block(request = StoreCallback)]
//! #[derive(Default)]
//! pub struct CallbackBlock;
//!
//! impl Block for CallbackBlock {
//!     fn form(&self, s: &S) -> Vec<FieldBuilder> {
//!         fields![s.text("heading").translatable()]
//!     }
//! }
//! ```
//!
//! To do more, write the `impl FormBlock` yourself; `#[block]` sees it and registers a form:
//!
//! ```ignore
//! impl FormBlock for CallbackBlock {
//!     type Request = StoreCallback;
//!
//!     async fn handle(&self, input: StoreCallback, _: &Input, ctx: &SubmitContext) -> Result<(), SubmitError> {
//!         let submission = ctx.save(&input).await?; // first: an error after it is not the visitor's
//!         Crm::dispatch(&input).await?;
//!         submission.mark(LeadStatus::Processed).await
//!     }
//! }
//! ```

mod bind;
mod context;
mod erased;
mod handler;
mod lead;
pub(crate) mod notify;
mod payload;
mod submit;
mod validation;

use std::future::Future;

use laravel::validation::ValidatesRequest;
use serde::Serialize;
use serde::de::DeserializeOwned;

use crate::blocks::{Block, Input};

pub(crate) use bind::bind_actions;
pub use context::{Submission, SubmitContext};
pub use erased::{AnyFormBlock, Rejection};
#[doc(hidden)]
pub use erased::{FormOf, Make, MakeBlock, MakeForm};
pub use handler::submit;
pub use lead::{lead_contact, lead_label, lead_name};
pub use notify::{FORM_SUBMISSION, FormSubmissionPayload, FormSubmissionType, RetryOutcome, STALE_AFTER};
pub use payload::Payload;
pub use submit::{SubmitAnswer, SubmitTarget};
pub use validation::SubmitRules;

/// A block whose form visitors submit. `#[block]` registers a block with this impl as a form
/// (`#[block(request = ..)]` writes the impl too); a block added at runtime goes through
/// `registries.blocks.register_form`. Its props then get `action` (where to POST) and
/// `honeypotField`.
pub trait FormBlock: Block {
    /// What a submission decodes into: a `#[laravel::input]` struct with its rules, labels,
    /// `transform`, `authorize` and `ValidatesRequest::rules`, or [`Payload`] for fields known
    /// only at runtime. What it serializes to is what [`SubmitContext::save`] stores; hide a
    /// field with `#[serde(skip_serializing)]`.
    type Request: ValidatesRequest + DeserializeOwned + Serialize + Send + Sync + 'static;

    /// The block's own rules, from its stored values in the submit locale (a form builder
    /// reads its fields by `formId` here). They run after the Request passed
    /// `request.validate` (its `authorize`, `transform` and rules), on the submitted values
    /// with the Request's fields as it transformed them; both errors are shown together. A
    /// [`Payload`] form keeps only the fields named here. Default: none.
    fn rules(
        &self,
        _data: &Input,
        _ctx: &SubmitContext,
        rules: SubmitRules,
    ) -> impl Future<Output = Result<SubmitRules, SubmitError>> + Send {
        async move { Ok(rules) }
    }

    /// Field name → label in `locale` for the inbox and notifications, over the labels the
    /// block's [`rules`](FormBlock::rules) set: translations, dynamic fields. A field without
    /// one shows its name. Default: none.
    fn field_labels(&self, _data: &Input, _locale: &str) -> Vec<(String, String)> {
        Vec::new()
    }

    /// A valid submission. Default: [`SubmitContext::save`] and nothing else. An error before
    /// `save` shows the visitor a generic error and keeps nothing; an error after it marks the
    /// stored row `Failed` (an admin can retry it) and the visitor sees success. With storing
    /// off nothing can be retried, so the visitor sees the error. The team's notifications are
    /// not this: the cms sends those for a saved submission.
    fn handle(
        &self,
        input: Self::Request,
        _data: &Input,
        ctx: &SubmitContext,
    ) -> impl Future<Output = Result<(), SubmitError>> + Send {
        async move {
            ctx.save(&input).await?;
            Ok(())
        }
    }
}

/// A [`FormBlock::handle`] that failed.
#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub struct SubmitError(String);

impl SubmitError {
    pub fn new(message: impl Into<String>) -> Self {
        Self(message.into())
    }
}

/// Form settings a host can change (PHP `tbtop-cms.forms.*`).
#[derive(Clone, Debug)]
pub struct FormsConfig {
    /// Store each submission (`tbtop_form_submissions`); off, nothing is kept or delivered.
    pub store: bool,
    /// The hidden field a bot fills: a submission with it non-empty looks accepted and is
    /// dropped. `None` turns the check (and the `honeypotField` prop) off.
    pub honeypot_field: Option<String>,
}

impl Default for FormsConfig {
    fn default() -> Self {
        Self { store: true, honeypot_field: Some("website".into()) }
    }
}
