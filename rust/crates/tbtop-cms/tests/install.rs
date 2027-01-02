//! `cms:install` on a bare store: the configured languages and the home page are created
//! once, a re-run adds nothing, and an existing locale is left as it is.

use std::sync::Arc;

use pretty_assertions::assert_eq;
use serde_json::json;
use tbtop_cms::install::Installed;
use tbtop_cms::registry::Registries;
use tbtop_cms::store::{LanguageRow, MemoryStore};
use tbtop_cms::{Site, SiteConfig};

fn site(store: MemoryStore) -> Site {
    Site { registries: Arc::new(Registries::default()), store: Arc::new(store), config: SiteConfig::default() }
}

#[tokio::test]
async fn install_seeds_the_languages_and_the_home_page_once() {
    let site = site(MemoryStore::default());
    let first = site.install(1_000).await.unwrap();
    assert_eq!(first, Installed { languages: vec!["en".into()], system_pages: vec!["home".into()] });

    let languages = site.store.languages().await.unwrap();
    assert_eq!(languages.iter().map(|l| (l.locale.as_str(), l.is_default)).collect::<Vec<_>>(), [("en", true)]);
    let home = site.store.page_by_system_key("home").await.unwrap().expect("home page");
    assert_eq!((home.page_type.as_str(), home.status.as_str(), home.is_system), ("page", "published", true));
    assert_eq!(home.name, Some(json!({ "en": "Home" })));

    assert_eq!(site.install(2_000).await.unwrap(), Installed::default());
}

#[tokio::test]
async fn an_existing_locale_is_kept() {
    let uk = LanguageRow {
        name: "Українська".into(),
        locale: "uk".into(),
        og_locale: None,
        is_default: true,
        is_admin_active: true,
        is_frontend_active: true,
    };
    let site = site(MemoryStore { languages: vec![uk.clone()].into(), ..MemoryStore::default() });
    let mut config = SiteConfig::default();
    config.languages.push(LanguageRow { name: "Ukrainian".into(), ..uk.clone() });
    let site = Site { config, ..site };

    let installed = site.install(1_000).await.unwrap();
    assert_eq!(installed.languages, ["en"]);
    let home = site.store.page_by_system_key("home").await.unwrap().unwrap();
    assert_eq!(home.name, Some(json!({ "uk": "Home" })), "the home page is named in the default locale");
    let names: Vec<String> = site.store.languages().await.unwrap().into_iter().map(|l| l.name).collect();
    assert_eq!(names, ["Українська", "English"]);
}
