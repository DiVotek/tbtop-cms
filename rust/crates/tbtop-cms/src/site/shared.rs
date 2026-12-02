//! The shared `cms` prop every site page gets. PHP's `ShareCmsProps`, without the legacy
//! `cms.layout` and the `site.contacts.*` lists the spike drops.

use serde_json::{Map, Value, json};

use super::{Site, SiteError};
use crate::blocks::ResolveContext;
use crate::store::LanguageRow;

impl Site {
    pub(super) async fn shared(&self, ctx: &ResolveContext, languages: &[LanguageRow]) -> Result<Value, SiteError> {
        let locales = &ctx.locales;
        let frontend: Vec<Value> = languages
            .iter()
            .filter(|l| l.is_frontend_active)
            .map(|l| json!({ "locale": l.locale, "name": l.name, "is_default": l.is_default }))
            .collect();
        Ok(json!({
            "settings": self.frontend_settings().await?,
            "locale": locales.locale,
            "defaultLocale": locales.fallback,
            "languages": frontend,
            "shell": self.layout("shell", ctx).await?,
            // System pages are not ported in the spike; PHP sends `[]` when none has a URL.
            "systemPages": [],
            "debug": self.config.debug(),
            "strings": { "previewBanner": preview_banner(&locales.locale) },
        }))
    }

    /// `site.*` and `seo.*` settings, JSON-decoded.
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
