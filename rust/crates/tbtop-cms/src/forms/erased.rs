//! [`FieldType`] behind a pointer, what the registry holds: JSON in, JSON out, with the
//! failure rules applied in one place.

use serde_json::Value;
use tbtop_admin::dsl::FieldBuilder;

use super::FieldType;
use crate::BoxFuture;
use crate::admin::EditorContext;
use crate::blocks::ResolveContext;
use crate::locale::is_blank;

/// A registered field type with its types erased.
pub trait AnyFieldType: Send + Sync {
    /// The prop of a stored value; null (and a warning) when it does not resolve.
    fn resolve<'a>(&'a self, value: Value, field: &'a FieldBuilder, ctx: &'a ResolveContext) -> BoxFuture<'a, Value>;
    fn editor<'a>(&'a self, field: FieldBuilder, ctx: &'a EditorContext) -> BoxFuture<'a, FieldBuilder>;
}

impl<T: FieldType> AnyFieldType for T {
    fn resolve<'a>(&'a self, value: Value, field: &'a FieldBuilder, ctx: &'a ResolveContext) -> BoxFuture<'a, Value> {
        Box::pin(async move {
            let stored = match stored::<T>(value) {
                Ok(stored) => stored,
                Err(error) => return failed(T::KIND, field, "cms.field_value_invalid", &error),
            };
            let resolved = FieldType::resolve(self, stored, field, ctx).await;
            match resolved.map(serde_json::to_value) {
                Ok(Ok(prop)) => prop,
                Ok(Err(error)) => failed(T::KIND, field, "cms.field_prop_invalid", &error),
                Err(error) => failed(T::KIND, field, "cms.field_resolve_failed", &error),
            }
        })
    }

    fn editor<'a>(&'a self, field: FieldBuilder, ctx: &'a EditorContext) -> BoxFuture<'a, FieldBuilder> {
        Box::pin(FieldType::editor(self, field, ctx))
    }
}

fn stored<T: FieldType>(value: Value) -> Result<Option<T::Stored>, serde_json::Error> {
    if is_blank(&value) {
        return Ok(None);
    }
    serde_json::from_value(value).map(Some)
}

fn failed(kind: &str, field: &FieldBuilder, message: &str, error: &dyn std::fmt::Display) -> Value {
    tracing::warn!(kind, field = field.name(), error = %error, "{message}");
    Value::Null
}
