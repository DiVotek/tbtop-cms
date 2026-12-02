//! Page types. Register with `#[tbtop_cms::page_type]` (key from the struct name, without a
//! `Type` suffix) and name a layout with `#[page_type(layout = PromoLayout)]`.

use serde_json::{Map, Value};
use tbtop_admin::dsl::{FieldBuilder, S};

use crate::block::{BlockError, ResolveContext};
use crate::form_resolver;

pub trait PageType: Send + Sync + 'static {
    /// Label in the admin; `None` = the key with a capital first letter.
    fn label(&self) -> Option<&str> {
        None
    }

    /// Type fields stored on `pages.fields`, resolved into `page.fields`.
    fn fields(&self, _s: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }

    fn resolve_fields(
        &self,
        input: &Map<String, Value>,
        ctx: &ResolveContext,
    ) -> Result<Map<String, Value>, BlockError> {
        Ok(form_resolver::resolve(&self.fields(&S::new()), input, ctx))
    }
}
