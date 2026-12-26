//! Blocks: a form for the editor and the props its React component gets.

mod contact_form;
mod context;
mod hero;
mod input;
mod list;

use std::future::Future;

use serde_json::Value;
use tbtop_admin::dsl::{FieldBuilder, S};

use crate::BoxFuture;
use crate::forms;
use crate::markdown::MarkdownContext;
use crate::submissions::AnyFormBlock;

pub use contact_form::ContactFormBlock;
pub use context::{ResolveContext, SchemaContext};
pub use hero::HeroBlock;
pub use input::Input;
pub use list::{ResolvedBlock, resolve_list};

/// A block kind. Register it with `#[block]` (the kind is the struct name without `Block`)
/// or at runtime with `registries.blocks.register(kind, block)`.
///
/// ```ignore
/// #[block(kind = "faq")]
/// #[derive(Default)]
/// pub struct FaqBlock;
///
/// impl Block for FaqBlock {
///     fn form(&self, s: &S) -> Vec<FieldBuilder> {
///         fields![s.text("heading").translatable()]
///     }
/// }
/// ```
pub trait Block: Send + Sync + 'static {
    /// The editor form. Without a `resolve` override it also decides the props.
    fn form(&self, s: &S) -> Vec<FieldBuilder>;

    /// Name on the editor tab and in the picker; `None` = the kind.
    fn label(&self) -> Option<&str> {
        None
    }

    fn description(&self) -> Option<&str> {
        None
    }

    fn category(&self) -> Option<&str> {
        None
    }

    /// Props for the React component from the stored values, already in the page's
    /// locale. Default: every field resolved by its kind.
    fn resolve(&self, input: Input, ctx: &ResolveContext) -> impl Future<Output = Result<Value, ResolveError>> + Send {
        async move { Ok(Value::Object(forms::resolve(&self.form(&S::new()), input.as_map(), ctx).await)) }
    }

    /// The block's schema.org node for the page's `seo.jsonLd`, from its resolved props.
    fn schema(&self, _props: &Value, _ctx: &SchemaContext) -> Option<Value> {
        None
    }

    /// The block in the page's markdown twin, from its resolved props. `None` keeps the
    /// default (the text of its translatable fields); `Some("")` leaves the block out. Use
    /// the `ctx` helpers so stored text cannot break the markup; a block's heading is H2.
    fn to_markdown(&self, _props: &Value, _ctx: &MarkdownContext) -> Option<String> {
        None
    }

    /// The block as a form visitors submit; a [`FormBlock`](crate::submissions::FormBlock)
    /// returns `Some(self)`.
    fn as_form(&self) -> Option<&dyn AnyFormBlock> {
        None
    }
}

/// [`Block`] behind a pointer: what the registry holds. Every `Block` is one.
pub trait AnyBlock: Send + Sync {
    fn form(&self, s: &S) -> Vec<FieldBuilder>;
    fn label(&self) -> Option<&str>;
    fn resolve<'a>(&'a self, input: Input, ctx: &'a ResolveContext) -> BoxFuture<'a, Result<Value, ResolveError>>;
    fn schema(&self, props: &Value, ctx: &SchemaContext) -> Option<Value>;
    fn to_markdown(&self, props: &Value, ctx: &MarkdownContext) -> Option<String>;
    fn as_form(&self) -> Option<&dyn AnyFormBlock>;
}

impl<T: Block> AnyBlock for T {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        Block::form(self, s)
    }

    fn label(&self) -> Option<&str> {
        Block::label(self)
    }

    fn resolve<'a>(&'a self, input: Input, ctx: &'a ResolveContext) -> BoxFuture<'a, Result<Value, ResolveError>> {
        Box::pin(Block::resolve(self, input, ctx))
    }

    fn schema(&self, props: &Value, ctx: &SchemaContext) -> Option<Value> {
        Block::schema(self, props, ctx)
    }

    fn to_markdown(&self, props: &Value, ctx: &MarkdownContext) -> Option<String> {
        Block::to_markdown(self, props, ctx)
    }

    fn as_form(&self) -> Option<&dyn AnyFormBlock> {
        Block::as_form(self)
    }
}

/// A `resolve()` that failed: the page renders without the block and logs why.
#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub struct ResolveError(String);

impl ResolveError {
    pub fn new(message: impl Into<String>) -> Self {
        Self(message.into())
    }
}

impl From<serde_json::Error> for ResolveError {
    fn from(e: serde_json::Error) -> Self {
        Self(e.to_string())
    }
}
