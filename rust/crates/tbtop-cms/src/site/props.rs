//! The page's own props: `page`, `render`, `seo`, `breadcrumbs`, `path`, `isPreview`.

use serde_json::{Map, Value, json};
use tbtop_admin::dsl::S;

use super::{Site, SiteError, spec};
use crate::blocks::{ResolveContext, resolve_list};
use crate::forms::translatable_paths;
use crate::layouts;
use crate::locale::{Locales, is_blank};
use crate::page_types::AnyPageType;
use crate::richtext;
use crate::seo;
use crate::store::{LanguageRow, PageRow};

impl Site {
    pub(super) async fn page_props(
        &self,
        page: &PageRow,
        request: &ResolveContext,
        path: &str,
        languages: &[LanguageRow],
    ) -> Result<Map<String, Value>, SiteError> {
        let (locales, now) = (&request.locales, request.now);
        let registered = self.registries.page_types.get(&page.page_type);
        let mut ctx = request.for_page(Some(page.clone()));
        if let Some(t) = &registered {
            ctx.fields = type_fields(t.page_type.as_ref(), page, &ctx).await;
        }
        let content = page.content.as_ref().and_then(Value::as_array).cloned().unwrap_or_default();
        let blocks = resolve_list(&content, &ctx).await;

        let layout = match registered.as_ref().and_then(|t| t.layout.clone()) {
            Some(key) => self.layout(&key, request).await?,
            None => Value::Null,
        };
        let text = |column: &str| page_text(page, column, locales);
        let page_json = json!({
            "id": page.id,
            "type": page.page_type,
            "subtype": page.subtype,
            "status": page.status,
            "name": text("name"),
            "title": text("title"),
            "heading": text("heading"),
            "summary": text("summary"),
            "body": page_body(page, locales),
            // Media URLs are not ported in the spike.
            "image": Value::Null,
            "fields": ctx.fields,
            "layout": layout,
        });

        let mut out = Map::new();
        out.insert("page".into(), page_json);
        out.insert("render".into(), spec::assemble(&blocks, &self.config.root_kind));
        let trail = self.breadcrumbs(page, locales, now).await?;
        let input = seo::SeoInput { locales, languages, blocks: &blocks, trail: &trail, now };
        out.insert("seo".into(), seo::resolve(self, page, input).await?);
        out.insert("breadcrumbs".into(), trail);
        out.insert("path".into(), json!(path));
        out.insert("isPreview".into(), json!(false));
        Ok(out)
    }

    /// A registered layout as `{key, data}`; `null` when the key is not registered. It
    /// resolves without the page, on the request's loaders.
    pub(super) async fn layout(&self, key: &str, request: &ResolveContext) -> Result<Value, SiteError> {
        let Some(layout) = self.registries.layouts.get(key) else { return Ok(Value::Null) };
        let rows = self.store.layouts().await?;
        let ctx = request.for_page(None);
        Ok(layouts::for_site(key, layout.as_ref(), &rows, &ctx, &self.config.root_kind).await)
    }
}

async fn type_fields(page_type: &dyn AnyPageType, page: &PageRow, ctx: &ResolveContext) -> Map<String, Value> {
    let stored = page.fields.as_ref().and_then(Value::as_object).cloned().unwrap_or_default();
    let input = ctx.locales.flatten(&stored, Some(&translatable_paths(&page_type.fields(&S::new()))));
    page_type.resolve(&input, ctx).await.unwrap_or_else(|e| {
        tracing::warn!(page = page.id, error = %e, "page.fields_resolve_failed");
        Map::new()
    })
}

/// The body's HTML in the locale, else the default locale.
fn page_body(page: &PageRow, locales: &Locales) -> String {
    let map = page.translations("body");
    [&locales.locale, &locales.fallback]
        .into_iter()
        .filter_map(|candidate| map.get(candidate.as_str()))
        .find(|v| !is_blank(v))
        .map(richtext::to_html)
        .unwrap_or_default()
}

/// A translatable column in the locale, else the default locale; `None` when blank.
pub(crate) fn page_text(page: &PageRow, column: &str, locales: &Locales) -> Option<String> {
    let map = page.translations(column);
    [&locales.locale, &locales.fallback]
        .into_iter()
        .filter_map(|candidate| map.get(candidate.as_str()))
        .find(|v| !is_blank(v))
        .and_then(|v| v.as_str().map(str::to_string))
}
