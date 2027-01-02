//! `cms.systemPages`: the URL of each live system page that has one, in the locale.
//! A port of PHP `SystemPages::urls()` for the built-in `home`; host-declared system pages
//! are not ported.

use serde_json::{Map, Value, json};

use super::{Site, SiteError};
use crate::locale::Locales;

/// System page keys that are reachable at a URL (error pages are not).
const WITH_URL: [&str; 1] = ["home"];

impl Site {
    /// `{key: url}`; `[]` when none has one, as PHP serializes an empty array.
    pub(super) async fn system_page_urls(&self, locales: &Locales, now: i64) -> Result<Value, SiteError> {
        let mut urls = Map::new();
        for key in WITH_URL {
            let Some(page) = self.store.page_by_system_key(key).await?.filter(|p| p.is_live(now)) else { continue };
            if let Some(path) = self.store.paths(&locales.locale, &[page.id]).await?.remove(&page.id) {
                urls.insert(key.into(), json!(self.url_path(&path, &locales.locale, &locales.fallback)));
            }
        }
        Ok(if urls.is_empty() { json!([]) } else { Value::Object(urls) })
    }
}
