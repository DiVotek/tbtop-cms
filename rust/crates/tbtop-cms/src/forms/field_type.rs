//! Field types: a cms field kind as one typed record. Its builder, its stored form, its
//! prop and its editor wiring live together, so the kind and its resolver cannot drift.

use std::future::Future;

use serde::Serialize;
use serde::de::DeserializeOwned;
use tbtop_admin::dsl::{FieldBuilder, S};

use super::FIELD_MARKER;
use crate::admin::EditorContext;
use crate::blocks::{ResolveContext, ResolveError};

/// A field kind with its own stored form and resolve. `link`, `richtext` and `pages` are
/// built in; a host adds its own with `#[field_type]` on the impl (or
/// `registries.fields.register(..)`).
///
/// ```ignore
/// #[derive(Default)]
/// pub struct Stars;
///
/// #[field_type] // KIND = "stars", from the type name
/// impl FieldType for Stars {
///     type Stored = u64;
///     type Prop = u64;
///
///     fn field(s: &S, name: &str) -> FieldBuilder {
///         s.slider(name).into()
///     }
///
///     async fn resolve(&self, value: Option<u64>, _: &FieldBuilder, _: &ResolveContext) -> Result<u64, ResolveError> {
///         Ok(value.unwrap_or(0).min(5))
///     }
/// }
///
/// fn form(&self, s: &S) -> Vec<FieldBuilder> {
///     fields![field::<Stars>(s, "rating").label("Rating")]
/// }
/// ```
///
/// A stored value that does not deserialize into `Stored`, or a resolve that returns an
/// error, logs a warning and resolves to null; the block's other fields are not affected.
pub trait FieldType: Send + Sync + 'static {
    /// The kind the registry knows the type by. Fields built with [`field`] carry it.
    const KIND: &'static str;

    /// The stored value. A blank one (null, a blank string, an empty list or map) arrives
    /// as `None`. Keep it as lenient as the values editors and imports actually store.
    type Stored: DeserializeOwned + Send;

    /// What the site's block props get.
    type Prop: Serialize;

    /// The admin field for `name`. Use [`field`] in a form: it also marks the kind.
    fn field(s: &S, name: &str) -> FieldBuilder;

    /// The prop of one stored value. Lookups go through `ctx` (`ctx.page(id)`), which
    /// batches them across the page.
    fn resolve(
        &self,
        value: Option<Self::Stored>,
        field: &FieldBuilder,
        ctx: &ResolveContext,
    ) -> impl Future<Output = Result<Self::Prop, ResolveError>> + Send;

    /// The field as the page editor shows it (option search, locales); the field as is by
    /// default.
    fn editor(&self, field: FieldBuilder, _ctx: &EditorContext) -> impl Future<Output = FieldBuilder> + Send {
        async move { field }
    }
}

/// A field of type `T` named `name`, ready for a block's `form()`. When `T` rides on an
/// admin kind (a `pages` field is a `select`), the field is marked with `cmsField`.
pub fn field<T: FieldType>(s: &S, name: &str) -> FieldBuilder {
    let field = T::field(s, name);
    if field.kind() == T::KIND { field } else { field.set(FIELD_MARKER, T::KIND) }
}
