//! The fields a page takes through the API: the common ones every page has, then the
//! type's own under `fields.`. A port of PHP `CommonFields`, `TypeFields`, `PageFields` and
//! `ApiField`; the description and the checks read the same lists.

use serde_json::{Map, Value, json};
use tbtop_admin::dsl::{FieldBuilder, IntoNode, Rule, S};

use crate::forms::{FieldInfo, FieldType, info};
use crate::page_refs::Pages;
use crate::registry::Registries;
use crate::richtext;

/// One writable field as `GET /types/{type}/fields` describes it.
#[derive(Clone, Debug, PartialEq)]
pub struct ApiField {
    pub key: String,
    pub label: String,
    pub kind: &'static str,
    pub required: bool,
    pub translatable: bool,
    pub multiple: bool,
    /// A select's fixed options as `(value, label)`.
    pub options: Option<Vec<(String, String)>>,
    /// A repeater's row fields.
    pub children: Vec<ApiField>,
}

impl ApiField {
    pub fn describe(&self) -> Value {
        let mut out = Map::new();
        out.insert("key".into(), json!(self.key));
        out.insert("label".into(), json!(self.label));
        out.insert("kind".into(), json!(self.kind));
        out.insert("required".into(), json!(self.required));
        out.insert("translatable".into(), json!(self.translatable));
        if self.multiple {
            out.insert("multiple".into(), json!(true));
        }
        if let Some(options) = &self.options {
            let options: Vec<Value> =
                options.iter().map(|(value, label)| json!({ "value": value, "label": label })).collect();
            out.insert("options".into(), Value::Array(options));
        }
        if !self.children.is_empty() {
            out.insert("children".into(), self.children.iter().map(ApiField::describe).collect());
        }
        Value::Object(out)
    }
}

/// The body keys a write may carry; anything else at the top level is refused.
pub const CREATE_KEYS: [&str; 5] = ["parent_id", "translations", "image", "og_image", "fields"];
pub const UPDATE_KEYS: [&str; 4] = ["translations", "image", "og_image", "fields"];

/// The text a page is published with: a create needs it in the default locale, publish in
/// every active one.
pub const REQUIRED: &str = "name";

/// A common field: key, kind, label, translatable, max length. The SEO keys are `seo.*`
/// under the locale.
pub(crate) struct Common {
    pub key: &'static str,
    pub kind: &'static str,
    pub label: &'static str,
    pub translatable: bool,
    pub max: Option<usize>,
}

const fn common(
    key: &'static str,
    kind: &'static str,
    label: &'static str,
    translatable: bool,
    max: Option<usize>,
) -> Common {
    Common { key, kind, label, translatable, max }
}

pub(crate) const COMMON: [Common; 13] = [
    common("name", "text", "Name", true, Some(255)),
    common("slug", "text", "Slug", true, Some(120)),
    common("heading", "text", "Heading", true, Some(255)),
    common("summary", "textarea", "Summary", true, None),
    common("body", "richtext", "Content", true, None),
    common("seo.title", "text", "Meta title", true, Some(255)),
    common("seo.description", "textarea", "Meta description", true, None),
    common("seo.focus_keyword", "text", "Focus keyword", true, Some(255)),
    common("seo.og_title", "text", "OG title", true, Some(255)),
    common("seo.og_description", "textarea", "OG description", true, None),
    common("seo.canonical", "text", "Canonical URL override", true, Some(2048)),
    common("image", "media", "Image", false, None),
    common("og_image", "media", "OG image", false, None),
];

/// `name`, `slug`, …, `seo`: the keys under `translations.{locale}`.
pub fn translation_keys() -> Vec<&'static str> {
    let mut keys: Vec<&'static str> = Vec::new();
    for field in COMMON.iter().filter(|f| f.translatable) {
        let key = field.key.split('.').next().unwrap_or(field.key);
        if !keys.contains(&key) {
            keys.push(key);
        }
    }
    keys
}

/// `title`, `description`, …: the keys under `translations.{locale}.seo`.
pub fn seo_keys() -> Vec<&'static str> {
    COMMON.iter().filter_map(|f| f.key.strip_prefix("seo.")).collect()
}

/// A type's own fields as the API sees them: the supported kinds, in order.
#[derive(Clone, Debug, Default)]
pub struct TypeFields {
    fields: Vec<ApiField>,
}

const VALUE_KINDS: [&str; 7] = ["text", "textarea", "richtext", "tags", "select", "media", "repeater"];

impl TypeFields {
    /// The fields of page type `key`; empty for a type the registry does not know.
    pub fn of(registries: &Registries, key: &str) -> Self {
        let builders = registries.page_types.get(key).map(|t| t.page_type.fields(&S::new())).unwrap_or_default();
        Self { fields: builders.iter().filter_map(to_api).collect() }
    }

    pub fn all(&self) -> &[ApiField] {
        &self.fields
    }

    pub fn get(&self, key: &str) -> Option<&ApiField> {
        self.fields.iter().find(|f| f.key == key)
    }

    /// The stored `fields` with the input laid over them: a field the input does not name
    /// keeps its value, a translatable one keeps the locales the input does not name.
    pub fn overlay(&self, mut stored: Map<String, Value>, input: &Map<String, Value>) -> Map<String, Value> {
        for (key, value) in input {
            let Some(field) = self.get(key) else { continue };
            let next = match (field.translatable, value) {
                (true, Value::Object(locales)) => {
                    let mut merged = stored.get(key).and_then(Value::as_object).cloned().unwrap_or_default();
                    for (locale, v) in locales {
                        merged.insert(locale.clone(), to_storage(field, v));
                    }
                    Value::Object(merged)
                }
                _ => to_storage(field, value),
            };
            stored.insert(key.clone(), next);
        }
        stored
    }

