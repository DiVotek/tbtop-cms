//! The shared `cms` prop every site page gets. PHP's `ShareCmsProps`, without the legacy
//! `cms.layout` and the `site.contacts.*` lists the spike drops.

use serde_json::{Map, Value, json};

use super::{Site, SiteError};
use crate::blocks::ResolveContext;
use crate::store::LanguageRow;

/// Settings that store a media id; the shared prop carries the URL instead.
const MEDIA_KEYS: [&str; 4] = ["site.logo", "site.favicon", "seo.default_og_image", "seo.identity.logo"];

impl Site {
    pub(super) async fn shared(&self, ctx: &ResolveContext, languages: &[LanguageRow]) -> Result<Value, SiteError> {
        let locales = &ctx.locales;
        let frontend: Vec<Value> = languages
            .iter()
            .filter(|l| l.is_frontend_active)
            .map(|l| json!({ "locale": l.locale, "name": l.name, "is_default": l.is_default }))
            .collect();
        let mut settings = self.frontend_settings().await?;
        for key in MEDIA_KEYS {
            if let Some(value) = settings.get_mut(key) {
                let url = self.media_row(value).await.and_then(|row| self.media_url(&row));
                *value = json!(url);
            }
        }
        settings.extend(self.public_groups(ctx).await?);
        Ok(json!({
            "settings": settings,
            "locale": locales.locale,
            "defaultLocale": locales.fallback,
            "languages": frontend,
            "shell": self.layout("shell", ctx).await?,
            "systemPages": self.system_page_urls(locales, ctx.now).await?,
            "debug": self.config.debug(),
            "strings": { "previewBanner": preview_banner(&locales.locale) },
        }))
    }

    /// `site.*` and `seo.*` settings, JSON-decoded; media keys still hold ids.
    pub(crate) async fn frontend_settings(&self) -> Result<Map<String, Value>, SiteError> {
        let mut out = Map::new();
        for (key, raw) in self.store.settings().await? {
            if !(key.starts_with("site.") || key.starts_with("seo.")) {
                continue;
            }
            match raw.as_deref().map_or(Ok(Value::Null), serde_json::from_str) {
                Ok(value) => {
                    out.insert(key, value);
                }
                Err(e) => tracing::warn!(key, error = %e, "settings.decode_failed"),
            }
        }
        Ok(out)
    }
}

/// The stock preview banner text. UI string localization is not ported in the spike.
fn preview_banner(locale: &str) -> &'static str {
    match locale {
        "uk" => "Попередній перегляд чернетки — сторінку не опубліковано.",
        _ => "Draft preview — this page is not published.",
    }
}
