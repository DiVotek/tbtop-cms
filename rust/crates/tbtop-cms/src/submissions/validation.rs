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
//!    `Rules::validate_decoded` is crate-private. [`validate`] decodes `T` with
//!    `Request::parse`, runs the rules on the raw input (`Rules::validate`: rules that read the
//!    request, such as `unique` with `ignore = user`, cannot run), and merges both errors.

use laravel::http::Request;
use laravel::validation::{FromInput, IntoRules, InvalidInput, Rules, ValidatesRequest, ValidationError};
use serde_json::{Map, Value};

use super::erased::Rejection;

/// A form's rules ([`laravel::validation::Rule`]s per field), as [`FormBlock::rules`]
/// receives them (the Request's rules) and returns them.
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

/// The Request's `authorize`, its rules plus the block's (`extend`), then the input as `T`.
/// Also returns the rules' recorded names.
pub(super) async fn validate<T, F>(
    request: &Request,
    input: &Map<String, Value>,
    extend: impl FnOnce(SubmitRules) -> F,
) -> Result<(T, Vec<String>), Rejection>
where
    T: ValidatesRequest + FromInput + Send,
    F: Future<Output = Result<SubmitRules, String>>,
{
    match T::authorize(request).await {
        Ok(true) => {}
        Ok(false) => return Err(Rejection::Forbidden),
        Err(e) => return Err(Rejection::Failed(e.to_string())),
    }
    let decoded = decode::<T>(request);
    let declared = match &decoded {
        Ok(value) => value.rules(request, T::declared_rules()).await.map_err(|e| Rejection::Failed(e.to_string()))?,
        Err(_) => T::declared_rules(),
    };
    let rules = extend(declared.into()).await.map_err(Rejection::Failed)?;
    let names = rules.names().to_vec();
    let mut errors = match rules.into_rules().validate(input).await {
        Ok(()) => InvalidInput::new(),
        Err(ValidationError::Invalid(errors)) => errors,
        Err(ValidationError::Failed(e)) => return Err(Rejection::Failed(e.to_string())),
    };
    let value = match decoded {
        Ok(value) if errors.is_empty() => return Ok((value, names)),
        Ok(_) => None,
        Err(decode) => Some(decode),
    };
    // A field the rules already reject keeps their message; decoding adds the rest.
    for (field, messages) in value.iter().flat_map(|decode| decode.errors()) {
        if !errors.errors().contains_key(field) {
            for message in messages {
                errors.add(field.clone(), message.clone());
            }
        }
    }
    Err(Rejection::Invalid(errors.for_form(T::form())))
}

/// The request's input as `T`: text to numbers and `transform`, as `Request::parse` reads it.
fn decode<T: FromInput>(request: &Request) -> Result<T, InvalidInput> {
    request.parse::<T>().map_err(|e| match e.downcast_ref::<InvalidInput>() {
        Some(invalid) => invalid.clone(),
        None => InvalidInput::new().with("form", e.to_string()),
    })
}
