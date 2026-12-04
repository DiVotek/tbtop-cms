//! Media from tbtop/admin's library: the `media` field, `ctx.media_image`, the page image,
//! og:image and the sitemap.

use std::sync::Arc;

use serde_json::{Value, json};
use tbtop_cms::blocks::resolve_list;
use tbtop_cms::locale::Locales;
use tbtop_cms::media::MediaImage;
use tbtop_cms::prelude::*;
use tbtop_cms::registry::Registries;
use tbtop_cms::site::{Answer, SiteRequest};
use tbtop_cms::store::{LanguageRow, MediaRow, MemoryStore, PageRow, SlugRow};
use tbtop_cms::{Site, SiteConfig};

struct Gallery;

impl Block for Gallery {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.media("cover"), s.media("photos").multiple()]
    }
}

fn media(id: i64, path: &str) -> MediaRow {
    MediaRow {
        id,
        disk: "public".into(),
        path: path.into(),
        mime: "image/jpeg".into(),
        alt: Some("A cat".into()),
        width: Some(1200),
        height: Some(800),
        sizes: None,
    }
}

fn site(pages: Vec<PageRow>, settings: Vec<(&str, &str)>) -> Site {
    let mut banner = media(1, "media/banner.jpg");
    banner.sizes = Some(json!({
        "thumb": { "path": "media/banner-thumb.jpg", "width": 300, "height": 200 },
        "square": { "path": "media/banner-square.jpg", "width": 400, "height": 400 },
        "medium": { "path": "media/banner-medium.jpg", "width": 600, "height": 400 },
        "huge": { "path": "media/banner-huge.jpg", "width": 2400, "height": 1600 },
    }));
    let pathless = MediaRow { path: " ".into(), ..media(3, "") };
    let mut pdf = media(4, "docs/price.pdf");
    (pdf.mime, pdf.alt, pdf.width, pdf.height) = ("application/pdf".into(), Some(String::new()), Some(10), None);
    let slugs: Vec<SlugRow> = pages
        .iter()
        .map(|p| SlugRow { page_id: p.id, locale: "en".into(), path: format!("p{}", p.id), ..SlugRow::default() })
        .collect();
    let store = MemoryStore {
        languages: vec![LanguageRow {
            name: "English".into(),
            locale: "en".into(),
            og_locale: None,
            is_default: true,
            is_admin_active: true,
            is_frontend_active: true,
        }]
        .into(),
        pages: pages.into(),
        page_slugs: slugs.into(),
        settings: settings.into_iter().map(|(k, v)| (k.to_string(), Some(v.to_string()))).collect::<Vec<_>>().into(),
        media: vec![banner, media(2, "media/cat.jpg"), pathless, pdf].into(),
        ..MemoryStore::default()
    };
    let registries = Registries::default();
    registries.blocks.register("Gallery", Gallery).unwrap();
    let config = SiteConfig { base_url: Some("https://site.test".into()), debug: Some(false), ..SiteConfig::default() };
    Site { registries: Arc::new(registries), store: Arc::new(store), config }
}

fn page(id: i64, image: Option<&str>, seo: Value) -> PageRow {
    PageRow {
        id,
        page_type: "page".into(),
        status: "published".into(),
        name: Some(json!({ "en": format!("Page {id}") })),
        image: image.map(str::to_string),
        seo: Some(seo),
        ..PageRow::default()
    }
}

fn ctx(site: &Site) -> ResolveContext {
    let locales = Locales { locale: "en".into(), fallback: "en".into(), all: vec!["en".into()] };
    ResolveContext::new(site, locales, None, 0)
}

async fn props(site: &Site, path: &str) -> serde_json::Map<String, Value> {
    match site.answer(&SiteRequest::get(path), 0).await.unwrap() {
        Answer::Page(page) => page.props,
        _ => panic!("{path}: not a page"),
    }
}

#[tokio::test]
async fn a_media_field_resolves_to_urls_and_drops_what_has_no_file() {
    let site = site(vec![], vec![]);
    let content = [
        json!({ "id": "a", "kind": "Gallery", "data": { "cover": "2", "photos": [1, "2", 3, 99, "x", -1] } }),
        json!({ "id": "b", "kind": "Gallery", "data": { "cover": 3, "photos": "1" } }),
    ];

    let blocks = resolve_list(&content, &ctx(&site)).await;

    assert_eq!(blocks[0].props["cover"], "/storage/media/cat.jpg");
    assert_eq!(blocks[0].props["photos"], json!(["/storage/media/banner.jpg", "/storage/media/cat.jpg"]));
    assert_eq!(blocks[1].props["cover"], Value::Null, "a pathless row is not an image");
    assert_eq!(blocks[1].props["photos"], json!([]));
}

