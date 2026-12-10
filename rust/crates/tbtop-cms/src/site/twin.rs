//! The markdown twin answer: the page as markdown for agents.

use serde_json::Value;

use super::answer::{Answer, TextAnswer};
use super::props::{ResolvedPage, page_text};
use super::{Discovery, Site, SiteError};
use crate::blocks::ResolveContext;
use crate::markdown::{self, MarkdownContext, page::Twin, text as md};
use crate::seo::own;
use crate::store::{LanguageRow, PageRow};

const DEFAULT_PER_TYPE: usize = 50;
const MAX_PER_TYPE: usize = 500;

impl Site {
    pub(super) async fn markdown_answer(
        &self,
        page: &PageRow,
        request: &ResolveContext,
        languages: &[LanguageRow],
        discovery: &Discovery,
    ) -> Result<Answer, SiteError> {
        let ResolvedPage { ctx, blocks, seo, .. } = self.resolve_page(page, request, languages).await?;
        let settings = self.frontend_settings().await?;
        let locales = &request.locales;
        let canonical = seo["canonical"].as_str().unwrap_or_default().to_string();
        let per_type = settings
            .get("seo.llms_txt.per_type")
            .and_then(|v| v.as_u64().or_else(|| v.as_str().and_then(|s| s.parse().ok())))
            .filter(|n| *n >= 1)
            .map_or(DEFAULT_PER_TYPE, |n| (n as usize).min(MAX_PER_TYPE));
        let md_ctx = MarkdownContext {
            page: page.clone(),
            locales: locales.clone(),
            url: canonical.clone(),
            fields: ctx.fields.clone(),
            per_type,
            site: self.clone(),
            now: request.now,
            markdown_links: discovery.markdown,
        };
        let type_part = match self.registries.page_types.get(&page.page_type) {
            Some(t) => t.page_type.to_markdown(&md_ctx).await.map(|s| s.trim().to_string()).unwrap_or_default(),
            None => String::new(),
        };
        let intro = {
            let raw = settings.get("seo.llms_txt.intro");
            own::non_empty(own::localized(raw, &locales.locale))
                .unwrap_or_else(|| own::localized(raw, &locales.fallback))
        };
        let intro = md::block(&intro);
        let about = if intro.is_empty() {
            String::new()
        } else {
            let site = md::inline(settings.get("site.name").and_then(Value::as_str).unwrap_or_default());
            let label = if locales.locale == "uk" { format!("Про {site}") } else { format!("About {site}") };
            format!("{}\n\n{intro}", md::heading(2, &label))
        };
        let body = body_value(page, &locales.locale, &locales.fallback);
        let twin = Twin {
            heading: page_text(page, "heading", locales),
            summary: page_text(page, "summary", locales),
            body: body.as_ref(),
            blocks: &blocks,
            seo: &seo,
            type_part,
            about,
        };
        let mut headers = vec![("link", format!("<{canonical}>; rel=\"canonical\"")), ("vary", "Accept".to_string())];
        if seo["noindex"] == true {
            headers.push(("x-robots-tag", "noindex".to_string()));
        }
        if let Some(signals) = &discovery.signals {
            headers.push(("content-signal", signals.clone()));
        }
        let body = markdown::page::render(&md_ctx, twin, &self.registries);
        Ok(Answer::Text(TextAnswer { content_type: markdown::CONTENT_TYPE, body, headers }))
    }
}

/// The stored body in the locale, else the default locale.
fn body_value(page: &PageRow, locale: &str, fallback: &str) -> Option<Value> {
    let map = page.translations("body");
    [locale, fallback].into_iter().filter_map(|l| map.get(l)).find(|v| !crate::locale::is_blank(v)).cloned()
}
