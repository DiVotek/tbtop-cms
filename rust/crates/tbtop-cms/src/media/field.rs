//! The `media` field: tbtop/admin's media picker. It stores an id (a list of ids when
//! `multiple`); its prop is the URL (a list of URLs), missing and pathless items left out.

use futures::future::join_all;
use serde_json::Value;
use tbtop_admin::dsl::{FieldBuilder, S};

use crate::blocks::{ResolveContext, ResolveError};
use crate::forms::{FieldType, info};

/// The `media` field type, on admin's own `media` kind: `s.media("photo")` in a form
/// resolves through it. Use `ctx.media_image(id)` in a block's `resolve` for a srcset.
#[derive(Default)]
pub struct Media;

impl FieldType for Media {
    const KIND: &'static str = "media";
    type Stored = Value;
    type Prop = Value;

    fn field(s: &S, name: &str) -> FieldBuilder {
        s.media(name).into()
    }

    async fn resolve(
        &self,
        value: Option<Value>,
        field: &FieldBuilder,
        ctx: &ResolveContext,
    ) -> Result<Value, ResolveError> {
        let value = value.unwrap_or(Value::Null);
        if !info(field).multiple {
            return Ok(ctx.media_url(&value).await.map_or(Value::Null, Value::String));
        }
        let items = value.as_array().cloned().unwrap_or_default();
        let urls = join_all(items.iter().map(|item| ctx.media_url(item))).await;
        Ok(Value::Array(urls.into_iter().flatten().map(Value::String).collect()))
    }
}
