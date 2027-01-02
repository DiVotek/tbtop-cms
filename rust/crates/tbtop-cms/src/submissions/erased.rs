//! [`FormBlock`] behind a pointer, what [`Block::as_form`] returns, and the wrapper
//! `#[block]` registers for a block that implements `FormBlock`, so it need not write `as_form`.

use std::any::Any;

use laravel::http::Request;
use laravel::validation::InvalidInput;
use serde_json::{Map, Value};
use tbtop_admin::dsl::{FieldBuilder, S};

use super::validation::{self, SubmitRules};
use super::{FormBlock, Payload, SubmitContext, SubmitError};
use crate::BoxFuture;
use crate::blocks::{AnyBlock, Block, Input, ResolveContext, ResolveError, SchemaContext};
use crate::markdown::MarkdownContext;

/// Why the cms did not take a submission.
#[doc(hidden)]
#[derive(Debug)]
pub enum Rejection {
    /// The Request's `authorize` said no.
    Forbidden,
    Invalid(InvalidInput),
    /// `authorize`, `rules` or an async rule could not run.
    Failed(String),
    /// [`FormBlock::handle`] failed.
    Handler(SubmitError),
}

/// A [`FormBlock`] with its `Request` erased. Every `FormBlock` is one.
pub trait AnyFormBlock: Send + Sync {
    /// Checks `input` and hands it to the block's `handle`.
    #[doc(hidden)]
    fn take<'a>(
        &'a self,
        request: &'a Request,
        input: &'a Map<String, Value>,
        data: &'a Input,
        ctx: &'a SubmitContext,
    ) -> BoxFuture<'a, Result<(), Rejection>>;

    /// `handle` again for a stored payload (an admin's retry).
    #[doc(hidden)]
    fn rerun<'a>(
        &'a self,
        payload: &'a Map<String, Value>,
        data: &'a Input,
        ctx: &'a SubmitContext,
    ) -> BoxFuture<'a, Result<(), SubmitError>>;

    /// Field name → label in `ctx.locale`: the labels the block's rules set, then
    /// [`FormBlock::field_labels`] over them.
    #[doc(hidden)]
    fn labels<'a>(&'a self, data: &'a Input, ctx: &'a SubmitContext) -> BoxFuture<'a, Vec<(String, String)>>;
}

impl<T: FormBlock> AnyFormBlock for T {
    fn take<'a>(
        &'a self,
        request: &'a Request,
        input: &'a Map<String, Value>,
        data: &'a Input,
        ctx: &'a SubmitContext,
    ) -> BoxFuture<'a, Result<(), Rejection>> {
        Box::pin(async move {
            let extend =
                |rules| async move { FormBlock::rules(self, data, ctx, rules).await.map_err(|e| e.to_string()) };
            let (mut value, names) = validation::validate::<T::Request, _>(request, input, extend).await?;
            if let Some(payload) = (&mut value as &mut dyn Any).downcast_mut::<Payload>() {
                payload.keep(&names);
            }
            FormBlock::handle(self, value, data, ctx).await.map_err(Rejection::Handler)
        })
    }

    fn rerun<'a>(
        &'a self,
        payload: &'a Map<String, Value>,
        data: &'a Input,
        ctx: &'a SubmitContext,
    ) -> BoxFuture<'a, Result<(), SubmitError>> {
        Box::pin(async move {
            let value = serde_json::from_value(Value::Object(payload.clone())).map_err(stored_mismatch)?;
            FormBlock::handle(self, value, data, ctx).await
        })
    }

    fn labels<'a>(&'a self, data: &'a Input, ctx: &'a SubmitContext) -> BoxFuture<'a, Vec<(String, String)>> {
        Box::pin(async move {
            let mut labels = match FormBlock::rules(self, data, ctx, SubmitRules::new()).await {
                Ok(rules) => rules.labels().to_vec(),
                Err(e) => {
                    tracing::warn!(kind = ctx.kind(), error = %e, "form.labels.rules_failed");
                    Vec::new()
                }
            };
            for (name, label) in FormBlock::field_labels(self, data, &ctx.locale) {
                labels.retain(|(n, _)| *n != name);
                labels.push((name, label));
            }
            labels
        })
    }
}

/// Why a stored payload does not decode into the Request again. A field skipped on save is
/// missing from it, so it needs `#[serde(default)]`.
fn stored_mismatch(e: serde_json::Error) -> SubmitError {
    let message = e.to_string();
    match message.strip_prefix("missing field `").and_then(|rest| rest.split_once('`')) {
        Some((field, _)) => SubmitError::new(format!(
            "The stored submission has no `{field}`, so the form's Request cannot be rebuilt for a retry. \
             A field skipped on save (`#[serde(skip_serializing)]`) needs `#[serde(default)]` too."
        )),
        None => SubmitError::new(format!("The stored submission no longer fits the form's Request: {message}")),
    }
}

/// A form block as the registry holds it when `#[block]` or `register_form`
/// registered it: the block, with [`AnyBlock::as_form`] answering `Some`.
#[doc(hidden)]
pub struct FormOf<T>(pub T);

impl<T: FormBlock> AnyBlock for FormOf<T> {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        Block::form(&self.0, s)
    }

    fn label(&self) -> Option<&str> {
        Block::label(&self.0)
    }

    fn resolve<'a>(&'a self, input: Input, ctx: &'a ResolveContext) -> BoxFuture<'a, Result<Value, ResolveError>> {
        Box::pin(Block::resolve(&self.0, input, ctx))
    }

    fn schema(&self, props: &Value, ctx: &SchemaContext) -> Option<Value> {
        Block::schema(&self.0, props, ctx)
    }

    fn to_markdown(&self, props: &Value, ctx: &MarkdownContext) -> Option<String> {
        Block::to_markdown(&self.0, props, ctx)
    }

    fn as_form(&self) -> Option<&dyn AnyFormBlock> {
        Some(&self.0)
    }
}

/// What `#[block]` builds: a [`FormBlock`] as [`FormOf`], any other block as itself. Method
/// lookup on `&&Make<T>` picks [`MakeForm`] when `T: FormBlock` and falls back to
/// [`MakeBlock`], so a form block cannot end up registered as a plain one.
#[doc(hidden)]
pub struct Make<T>(std::marker::PhantomData<T>);

impl<T> Make<T> {
    #[allow(clippy::new_without_default, reason = "only the macro builds one")]
    pub const fn new() -> Self {
        Self(std::marker::PhantomData)
    }
}

#[doc(hidden)]
pub trait MakeForm {
    fn make(&self) -> std::sync::Arc<dyn AnyBlock>;
}

impl<T: FormBlock + Default> MakeForm for &Make<T> {
    fn make(&self) -> std::sync::Arc<dyn AnyBlock> {
        std::sync::Arc::new(FormOf(T::default()))
    }
}

#[doc(hidden)]
pub trait MakeBlock {
    fn make(&self) -> std::sync::Arc<dyn AnyBlock>;
}

impl<T: Block + Default> MakeBlock for Make<T> {
    fn make(&self) -> std::sync::Arc<dyn AnyBlock> {
        std::sync::Arc::new(T::default())
    }
}
