//! The 404 answer: the live `error_4xx` system page, else a fallback with a stock heading.
//! A port of PHP `ErrorResponse` and `FallbackProps` for client errors.

use serde_json::{Map, Value, json};

use super::answer::{PageAnswer, SiteRequest};
use super::{Site, SiteError, spec};
use crate::blocks::ResolveContext;
use crate::store::LanguageRow;

/// The system page an editor fills for 4xx answers.
const ERROR_4XX: &str = "error_4xx";

impl Site {
    pub(super) async fn not_found(
        &self,
        request: &SiteRequest,
        ctx: &ResolveContext,
        languages: &[LanguageRow],
    ) -> Result<PageAnswer, SiteError> {
        let mut props = Map::new();
        props.insert("cms".into(), self.shared(ctx, languages).await?);
        props.insert("errors".into(), json!({}));
        let page = self.store.page_by_system_key(ERROR_4XX).await?.filter(|p| p.is_live(ctx.now));
        let own = match page {
            Some(page) => {
                let mut own = self.page_props(&page, ctx, "", languages).await?;
                as_error_page(&mut own);
                own
            }
            None => self.fallback_props(&ctx.locales.locale).await?,
        };
        props.extend(own);
        Ok(PageAnswer {
            component: self.config.component.clone(),
            url: request.uri.clone(),
            props,
            status: 404,
            headers: Vec::new(),
            miss: None,
        })
    }

    /// No error page to render: the page shape with a heading and every SEO key empty.
    async fn fallback_props(&self, locale: &str) -> Result<Map<String, Value>, SiteError> {
        let settings = self.frontend_settings().await?;
        let heading = heading(locale);
        let site_name = settings.get("site.name").and_then(Value::as_str).unwrap_or_default();
        let card = settings.get("seo.twitter_card").and_then(Value::as_str);
        let twitter_card = if card == Some("summary_large_image") { "summary_large_image" } else { "summary" };
        let props = json!({
            "page": {
                "id": null, "type": "page", "subtype": null, "status": null, "name": null, "title": null,
                "heading": heading, "summary": null, "body": "", "image": null, "fields": {},
            },
            "render": spec::assemble(&[], &self.config.root_kind),
            "seo": {
                "title": heading, "description": "", "canonical": null,
                "ogImage": null, "ogImageAlt": null, "ogImageType": null, "ogImageWidth": null, "ogImageHeight": null,
                "ogTitle": "", "ogDescription": "", "noindex": true, "siteName": site_name, "ogType": "website",
                "ogUrl": null, "ogLocale": null, "ogLocaleAlternates": [],
                "articlePublishedTime": null, "articleModifiedTime": null, "articleAuthor": null,
                "twitterCard": twitter_card, "alternates": [], "xDefault": null, "ownTitle": "", "ownDescription": "",
                "favicon": null, "verificationGoogle": null, "verificationBing": null, "jsonLd": [],
            },
            "breadcrumbs": [],
            "path": null,
            "isPreview": false,
        });
        Ok(props.as_object().cloned().unwrap_or_default())
    }
}

/// An error page has no URL of its own and is not a node of the site.
fn as_error_page(props: &mut Map<String, Value>) {
    if let Some(page) = props.get_mut("page").and_then(Value::as_object_mut) {
        page.remove("layout");
    }
    if let Some(seo) = props.get_mut("seo").and_then(Value::as_object_mut) {
        seo.insert("canonical".into(), Value::Null);
        seo.insert("ogUrl".into(), Value::Null);
        seo.insert("noindex".into(), json!(true));
        seo.insert("jsonLd".into(), json!([]));
    }
    props.insert("breadcrumbs".into(), json!([]));
    props.insert("path".into(), Value::Null);
}

/// The stock heading. UI string localization is not ported in the spike.
fn heading(locale: &str) -> &'static str {
    match locale {
        "uk" => "Сторінку не знайдено",
        _ => "Page not found",
    }
}