    /// Stored values as the API gives them: richtext as HTML, media ids as integers.
    pub fn present(&self, stored: &Map<String, Value>) -> Map<String, Value> {
        let mut out = stored.clone();
        for (key, value) in out.iter_mut() {
            if let Some(field) = self.get(key) {
                *value = map_locales(field, value, to_wire);
            }
        }
        out
    }
}

fn map_locales(field: &ApiField, value: &Value, map: fn(&ApiField, &Value) -> Value) -> Value {
    match (field.translatable, value) {
        (true, Value::Object(locales)) => {
            Value::Object(locales.iter().map(|(locale, v)| (locale.clone(), map(field, v))).collect())
        }
        _ => map(field, value),
    }
}

fn to_api(field: &FieldBuilder) -> Option<ApiField> {
    let field_info: FieldInfo = info(field);
    let kind = if field_info.resolver == Pages::KIND {
        "ref"
    } else {
        VALUE_KINDS.iter().copied().find(|k| *k == field_info.kind)?
    };
    let children = if kind == "repeater" {
        // A row the API cannot fill whole is not offered at all.
        field_info.children.iter().map(to_api).collect::<Option<Vec<_>>>()?
    } else {
        Vec::new()
    };
    let node = field.clone().into_node();
    let required = node.options.get("required").and_then(Value::as_bool) == Some(true)
        || field.field_rules().iter().any(|r| matches!(r, Rule::Required));
    let options = if kind == "select" { select_options(node.options.get("options")) } else { None };
    Some(ApiField {
        key: field_info.name.clone(),
        label: field.label_text().unwrap_or(&field_info.name).to_string(),
        kind,
        required,
        translatable: field_info.translatable && field_info.children.is_empty(),
        multiple: field_info.multiple,
        options,
        children,
    })
}

fn select_options(options: Option<&Value>) -> Option<Vec<(String, String)>> {
    let list: Vec<(String, String)> = options?
        .as_array()?
        .iter()
        .filter_map(|o| {
            let value = match &o["value"] {
                Value::String(s) => s.clone(),
                Value::Null => return None,
                other => other.to_string(),
            };
            let label = o["label"].as_str().map_or_else(|| value.clone(), str::to_string);
            Some((value, label))
        })
        .collect();
    (!list.is_empty()).then_some(list)
}

fn to_storage(field: &ApiField, value: &Value) -> Value {
    match field.kind {
        "richtext" => match value.as_str().filter(|t| !t.trim().is_empty()) {
            Some(html) => richtext::from_html(html),
            None => Value::Null,
        },
        // Media ids are stored as strings, as the admin's picker leaves them.
        "media" if field.multiple => {
            Value::Array(value.as_array().into_iter().flatten().map(|id| json!(id_text(id))).collect())
        }
        "media" => match value {
            Value::Null => Value::Null,
            Value::String(s) if s.is_empty() => Value::Null,
            id => json!(id_text(id)),
        },
        "repeater" => rows(field, value, to_storage),
        _ => value.clone(),
    }
}

fn to_wire(field: &ApiField, value: &Value) -> Value {
    match field.kind {
        "richtext" if value.is_null() => Value::Null,
        "richtext" => json!(richtext::to_html(value)),
        "media" => match value {
            Value::Array(ids) => Value::Array(ids.iter().map(media_id).collect()),
            id => media_id(id),
        },
        "repeater" => rows(field, value, to_wire),
        _ => value.clone(),
    }
}

fn rows(field: &ApiField, value: &Value, map: fn(&ApiField, &Value) -> Value) -> Value {
    let Some(list) = value.as_array() else { return value.clone() };
    Value::Array(
        list.iter()
            .map(|row| {
                let Some(row) = row.as_object() else { return row.clone() };
                let mut out = row.clone();
                for child in &field.children {
                    if let Some(v) = row.get(&child.key) {
                        out.insert(child.key.clone(), map_locales(child, v, map));
                    }
                }
                Value::Object(out)
            })
            .collect(),
    )
}

fn id_text(id: &Value) -> String {
    id.as_str().map_or_else(|| id.to_string(), str::to_string)
}

/// A numeric id as an integer; anything else as stored.
pub(crate) fn media_id(value: &Value) -> Value {
    match value {
        Value::String(s) => s.trim().parse::<i64>().map_or_else(|_| value.clone(), Value::from),
        other => other.clone(),
    }
}

/// `GET /types/{type}/fields`: the common fields, then the type's under `fields.`.
pub fn describe(type_fields: &TypeFields) -> Value {
    let common = COMMON.iter().map(|f| {
        ApiField {
            key: f.key.into(),
            label: f.label.into(),
            kind: f.kind,
            required: f.key == REQUIRED,
            translatable: f.translatable,
            multiple: false,
            options: None,
            children: Vec::new(),
        }
        .describe()
    });
    let own = type_fields.all().iter().map(|f| {
        let mut described = f.describe();
        described["key"] = json!(format!("fields.{}", f.key));
        described
    });
    Value::Array(common.chain(own).collect())
}
