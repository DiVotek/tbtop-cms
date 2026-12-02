//! The `link` field: one target (a page, a URL, an email, a phone) and an optional
//! per-locale text. Its prop is `{href, type, label}`, or null when the target is
//! malformed, unpublished or has no URL in the locale. A port of PHP `Link` + `LinkResolver`.
//!
//! ```ignore
//! fn form(&self, s: &S) -> Vec<FieldBuilder> {
//!     fields![s.text("heading"), link("cta").label("Button")]
//! }
//! ```

mod admin;
mod resolve;
mod value;

use serde_json::Value;
use tbtop_admin::dsl::FieldBuilder;

use crate::blocks::ResolveContext;
use crate::forms::FieldResolver;

pub(crate) use admin::{editor_field, with_page_options};
pub use value::{LinkType, LinkValue};

/// The wire kind of a link field.
pub const KIND: &str = "link";

/// A link field named `name`. Not translatable: it stores one target for every locale,
/// and the page path is localized when the page renders.
pub fn link(name: impl Into<String>) -> FieldBuilder {
    FieldBuilder::custom(KIND, name)
}

/// Resolves `link` fields through [`ResolveContext::link`].
pub struct LinkResolver;

impl FieldResolver for LinkResolver {
    async fn resolve(&self, value: Value, _field: &FieldBuilder, ctx: &ResolveContext) -> Value {
        ctx.link(&value).await
    }
}
