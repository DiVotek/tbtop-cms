//! Visitor forms: a block that takes submissions ([`FormBlock`]), the submit route, and the
//! rows it stores. A port of PHP `HandlesFormSubmission`, `FormSubmitController`,
//! `FormBlockLocator` and `FormActionBinder`.
//!
//! ```ignore
//! #[block]
//! #[derive(Default)]
//! pub struct CallbackBlock;
//!
//! impl Block for CallbackBlock {
//!     fn form(&self, s: &S) -> Vec<FieldBuilder> {
//!         fields![s.text("heading").translatable()]
//!     }
//!
//!     fn as_form(&self) -> Option<&dyn AnyFormBlock> {
//!         Some(self)
//!     }
//! }
//!
//! impl FormBlock for CallbackBlock {
//!     fn rules(&self, _data: &Input, _ctx: &SubmitContext) -> SubmitRules {
//!         SubmitRules::new().field("phone", [Rule::required(), Rule::max_length(40)])
//!     }
//! }
//! ```

mod bind;
mod handler;
mod lead;
mod notify;
mod submit;

use std::future::Future;

use laravel::validation::{IntoRules, Rules};
use serde_json::{Map, Value};

use crate::BoxFuture;
use crate::blocks::{Block, Input};
use crate::store::PageRow;

pub(crate) use bind::bind_actions;
pub use handler::submit;
pub use lead::{lead_contact, lead_label, lead_name};
pub use notify::{FORM_SUBMISSION, FormSubmissionPayload, FormSubmissionType, RetryOutcome, STALE_AFTER};
pub use submit::{SubmitAnswer, SubmitRequest};

/// A block whose form visitors submit. Opt in from the block with
/// `fn as_form(&self) -> Option<&dyn AnyFormBlock> { Some(self) }`; its props then get
/// `action` (where to POST) and `honeypotField`.
pub trait FormBlock: Block {
    /// The rules a submission must pass, from the block's stored values in the submit locale.
    /// Only the fields named here are stored and handed to [`FormBlock::handle`].
    fn rules(&self, data: &Input, ctx: &SubmitContext) -> SubmitRules;

    /// Field name → label in `locale`, for the inbox and notifications (PHP
    /// `HasFieldLabels`). A field without one shows its name. Default: none.
    fn field_labels(&self, _data: &Input, _locale: &str) -> Vec<(String, String)> {
        Vec::new()
    }

    /// What happens to a stored, valid submission: forward it to a CRM, queue a job. The
    /// team's notifications are not this: the cms sends those. An error fails the submission
    /// and the visitor sees a generic message. Default: nothing.
    fn handle(
        &self,
        _payload: &Map<String, Value>,
        _data: &Input,
        _ctx: &SubmitContext,
    ) -> impl Future<Output = Result<(), SubmitError>> + Send {
        async { Ok(()) }
    }
}

/// [`FormBlock`] behind a pointer, what [`Block::as_form`] returns. Every `FormBlock` is one.
pub trait AnyFormBlock: Send + Sync {
    fn rules(&self, data: &Input, ctx: &SubmitContext) -> SubmitRules;
    fn field_labels(&self, data: &Input, locale: &str) -> Vec<(String, String)>;
    fn handle<'a>(
        &'a self,
        payload: &'a Map<String, Value>,
        data: &'a Input,
        ctx: &'a SubmitContext,
    ) -> BoxFuture<'a, Result<(), SubmitError>>;
}

impl<T: FormBlock> AnyFormBlock for T {
    fn rules(&self, data: &Input, ctx: &SubmitContext) -> SubmitRules {
        FormBlock::rules(self, data, ctx)
    }

    fn field_labels(&self, data: &Input, locale: &str) -> Vec<(String, String)> {
        FormBlock::field_labels(self, data, locale)
    }

    fn handle<'a>(
        &'a self,
        payload: &'a Map<String, Value>,
        data: &'a Input,
        ctx: &'a SubmitContext,
    ) -> BoxFuture<'a, Result<(), SubmitError>> {
        Box::pin(FormBlock::handle(self, payload, data, ctx))
    }
}

/// Where a submission came from.
#[derive(Clone, Debug)]
pub struct SubmitContext {
    pub locale: String,
    pub default_locale: String,
    pub page: PageRow,
}

/// A form's rules ([`laravel::validation::Rule`]s per field), and which fields it keeps.
pub struct SubmitRules {
    names: Vec<String>,
    rules: Rules,
}

impl Default for SubmitRules {
    fn default() -> Self {
        Self::new()
    }
}

impl SubmitRules {
    pub fn new() -> Self {
        Self { names: Vec::new(), rules: Rules::new() }
    }

    /// Adds rules for a field, after any it already has.
    pub fn field<M>(mut self, name: impl Into<String>, rules: impl IntoRules<M>) -> Self {
        let name = name.into();
        if !self.names.contains(&name) {
            self.names.push(name.clone());
        }
        self.rules = self.rules.field(name, rules);
        self
    }

    /// The field's name in messages (`:attribute`).
    pub fn label(mut self, name: impl Into<String>, label: impl Into<String>) -> Self {
        self.rules = self.rules.label(name, label);
        self
    }

    pub fn names(&self) -> &[String] {
        &self.names
    }

    pub(crate) fn rules(&self) -> &Rules {
        &self.rules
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