#[tokio::test]
async fn an_image_offers_its_proportional_smaller_variants_as_a_srcset() {
    let site = site(vec![], vec![]);
    let image = ctx(&site).media_image(&json!(1)).await.unwrap();
    assert_eq!(
        image,
        MediaImage {
            src: "/storage/media/banner.jpg".into(),
            srcset: Some(
                "/storage/media/banner-thumb.jpg 300w, /storage/media/banner-medium.jpg 600w, \
                 /storage/media/banner.jpg 1200w"
                    .into()
            ),
            width: Some(1200),
            height: Some(800),
            alt: Some("A cat".into()),
        }
    );
    assert_eq!(ctx(&site).media_image(&json!("2")).await.unwrap().srcset, None, "no variants, no srcset");
    assert_eq!(ctx(&site).media_image(&json!(3)).await, None);
}

#[tokio::test]
async fn an_external_disk_keeps_its_absolute_base() {
    let mut site = site(vec![], vec![]);
    site.config.media_disks = vec![("public".into(), "https://cdn.test/files/".into())];
    assert_eq!(ctx(&site).media_url(&json!(2)).await.as_deref(), Some("https://cdn.test/files/media/cat.jpg"));
}

#[tokio::test]
async fn the_page_image_and_og_image_come_from_the_library() {
    let site = site(vec![page(10, Some("2"), json!({}))], vec![]);
    let props = props(&site, "/p10").await;

    assert_eq!(props["page"]["image"], "/storage/media/cat.jpg");
    let seo = &props["seo"];
    assert_eq!(seo["ogImage"], "https://site.test/storage/media/cat.jpg");
    assert_eq!(
        (&seo["ogImageAlt"], &seo["ogImageType"], &seo["ogImageWidth"], &seo["ogImageHeight"]),
        (&json!("A cat"), &json!("image/jpeg"), &json!(1200), &json!(800))
    );
    assert_eq!(seo["twitterCard"], "summary_large_image", "auto picks the large card for an image");
    let node = seo["jsonLd"].as_array().unwrap().iter().find(|n| n["@type"] == "WebPage").unwrap();
    assert_eq!(node["image"], "https://site.test/storage/media/cat.jpg");
}

#[tokio::test]
async fn og_image_prefers_the_override_then_the_page_image_then_the_site_default() {
    let pages = vec![
        page(10, Some("2"), json!({ "og_image": "4" })),
        page(11, None, json!({})),
        page(12, Some("99"), json!({})),
    ];
    let site = site(pages, vec![("seo.default_og_image", "\"1\""), ("site.favicon", "\"2\"")]);

    let over = props(&site, "/p10").await["seo"].clone();
    assert_eq!(over["ogImage"], "https://site.test/storage/docs/price.pdf");
    assert_eq!(
        (&over["ogImageAlt"], &over["ogImageType"]),
        (&Value::Null, &Value::Null),
        "blank alt, not an image mime"
    );
    assert_eq!((&over["ogImageWidth"], &over["ogImageHeight"]), (&Value::Null, &Value::Null), "a size only as a pair");
    assert_eq!(over["favicon"], "/storage/media/cat.jpg");

    let settings = props(&site, "/p10").await["cms"]["settings"].clone();
    assert_eq!(settings["site.favicon"], "/storage/media/cat.jpg", "the shared prop carries URLs, not ids");
    assert_eq!(settings["seo.default_og_image"], "/storage/media/banner.jpg");
    assert_eq!(props(&site, "/p11").await["seo"]["ogImage"], "https://site.test/storage/media/banner.jpg");
    let broken = props(&site, "/p12").await["seo"].clone();
    assert_eq!(broken["ogImage"], Value::Null, "a broken pick is still the editor's choice");
    assert_eq!(broken["twitterCard"], "summary");
}

#[tokio::test]
async fn the_sitemap_lists_a_page_own_image_only() {
    let site =
        site(vec![page(10, Some("2"), json!({})), page(11, None, json!({}))], vec![("seo.default_og_image", "\"1\"")]);
    let Answer::Text(xml) = site.answer(&SiteRequest::get("/sitemap-1.xml"), 0).await.unwrap() else {
        panic!("not a sitemap");
    };
    assert!(xml.body.contains("<loc>https://site.test/p10</loc>"));
    assert!(
        xml.body.contains("<image:image><image:loc>https://site.test/storage/media/cat.jpg</image:loc></image:image>")
    );
    assert_eq!(xml.body.matches("<image:image>").count(), 1, "the site default is not listed");
}
