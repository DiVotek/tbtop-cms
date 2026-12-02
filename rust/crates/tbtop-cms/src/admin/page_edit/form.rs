//! The page's own fields: General and SEO tabs, type fields renamed `field_{name}`.
//! A port of the spike-sized part of PHP `PageForm` and `PageEditTypeFields`.

use serde_json::{Map, Value, json};
use tbtop_admin::prelude::*;

use super::blocks;
use crate::media::media_id;
use crate::page_types::AnyPageType;
use crate::registry::Registries;
use crate::store::{PageChanges, PageRow};

const TYPE_PREFIX: &str = "field_";

pub(super) fn general(s: &S, page_type: Option<&dyn AnyPageType>) -> TabPanel {
    let type_fields: Vec<FieldBuilder> = page_type
        .map(|t| t.fields(s))
        .unwrap_or_default()
        .into_iter()
        .map(|field| {
            let name = format!("{TYPE_PREFIX}{}", field.name());
            field.renamed(name)
        })
        .collect();
    s.tab("general", "General").schema((
        s.text("name").label("Name").translatable().required(),
        s.text("heading").label("Heading").translatable(),
        s.textarea("summary").label("Summary").translatable(),
        s.select("status")
            .label("Status")
            .options([FieldOption::new("draft", "Draft"), FieldOption::new("published", "Published")])
            .required(),
        s.media("image").label("Image").accept("image/*"),
        s.stack(type_fields),
    ))
}

pub(super) fn seo(s: &S) -> TabPanel {
    s.tab("seo", "SEO").schema((
        s.text("title").label("SEO title").translatable(),
        s.textarea("seo_description").label("Meta description").translatable(),
        s.media("og_image").label("Social image").accept("image/*"),
    ))
}

/// The form's starting values.
pub(super) fn record(
    page: &PageRow,
    page_type: Option<&dyn AnyPageType>,
    registries: &Registries,
) -> Map<String, Value> {
    let mut record = Map::new();
    for column in ["name", "title", "heading", "summary"] {
        record.insert(column.into(), Value::Object(page.translations(column)));
    }
    record.insert("status".into(), json!(page.status));
    record.insert(
        "seo_description".into(),
        page.seo.as_ref().and_then(|s| s.get("description")).cloned().unwrap_or(json!({})),
    );
    record.insert("image".into(), json!(page.image.as_deref().and_then(|id| media_id(&json!(id)))));
    let og_image = page.seo.as_ref().and_then(|s| s.get("og_image")).and_then(media_id);
    record.insert("og_image".into(), json!(og_image));
    let stored = page.fields.as_ref().and_then(Value::as_object);
    for field in page_type.map(|t| t.fields(&S::new())).unwrap_or_default() {
        let value = stored.and_then(|f| f.get(field.name())).cloned().unwrap_or(Value::Null);
        record.insert(format!("{TYPE_PREFIX}{}", field.name()), value);
    }
    record.extend(blocks::record(&blocks::rows(page.content.as_ref()), registries));
    record
}

/// The submitted form as the row's new values; `content` is the edited block list.
pub(super) fn changes(form: &Map<String, Value>, page: &PageRow, content: Vec<Value>) -> PageChanges {
    let take = |key: &str| form.get(key).cloned().unwrap_or(json!({}));
    let mut seo = page.seo.as_ref().and_then(Value::as_object).cloned().unwrap_or_default();
    seo.insert("description".into(), take("seo_description"));
    let picked = |key: &str| form.get(key).and_then(media_id).map(|id| id.to_string());
    seo.insert("og_image".into(), json!(picked("og_image").unwrap_or_default()));
    let mut fields = page.fields.as_ref().and_then(Value::as_object).cloned().unwrap_or_default();
    for (key, value) in form {
        if let Some(name) = key.strip_prefix(TYPE_PREFIX) {
            fields.insert(name.to_string(), value.clone());
        }
    }
    PageChanges {
        name: take("name"),
        title: take("title"),
        heading: take("heading"),
        summary: take("summary"),
        status: form.get("status").and_then(Value::as_str).unwrap_or(&page.status).to_string(),
        fields: Value::Object(fields),
        seo: Value::Object(seo),
        content: Value::Array(content),
        image: picked("image"),
    }
}
