//! Layout saves: an area's block list and the layout's own values land in their own
//! `tbtop_layouts` rows, one write leaves the other column alone, and the site resolves both.

use std::sync::Arc;

use pretty_assertions::assert_eq;
use serde_json::json;
use tbtop_cms::layouts;
use tbtop_cms::locale::Locales;
use tbtop_cms::prelude::*;
use tbtop_cms::registry::Registries;
use tbtop_cms::store::{LayoutRow, LayoutWrite, MemoryStore};
use tbtop_cms::{Site, SiteConfig};

struct Note;

impl Block for Note {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("text").translatable()]
    }
}

struct Promo;

impl Layout for Promo {
    fn label(&self) -> &str {
        "Promo"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("tagline").translatable(), blocks("banner")]
    }
}

fn site() -> Site {
    let registries = Registries::default();
    registries.blocks.register("note", Note).unwrap();
    registries.layouts.register("promo", Promo).unwrap();
    Site {
        registries: Arc::new(registries),
        store: Arc::new(MemoryStore::default()),
        config: SiteConfig { debug: Some(false), ..SiteConfig::default() },
    }
}

#[tokio::test]
async fn a_write_keeps_the_other_column() {
    let site = site();
    site.store.save_layout("promo", LayoutWrite::Data(json!({ "tagline": "a" })), 1).await.unwrap();
    site.store.save_layout("promo", LayoutWrite::Content(json!([])), 2).await.unwrap();
    site.store.save_layout("promo", LayoutWrite::Data(json!({ "tagline": "b" })), 3).await.unwrap();
    let rows = site.store.layouts().await.unwrap();
    assert_eq!(
        rows,
        [LayoutRow {
            slot: "promo".into(),
            content: Some(json!([])),
            data: Some(json!({ "tagline": "b" })),
            updated_at: Some(3),
        }]
    );
}

#[tokio::test]
async fn the_site_reads_the_saved_values_and_area() {
    let site = site();
    let tagline = json!({ "tagline": { "en": "Spring sale", "uk": "Весняний розпродаж" } });
    site.store.save_layout("promo", LayoutWrite::Data(tagline), 1).await.unwrap();
    let banner = json!([{ "id": "n1", "kind": "note", "active": true, "sort": 0, "data": { "text": { "en": "Hi", "uk": "Привіт" } } }]);
    site.store.save_layout("promo.banner", LayoutWrite::Content(banner), 1).await.unwrap();

    let locales = Locales { locale: "uk".into(), fallback: "en".into(), all: vec!["en".into(), "uk".into()] };
    let ctx = ResolveContext::new(&site, locales, None, 0);
    let rows = site.store.layouts().await.unwrap();
    let layout = site.registries.layouts.get("promo").unwrap();
    let resolved = layouts::for_site("promo", layout.as_ref(), &rows, &ctx, "page").await;

    assert_eq!(resolved["data"]["tagline"], json!("Весняний розпродаж"));
    assert_eq!(resolved["data"]["banner"]["elements"]["n1"]["props"]["text"], json!("Привіт"));
}
