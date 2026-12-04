//! The page's trail: home, live ancestors, the page. A port of PHP `Breadcrumbs`.

use serde_json::{Value, json};

use super::{Site, SiteError};
use crate::locale::Locales;
use crate::store::PageRow;

impl Site {
    pub(super) async fn breadcrumbs(&self, page: &PageRow, locales: &Locales, now: i64) -> Result<Value, SiteError> {
        let mut chain = self.live_ancestors(page, now).await?;
        if let Some(home) = self.store.page_by_system_key("home").await?.filter(|h| h.is_live(now))
            && home.id != page.id
            && !chain.iter().any(|p| p.id == home.id)
        {
            chain.insert(0, home);
        }
        chain.push(page.clone());
        if chain.len() < 2 {
            return Ok(json!([]));
        }

        let ids: Vec<i64> = chain.iter().map(|p| p.id).collect();
        let paths = self.store.paths(&locales.locale, &ids).await?;
        let crumbs = chain.iter().map(|p| {
            let path = paths.get(&p.id).cloned().unwrap_or_default();
            let url = self.url_path(&path, &locales.locale, &locales.fallback);
            json!({ "label": label(p, locales), "path": path, "url": url })
        });
        Ok(Value::Array(crumbs.collect()))
    }

    /// Parents from the root down, skipping ones that are not live.
    async fn live_ancestors(&self, page: &PageRow, now: i64) -> Result<Vec<PageRow>, SiteError> {
        let mut chain = Vec::new();
        let mut parent = page.parent_id;
        while let Some(id) = parent {
            let Some(p) = self.store.page(id).await? else { break };
            parent = p.parent_id;
            if p.is_live(now) {
                chain.insert(0, p);
            }
        }
        Ok(chain)
    }
}

/// The page's name, else its title, in the locale and then the default locale.
fn label(page: &PageRow, locales: &Locales) -> String {
    for candidate in [&locales.locale, &locales.fallback] {
        for column in ["name", "title"] {
            if let Some(Value::String(s)) = page.translations(column).get(candidate.as_str())
                && !s.trim().is_empty()
            {
                return s.clone();
            }
        }
    }
    String::new()
}
