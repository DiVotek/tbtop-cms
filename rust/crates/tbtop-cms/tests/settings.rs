//! Host settings groups: declared with an attribute, stored as `{key}.{field}`, and a
//! public one reaches the site as `cms.settings.{key}`.

use std::path::PathBuf;
use std::sync::Arc;

use serde_json::{Map, json};
use tbtop_cms::prelude::*;
use tbtop_cms::registry::{Discover, Registries, RegistryError};
use tbtop_cms::site::{Answer, SiteRequest};
use tbtop_cms::store::golden;
use tbtop_cms::{Site, SiteConfig};

#[settings_group]
#[derive(Default)]
pub struct ShopSettings;

impl SettingsGroup for ShopSettings {
    fn label(&self) -> &str {
        "Shop"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("currency").default_value("EUR"), s.text("banner").translatable()]
    }

    fn is_public(&self) -> bool {
        true
    }
}

#[derive(Default)]
struct Private;

impl SettingsGroup for Private {
    fn label(&self) -> &str {
        "Private"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("token")]
    }
}

#[test]
fn the_key_comes_from_the_struct_name_without_settings() {
    assert_eq!(ShopSettings::KEY, "shop");
    let registries = Registries::default();
    registries.discover(&Discover::All).unwrap();
    assert!(registries.settings_groups.has("shop"));
}

#[test]
fn a_key_must_be_a_snake_case_name_and_not_a_built_in_prefix() {
    let registries = Registries::default();
    let reason = |key: &str| match registries.settings_groups.register(key, Private) {
        Err(RegistryError::Invalid { .. }) => true,
        other => panic!("{key}: {other:?}"),
    };
    assert!(reason("seo"));
    assert!(reason("Shop"));
    assert!(reason("1shop"));
    registries.settings_groups.register("private", Private).unwrap();
}

#[tokio::test]
async fn a_saved_group_reaches_the_site_flattened_to_the_locale() {
    let path = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../tests/Golden/fixtures/blog/input.json");
    let (store, now) = golden::load(&serde_json::from_str(&std::fs::read_to_string(path).unwrap()).unwrap());
    let registries = Registries::default();
    registries.discover(&Discover::Crates(vec!["tbtop_cms".into()])).unwrap();
    registries.settings_groups.register("shop", ShopSettings).unwrap();
    registries.settings_groups.register("private", Private).unwrap();
    let config = SiteConfig { base_url: Some("http://localhost".into()), debug: Some(false), ..SiteConfig::default() };
    let site = Site { registries: Arc::new(registries), store: Arc::new(store), config };

    let shop = site.registries.settings_groups.get("shop").unwrap();
    let form: Map<String, Value> =
        json!({ "banner": { "en": "Sale", "uk": "Знижки" }, "stray": 1 }).as_object().cloned().unwrap();
    site.save_group("shop", shop.as_ref(), &form).await.unwrap();
    let private = site.registries.settings_groups.get("private").unwrap();
    site.save_group("private", private.as_ref(), &json!({ "token": "x" }).as_object().cloned().unwrap()).await.unwrap();

    let record = site.group_record("shop", shop.as_ref()).await.unwrap();
    assert_eq!(
        Value::Object(record),
        json!({ "banner": { "en": "Sale", "uk": "Знижки" } }),
        "no default, no stray key"
    );

    let props = |answer| match answer {
        Answer::Page(page) => page.props,
        _ => panic!("not a page"),
    };
    let uk = props(site.answer(&SiteRequest { inertia: true, ..SiteRequest::get("/uk") }, now).await.unwrap());
    assert_eq!(uk["cms"]["settings"]["shop"], json!({ "currency": "EUR", "banner": "Знижки" }));
    assert!(uk["cms"]["settings"].get("private").is_none(), "a group is private by default");
    assert!(uk["cms"]["settings"].get("private.token").is_none(), "its keys stay off the site");
}
