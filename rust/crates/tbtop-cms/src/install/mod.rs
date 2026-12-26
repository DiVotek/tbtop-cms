//! `cms:install` and `cms:system-pages`: seed the languages from [`SiteConfig::languages`]
//! and create the system pages that do not exist yet. A port of PHP `InstallCommand`,
//! `LanguageSeeder` and `SystemPages::sync` for the built-in `home`.
//!
//! [`SiteConfig::languages`]: crate::site::SiteConfig::languages

mod command;

pub use command::{install, system_pages};
use serde_json::json;

use crate::site::{Site, SiteError};
use crate::store::{LanguageRow, PageRow};

/// The system pages the cms declares (PHP `SystemPages::all()` without error pages).
const SYSTEM_PAGES: [SystemPage; 1] = [SystemPage { key: "home", page_type: "page", name: "Home" }];

struct SystemPage {
    key: &'static str,
    page_type: &'static str,
    name: &'static str,
}

/// What [`Site::install`] created; empty on a re-run.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Installed {
    /// Locales added.
    pub languages: Vec<String>,
    /// System page keys created.
    pub system_pages: Vec<String>,
}

/// The language a fresh install starts with (PHP `tbtop-cms.languages.seed`).
pub fn default_languages() -> Vec<LanguageRow> {
    vec![LanguageRow {
        name: "English".into(),
        locale: "en".into(),
        og_locale: None,
        is_default: true,
        is_admin_active: true,
        is_frontend_active: true,
    }]
}

impl Site {
    /// Adds each configured language whose locale is missing, then the missing system pages.
    /// Safe to re-run: what exists is left as it is.
    pub async fn install(&self, now: i64) -> Result<Installed, SiteError> {
        let mut installed = Installed::default();
        for (sort, language) in (0_i64..).zip(&self.config.languages) {
            if self.store.insert_language(language, sort, now).await? {
                installed.languages.push(language.locale.clone());
            }
        }
        installed.system_pages = self.sync_system_pages(now).await?;
        Ok(installed)
    }

    /// Declared system pages whose type is not registered: `home → page`.
    pub fn invalid_system_pages(&self) -> Vec<String> {
        SYSTEM_PAGES
            .iter()
            .filter(|p| !self.registries.page_types.has(p.page_type))
            .map(|p| format!("{} → {}", p.key, p.page_type))
            .collect()
    }

    /// Creates each system page that does not exist yet, published, in the default locale;
    /// returns their keys. A page whose type is not registered is skipped
    /// ([`Site::invalid_system_pages`] names it).
    pub async fn sync_system_pages(&self, now: i64) -> Result<Vec<String>, SiteError> {
        let languages = self.store.languages().await?;
        let locale = languages.iter().find(|l| l.is_default).map_or("en", |l| l.locale.as_str()).to_string();
        let mut created = Vec::new();
        for page in &SYSTEM_PAGES {
            if !self.registries.page_types.has(page.page_type)
                || self.store.page_by_system_key(page.key).await?.is_some()
            {
                continue;
            }
            let row = PageRow {
                page_type: page.page_type.into(),
                status: "published".into(),
                published_at: Some(now),
                is_system: true,
                system_key: Some(page.key.into()),
                is_indexable: Some(true),
                name: Some(json!({ &locale: page.name })),
                title: Some(json!({ &locale: page.name })),
                content: Some(json!([])),
                ..PageRow::default()
            };
            self.store.insert_page(&row, now).await?;
            created.push(page.key.to_string());
        }
        Ok(created)
    }
}
