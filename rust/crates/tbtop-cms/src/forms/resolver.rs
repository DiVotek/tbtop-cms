//! Field resolvers: how a stored value of one field kind becomes a prop. The cms registers
//! its own kinds (`link`); a host registers its custom ones the same way.

use std::future::Future;

use serde_json::Value;
use tbtop_admin::dsl::FieldBuilder;

use crate::BoxFuture;
use crate::blocks::ResolveContext;

/// Resolves the values of one field kind. Lookups go through `ctx` (`ctx.page(id)`,
/// `ctx.link(value)`), which batches them across the page.
///
/// ```ignore
/// struct Rating;
///
/// impl FieldResolver for Rating {
///     async fn resolve(&self, value: Value, _field: &FieldBuilder, _ctx: &ResolveContext) -> Value {
///         json!(value.as_u64().unwrap_or(0).min(5))
///     }
/// }
///
/// registries.fields.register("rating", Rating)?;
/// ```
pub trait FieldResolver: Send + Sync + 'static {
    fn resolve(&self, value: Value, field: &FieldBuilder, ctx: &ResolveContext) -> impl Future<Output = Value> + Send;
}

/// [`FieldResolver`] behind a pointer: what the registry holds.
pub trait AnyFieldResolver: Send + Sync {
    fn resolve<'a>(&'a self, value: Value, field: &'a FieldBuilder, ctx: &'a ResolveContext) -> BoxFuture<'a, Value>;
}

impl<T: FieldResolver> AnyFieldResolver for T {
    fn resolve<'a>(&'a self, value: Value, field: &'a FieldBuilder, ctx: &'a ResolveContext) -> BoxFuture<'a, Value> {
        Box::pin(FieldResolver::resolve(self, value, field, ctx))
    }
}
