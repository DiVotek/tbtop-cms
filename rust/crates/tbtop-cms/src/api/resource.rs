//! A page as the API returns it: its own attributes, its texts and SEO per locale with the
//! locale's slug, its type fields, and where it lives per locale. A port of PHP
//! `PageResource`. Richtext comes back as HTML, the form the API takes it in.
//!
//! `preview_url` is always null: the port's site has no signed draft preview yet (PHP gives
//! null too when the host has no frontend routes).

use serde_json::{Map, Value, json};

use super::fields::{TypeFields, media_id, seo_keys, translation_keys};
use super::locales::ApiLocales;
use crate::richtext;
use crate::site::Site;
use crate::store::{PageRow, SlugRow};

pub(super) fn iso(at: Option<i64>) -> Value {
    at.and_then(|t| chrono::DateTime::from_timestamp(t, 0))
        .map_or(Value::Null, |t| json!(t.to_rfc3339_opts(chrono::SecondsFormat::Secs, false)))
}

/// `draft`, `scheduled`, `published` or `expired` at `now` (PHP `Page::displayState`).
pub(super) fn display_state(page: &PageRow, now: i64) -> &'static str {
    if page.status != "published" {
        "draft"
    } else if page.published_at.is_some_and(|t| t > now) {
        "scheduled"
    } else if page.unpublish_at.is_some_and(|t| t <= now) {
        "expired"
    } else {
        "published"
    }
}

fn blank_to_null(text: Option<&str>) -> Value {
    text.filter(|t| !t.trim().is_empty()).map_or(Value::Null, |t| json!(t))
}

pub(super) struct Presenter<'a> {
    pub site: &'a Site,
    pub locales: &'a ApiLocales,
    pub now: i64,
}

impl Presenter<'_> {
    pub fn page(&self, page: &PageRow, slugs: &[SlugRow], type_fields: &TypeFields) -> Value {
        let seo = page.seo.as_ref().and_then(Value::as_object).cloned().unwrap_or_default();
        let mut translations = Map::new();
        let mut urls = Map::new();
        let mut previews = Map::new();
        for locale in &self.locales.writable {
            let slug = slugs.iter().find(|s| s.page_id == page.id && s.locale == *locale);
            translations.insert(locale.clone(), translation(page, &seo, locale, slug));
            let url = slug.map(|s| self.site.absolute(&self.site.url_path(&s.path, locale, &self.locales.default)));
            urls.insert(locale.clone(), url.map_or(Value::Null, Value::from));
            previews.insert(locale.clone(), Value::Null);
        }
        let fields = page.fields.as_ref().and_then(Value::as_object).cloned().unwrap_or_default();
        let fields = if fields.is_empty() { json!([]) } else { Value::Object(type_fields.present(&fields)) };
        json!({
            "id": page.id,
            "parent_id": page.parent_id,
            "type": page.page_type,
            "subtype": page.subtype,
            "child_type": if page.page_type == "category" { json!("article") } else { Value::Null },
            "status": page.status,
            "display_state": display_state(page, self.now),
            "published_at": iso(page.published_at),
            "unpublish_at": iso(page.unpublish_at),
            "is_indexable": page.is_indexable.unwrap_or(true),
            "image": page.image.as_ref().map_or(Value::Null, |i| numeric(&json!(i))),
            "og_image": seo.get("og_image").map_or(Value::Null, numeric),
            "translations": translations,
            "fields": fields,
            "url": urls,
            "preview_url": previews,
            "created_at": iso(page.created_at),
            "updated_at": iso(page.updated_at),
        })
    }
}

/// A media id as an integer; anything that is not a number is null.
fn numeric(value: &Value) -> Value {
    match media_id(value) {
        id @ Value::Number(_) => id,
        _ => Value::Null,
    }
}

fn translation(page: &PageRow, seo: &Map<String, Value>, locale: &str, slug: Option<&SlugRow>) -> Value {
    let mut out = Map::new();
    for key in translation_keys() {
        let value = match key {
            "slug" => slug.map_or(Value::Null, |s| json!(s.slug)),
            "body" => {
                let body = page.translations("body").get(locale).cloned().unwrap_or(Value::Null);
                blank_to_null(Some(&richtext::to_html(&body)))
            }
            "seo" => Value::Object(
                seo_keys()
                    .into_iter()
                    .map(|seo_key| {
                        let text = seo.get(seo_key).and_then(|m| m.get(locale)).and_then(Value::as_str);
                        (seo_key.to_string(), blank_to_null(text))
                    })
                    .collect(),
            ),
            column => blank_to_null(page.translations(column).get(locale).and_then(Value::as_str)),
        };
        out.insert(key.to_string(), value);
    }
    Value::Object(out)
}
