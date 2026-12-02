//! Checks a submission against its form's rules and decodes it into the block's `Request`.
//!
//! Everything here works around three things `laravel::validation` 0.1 keeps private. Each
//! has one place to change when Laravel for Rust exposes it; nothing outside this module
//! depends on how it is done:
//!
//! 1. A field's label: `Rules::label` stores it, nothing reads it back. [`SubmitRules`]
//!    records the labels a block adds itself; a Request's `#[validate(label = ..)]` stays
//!    unseen, so the inbox falls back to `field_labels` or the field name.
//! 2. The field names: `Rules` cannot be walked. [`SubmitRules`] records the names a block
//!    adds, which is what a [`Payload`](super::Payload) form keeps.
//! 3. Typed validation with added rules: `Request::validate::<T>()` takes `T`'s rules only and
//!    `Rules::validate_decoded` is crate-private. [`validate`] runs `Request::validate` for
//!    the Request, then the block's rules with `Rules::validate` (no request: rules that read
//!    it, such as `unique` with `ignore = user`, cannot be block rules) on the transformed
//!    values, and merges the errors.

use laravel::http::Request;
use laravel::http::StatusCode;
use laravel::validation::{FromInput, IntoRules, InvalidInput, Rules, ValidatesRequest, ValidationError};
use serde::Serialize;
use serde_json::{Map, Value};

use super::erased::Rejection;

/// A block's own rules ([`laravel::validation::Rule`]s per field), what [`FormBlock::rules`]
/// builds. The Request's rules are not in it: they run first, on their own.
///
/// [`FormBlock::rules`]: super::FormBlock::rules
pub struct SubmitRules {
    rules: Rules,
    names: Vec<String>,
    labels: Vec<(String, String)>,
}

impl Default for SubmitRules {
    fn default() -> Self {
        Self::new()
    }
}

impl From<Rules> for SubmitRules {
    fn from(rules: Rules) -> Self {
        Self { rules, names: Vec::new(), labels: Vec::new() }
    }
}

impl SubmitRules {
    pub fn new() -> Self {
        Rules::new().into()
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

    /// The field's name in messages (`:attribute`), the inbox and notifications.
    pub fn label(mut self, name: impl Into<String>, label: impl Into<String>) -> Self {
        let (name, label) = (name.into(), label.into());
        self.labels.retain(|(n, _)| *n != name);
        self.labels.push((name.clone(), label.clone()));
        self.rules = self.rules.label(name, label);
        self
    }

    /// Anything else `Rules` offers (`nested`, `each`, `sometimes`, …). A field added here is
    /// not one a [`Payload`](super::Payload) form keeps: name it with [`field`](Self::field).
    pub fn with(mut self, extend: impl FnOnce(Rules) -> Rules) -> Self {
        self.rules = extend(self.rules);
        self
    }

    /// The fields added with [`field`](Self::field), in order.
    pub fn names(&self) -> &[String] {
        &self.names
    }

    /// The labels added with [`label`](Self::label).
    pub fn labels(&self) -> &[(String, String)] {
        &self.labels
    }

    pub(super) fn into_rules(self) -> Rules {
        self.rules
    }
}

/// The Request as `request.validate::<T>()` checks it (`authorize`, decoding, `transform`,
/// its rules), then the block's rules (`extend`) on the submitted values with the Request's
/// transformed fields over them, both errors merged. Also returns the block rules' names.
pub(super) async fn validate<T, F>(
    request: &Request,
    input: &Map<String, Value>,
    extend: impl FnOnce(SubmitRules) -> F,
) -> Result<(T, Vec<String>), Rejection>
where
    T: ValidatesRequest + FromInput + Serialize + Send,
    F: Future<Output = Result<SubmitRules, String>>,
{
    let (value, mut errors) = match request.validate::<T>().await {
        Ok(value) => (Some(value), InvalidInput::new()),
        Err(ValidationError::Invalid(errors)) => (None, errors),
        Err(ValidationError::Failed(e)) if e.status() == StatusCode::FORBIDDEN => return Err(Rejection::Forbidden),
        Err(ValidationError::Failed(e)) => return Err(Rejection::Failed(e.to_string())),
    };
    let rules = extend(SubmitRules::new()).await.map_err(Rejection::Failed)?;
    let names = rules.names().to_vec();
    match rules.into_rules().validate(&checked(input, value.as_ref())).await {
        Ok(()) => {}
        Err(ValidationError::Invalid(block)) => merge(&mut errors, &block),
        Err(ValidationError::Failed(e)) => return Err(Rejection::Failed(e.to_string())),
    }
    match value {
        Some(value) if errors.is_empty() => Ok((value, names)),
        _ => Err(Rejection::Invalid(errors.for_form(T::form()))),
    }
}

/// What the block's rules see: the submitted values, with the Request's own fields as it
/// decoded and transformed them (a `skip_serializing` field keeps its submitted value).
fn checked<T: Serialize>(input: &Map<String, Value>, value: Option<&T>) -> Map<String, Value> {
    let mut checked = input.clone();
    if let Some(Value::Object(fields)) = value.and_then(|v| serde_json::to_value(v).ok()) {
        checked.extend(fields);
    }
    checked
}

/// Adds the block's errors after the Request's, without repeating a message.
fn merge(errors: &mut InvalidInput, block: &InvalidInput) {
    for (field, messages) in block.errors() {
        for message in messages {
            if !errors.errors().get(field).is_some_and(|known| known.contains(message)) {
                errors.add(field.clone(), message.clone());
            }
        }
    }
}
