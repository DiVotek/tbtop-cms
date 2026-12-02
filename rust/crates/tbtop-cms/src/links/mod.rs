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

use tbtop_admin::dsl::{FieldBuilder, S};

use crate::admin::EditorContext;
use crate::blocks::{ResolveContext, ResolveError};
use crate::forms::{FieldType, field};

pub(crate) use admin::with_page_options;
pub use resolve::LinkProp;
pub use value::{LinkType, LinkValue};

/// A link field named `name`. Not translatable: it stores one target for every locale,
/// and the page path is localized when the page renders.
pub fn link(name: impl Into<String>) -> FieldBuilder {
    field::<Link>(&S::new(), &name.into())
}

/// The `link` field type: resolves through [`ResolveContext::resolve_link`]; its editor
/// searches pages.
#[derive(Default)]
pub struct Link;

impl FieldType for Link {
    const KIND: &'static str = "link";
    type Stored = LinkValue;
    type Prop = Option<LinkProp>;

    fn field(_s: &S, name: &str) -> FieldBuilder {
        FieldBuilder::custom(Self::KIND, name)
    }

    async fn resolve(
        &self,
        value: Option<LinkValue>,
        _field: &FieldBuilder,
        ctx: &ResolveContext,
    ) -> Result<Option<LinkProp>, ResolveError> {
        Ok(match value {
            Some(link) => ctx.resolve_link(&link).await,
            None => None,
        })
    }

    async fn editor(&self, field: FieldBuilder, ctx: &EditorContext) -> FieldBuilder {
        admin::editor_field(field, ctx)
    }
}
