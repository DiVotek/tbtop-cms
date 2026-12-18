//! Layouts: what wraps a page, filled once for every page that uses it. The Shell wraps
//! every page. A port of PHP `Layout` and `LayoutResolver` (without its cache yet).

mod resolve;
mod shell;

use std::future::Future;

use serde_json::{Map, Value};
use tbtop_admin::dsl::{FieldBuilder, S};

use crate::BoxFuture;
use crate::blocks::{ResolveContext, ResolveError};
use crate::forms;

pub use resolve::for_site;
pub use shell::DefaultShell;

/// A layout. Register with `#[layout]` (the key is the struct name without `Layout`, in
/// snake case), or `#[layout(shell)]` for the Shell.
pub trait Layout: Send + Sync + 'static {
    fn label(&self) -> &str;

    /// Top-level fields; `blocks("banner")` adds a block list.
    fn fields(&self, s: &S) -> Vec<FieldBuilder>;

    /// The site's `data` from the stored values (in the page's locale, block lists already
    /// resolved). Default: every field by its kind.
    fn resolve(
        &self,
        input: &Map<String, Value>,
        ctx: &ResolveContext,
    ) -> impl Future<Output = Result<Map<String, Value>, ResolveError>> + Send {
        async move { Ok(forms::resolve(&self.fields(&S::new()), input, ctx).await) }
    }
}

/// [`Layout`] behind a pointer: what the registry holds.
pub trait AnyLayout: Send + Sync {
    fn label(&self) -> &str;
    fn fields(&self, s: &S) -> Vec<FieldBuilder>;
    fn resolve<'a>(
        &'a self,
        input: &'a Map<String, Value>,
        ctx: &'a ResolveContext,
    ) -> BoxFuture<'a, Result<Map<String, Value>, ResolveError>>;
}

impl<T: Layout> AnyLayout for T {
    fn label(&self) -> &str {
        Layout::label(self)
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        Layout::fields(self, s)
    }

    fn resolve<'a>(
        &'a self,
        input: &'a Map<String, Value>,
        ctx: &'a ResolveContext,
    ) -> BoxFuture<'a, Result<Map<String, Value>, ResolveError>> {
        Box::pin(Layout::resolve(self, input, ctx))
    }
}
