//! Page types. Register with `#[page_type]` (the key is the struct name without `Type`, in
//! snake case) and name a layout with `#[page_type(layout = PromoLayout)]`.

use std::future::Future;

use serde_json::{Map, Value};
use tbtop_admin::dsl::{FieldBuilder, S};

use crate::BoxFuture;
use crate::blocks::{ResolveContext, ResolveError};
use crate::forms;

pub trait PageType: Send + Sync + 'static {
    /// Label in the admin; `None` = the key.
    fn label(&self) -> Option<&str> {
        None
    }

    /// Type fields stored on `pages.fields` and resolved into `page.fields`.
    fn fields(&self, _s: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }

    /// `page.fields` from the stored values, already in the page's locale.
    fn resolve(
        &self,
        input: &Map<String, Value>,
        ctx: &ResolveContext,
    ) -> impl Future<Output = Result<Map<String, Value>, ResolveError>> + Send {
        async move { Ok(forms::resolve(&self.fields(&S::new()), input, ctx).await) }
    }
}

/// [`PageType`] behind a pointer: what the registry holds.
pub trait AnyPageType: Send + Sync {
    fn label(&self) -> Option<&str>;
    fn fields(&self, s: &S) -> Vec<FieldBuilder>;
    fn resolve<'a>(
        &'a self,
        input: &'a Map<String, Value>,
        ctx: &'a ResolveContext,
    ) -> BoxFuture<'a, Result<Map<String, Value>, ResolveError>>;
}

impl<T: PageType> AnyPageType for T {
    fn label(&self) -> Option<&str> {
        PageType::label(self)
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        PageType::fields(self, s)
    }

    fn resolve<'a>(
        &'a self,
        input: &'a Map<String, Value>,
        ctx: &'a ResolveContext,
    ) -> BoxFuture<'a, Result<Map<String, Value>, ResolveError>> {
        Box::pin(PageType::resolve(self, input, ctx))
    }
}

/// The plain `page` type every site has.
#[crate::page_type(key = "page")]
#[derive(Default)]
pub struct BasicPage;

impl PageType for BasicPage {}
