//! Page types. Register with `#[page_type]` (the key is the struct name without `Type`, in
//! snake case) and name a layout with `#[page_type(layout = PromoLayout)]`.

use std::future::Future;

use serde_json::{Map, Value};
use tbtop_admin::dsl::{FieldBuilder, S};

use crate::BoxFuture;
use crate::blocks::{ResolveContext, ResolveError};
use crate::forms;
use crate::markdown::MarkdownContext;

pub trait PageType: Send + Sync + 'static {
    /// Label in the admin; `None` = the key.
    fn label(&self) -> Option<&str> {
        None
    }

    /// Type fields stored on `pages.fields` and resolved into `page.fields`.
    fn fields(&self, _s: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }

    /// schema.org types a page of this type may be; the first is the default (a page picks
    /// another in `seo.schema.type`).
    fn schema_types(&self) -> &[&'static str] {
        &["WebPage", "AboutPage", "ContactPage", "ItemPage"]
    }

    /// `page.fields` from the stored values, already in the page's locale.
    fn resolve(
        &self,
        input: &Map<String, Value>,
        ctx: &ResolveContext,
    ) -> impl Future<Output = Result<Map<String, Value>, ResolveError>> + Send {
        async move { Ok(forms::resolve(&self.fields(&S::new()), input, ctx).await) }
    }

    /// This type's part of a page's markdown twin, after the blocks; `None` adds nothing.
    fn to_markdown(&self, _ctx: &MarkdownContext) -> impl Future<Output = Option<String>> + Send {
        async { None }
    }
}

/// [`PageType`] behind a pointer: what the registry holds.
pub trait AnyPageType: Send + Sync {
    fn label(&self) -> Option<&str>;
    fn fields(&self, s: &S) -> Vec<FieldBuilder>;
    fn schema_types(&self) -> &[&'static str];
    fn resolve<'a>(
        &'a self,
        input: &'a Map<String, Value>,
        ctx: &'a ResolveContext,
    ) -> BoxFuture<'a, Result<Map<String, Value>, ResolveError>>;
    fn to_markdown<'a>(&'a self, ctx: &'a MarkdownContext) -> BoxFuture<'a, Option<String>>;
}

impl<T: PageType> AnyPageType for T {
    fn label(&self) -> Option<&str> {
        PageType::label(self)
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        PageType::fields(self, s)
    }

    fn schema_types(&self) -> &[&'static str] {
        PageType::schema_types(self)
    }

    fn resolve<'a>(
        &'a self,
        input: &'a Map<String, Value>,
        ctx: &'a ResolveContext,
    ) -> BoxFuture<'a, Result<Map<String, Value>, ResolveError>> {
        Box::pin(PageType::resolve(self, input, ctx))
    }

    fn to_markdown<'a>(&'a self, ctx: &'a MarkdownContext) -> BoxFuture<'a, Option<String>> {
        Box::pin(PageType::to_markdown(self, ctx))
    }
}

/// The plain `page` type every site has. The built-in types are registered in
/// [`Registries::default`](crate::registry::Registries), in this order.
#[derive(Default)]
pub struct BasicPage;

impl PageType for BasicPage {}

/// A section of articles (a blog, news), possibly nested.
#[derive(Default)]
pub struct CategoryType;

impl PageType for CategoryType {
    fn schema_types(&self) -> &[&'static str] {
        &["CollectionPage"]
    }

    /// `## In this section` with the live, indexable children.
    async fn to_markdown(&self, ctx: &MarkdownContext) -> Option<String> {
        let mut items = Vec::new();
        for child in ctx.children(ctx.per_type).await {
            items.extend(ctx.page_item(&child).await);
        }
        if items.is_empty() {
            return None;
        }
        let heading = if ctx.locale() == "uk" { "У цьому розділі" } else { "In this section" };
        Some(format!("{}\n\n{}", ctx.heading(heading, 2), ctx.list(&items)))
    }
}

/// A post under a category.
#[derive(Default)]
pub struct ArticleType;

impl PageType for ArticleType {
    fn schema_types(&self) -> &[&'static str] {
        &["Article", "NewsArticle", "BlogPosting"]
    }
}
