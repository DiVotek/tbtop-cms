//! The checks a write body goes through, with Laravel's messages: the common fields
//! (`translations`, the images), the type's own under `fields`, the restricted HTML of a
//! richtext, and the keys the API does not take. A port of PHP `StorePageRequest`,
//! `UpdatePageRequest`, `CommonFields::rules`, `TypeFields::rules` and `RestrictedHtml`.

use indexmap::IndexMap;
use serde_json::{Map, Value, json};

use super::fields::{ApiField, COMMON, REQUIRED, TypeFields, seo_keys, translation_keys};
use super::locales::ApiLocales;
use crate::richtext::html::{self, Html};

/// Field errors by input path, in the order they were found.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Errors(pub IndexMap<String, Vec<String>>);

impl Errors {
    pub fn add(&mut self, key: impl Into<String>, message: impl Into<String>) {
        self.0.entry(key.into()).or_default().push(message.into());
    }

    pub fn is_empty(&self) -> bool {
        self.0.is_empty()
    }

    pub fn has(&self, key: &str) -> bool {
        self.0.contains_key(key)
    }

    /// Laravel's 422 body: the first message (and how many more), then every error.
    pub fn body(&self) -> Value {
        let mut messages = self.0.values().flatten();
        let first = messages.next().cloned().unwrap_or_default();
        let more = messages.count();
        let message = match more {
            0 => first,
            1 => format!("{first} (and 1 more error)"),
            n => format!("{first} (and {n} more errors)"),
        };
        json!({ "message": message, "errors": self.0 })
    }
}

/// `parent_id` → `parent id`, as Laravel names an attribute in a message.
fn attribute(key: &str) -> String {
    key.replace('_', " ")
}

pub(super) fn required(key: &str) -> String {
    format!("The {} field is required.", attribute(key))
}

pub(super) fn not_array(key: &str) -> String {
    format!("The {} field must be an array.", attribute(key))
}

pub(super) fn not_integer(key: &str) -> String {
    format!("The {} field must be an integer.", attribute(key))
}

pub(super) fn not_string(key: &str) -> String {
    format!("The {} field must be a string.", attribute(key))
}

pub(super) fn invalid_choice(key: &str) -> String {
    format!("The selected {} is invalid.", attribute(key))
}

/// Laravel's `required`: present and not null, a blank string or an empty list.
pub(super) fn is_missing(value: Option<&Value>) -> bool {
    match value {
        None | Some(Value::Null) => true,
        Some(Value::String(s)) => s.trim().is_empty(),
        Some(Value::Array(a)) => a.is_empty(),
        Some(Value::Object(o)) => o.is_empty(),
        _ => false,
    }
}

/// An integer, or a string of digits (the form a query string sends).
pub(super) fn as_integer(value: &Value) -> Option<i64> {
    match value {
        Value::Number(n) => n.as_i64().or_else(|| n.as_f64().filter(|f| f.fract() == 0.0).map(|f| f as i64)),
        Value::String(s) => s.trim().parse().ok(),
        _ => None,
    }
}

/// An object whose keys are all among `allowed` (Laravel's `array:a,b`); a list counts as an
/// array only when it is empty.
fn is_array_of(value: &Value, allowed: &[&str]) -> bool {
    match value {
        Value::Object(map) => map.keys().all(|k| allowed.contains(&k.as_str())),
        Value::Array(list) => list.is_empty(),
        _ => false,
    }
}

/// A body key the API does not write is a 422, not silently dropped.
pub(super) fn unknown_keys(input: &Map<String, Value>, accepted: &[&str], errors: &mut Errors) {
    for key in input.keys().filter(|k| !accepted.contains(&k.as_str())) {
        errors.add(key.clone(), format!("The API does not accept {key}."));
    }
}

/// What a page write is checked against.
pub(super) struct PageRules<'a> {
    pub locales: &'a ApiLocales,
    pub type_fields: &'a TypeFields,
    pub is_create: bool,
    /// A system page keeps its fixed path: a slug is refused.
    pub is_system: bool,
}

impl PageRules<'_> {
    pub fn check(&self, input: &Map<String, Value>, errors: &mut Errors) {
        self.translations(input, errors);
        for key in ["image", "og_image"] {
            if let Some(value) = input.get(key).filter(|v| !is_null(v))
                && as_integer(value).is_none()
            {
                errors.add(key, not_integer(key));
            }
        }
        self.type_fields(input, errors);
    }

    fn translations(&self, input: &Map<String, Value>, errors: &mut Errors) {
        let writable: Vec<&str> = self.locales.writable.iter().map(String::as_str).collect();
        let translations = input.get("translations");
        if self.is_create && is_missing(translations) {
            errors.add("translations", required("translations"));
        } else if translations.is_some_and(|t| !is_array_of(t, &writable)) {
            errors.add("translations", not_array("translations"));
        }
        let empty = Map::new();
        let translations = translations.and_then(Value::as_object).unwrap_or(&empty);
        let text_keys = translation_keys();
        let seo = seo_keys();
        for locale in &self.locales.writable {
            let base = format!("translations.{locale}");
            let texts = translations.get(locale);
            if texts.is_some_and(|t| !is_null(t) && !is_array_of(t, &text_keys)) {
                errors.add(base.clone(), not_array(&base));
            }
            let texts = texts.and_then(Value::as_object);
            if let Some(seo_value) = texts.and_then(|t| t.get("seo")).filter(|v| !is_null(v))
                && !is_array_of(seo_value, &seo)
            {
                errors.add(format!("{base}.seo"), not_array(&format!("{base}.seo")));
            }
            for field in COMMON.iter().filter(|f| f.translatable) {
                let key = format!("{base}.{}", field.key);
                let value = match field.key.split_once('.') {
                    Some((group, inner)) => texts.and_then(|t| t.get(group)).and_then(|g| g.get(inner)),
                    None => texts.and_then(|t| t.get(field.key)),
                };
                let is_default = *locale == self.locales.default;
                let must = field.key == REQUIRED
                    && ((self.is_create && is_default)
                        || (value.is_some() && (is_default || self.locales.active.contains(locale))));
                if must && is_missing(value) {
                    errors.add(key.clone(), required(&key));
                    continue;
                }
                let Some(value) = value.filter(|v| !is_null(v)) else { continue };
                let Some(text) = value.as_str() else {
                    errors.add(key.clone(), not_string(&key));
                    continue;
                };
                if let Some(max) = field.max.filter(|max| text.chars().count() > *max) {
                    errors.add(key.clone(), format!("The {key} field must not be greater than {max} characters."));
                }
                if field.key == "seo.canonical" && !is_web_url(text) {
                    errors.add(key.clone(), format!("The {key} field must be a valid URL."));
                }
                if field.kind == "richtext" {
                    for message in restricted_html(text) {
                        errors.add(key.clone(), message);
                    }
                }
                if field.key == "slug" && self.is_system && !text.trim().is_empty() {
                    errors.add(key.clone(), "A system page keeps its fixed address; its slug cannot be changed.");
                }
            }
        }
    }

    fn type_fields(&self, input: &Map<String, Value>, errors: &mut Errors) {
        let fields = input.get("fields");
        let known: Vec<&str> = self.type_fields.all().iter().map(|f| f.key.as_str()).collect();
        if let Some(value) = fields {
            let fits = match value {
                Value::Object(map) if known.is_empty() => map.is_empty(),
                other => is_array_of(other, &known),
            };
            if !fits {
                let message = if known.is_empty() && value.is_object() {
                    "The fields field must contain 0 items.".to_string()
                } else {
                    not_array("fields")
                };
                errors.add("fields", message);
            }
        }
        let empty = Map::new();
        let values = fields.and_then(Value::as_object).unwrap_or(&empty);
        for field in self.type_fields.all() {
            let key = format!("fields.{}", field.key);
            let value = values.get(&field.key);
            if field.required && (self.is_create || value.is_some()) && is_missing(value) {
                errors.add(key.clone(), required(&key));
                continue;
            }
            if let Some(value) = value {
                self.field_value(field, &key, value, errors);
            }
        }
    }

    fn field_value(&self, field: &ApiField, key: &str, value: &Value, errors: &mut Errors) {
        if !field.translatable {
            return shape(field, key, value, errors);
        }
        let content: Vec<&str> = self.locales.writable.iter().map(String::as_str).collect();
        if !is_array_of(value, &content) {
            return errors.add(key, not_array(key));
        }
        for (locale, v) in value.as_object().into_iter().flatten() {
            shape(field, &format!("{key}.{locale}"), v, errors);
        }
    }
}

fn is_null(value: &Value) -> bool {
    value.is_null() || value.as_str() == Some("")
}

/// The value's shape for its kind: strings, a select's options, media ids, the restricted
/// HTML of a richtext, a repeater's rows.
fn shape(field: &ApiField, key: &str, value: &Value, errors: &mut Errors) {
    if value.is_null() {
        return;
    }
    let in_options = |v: &Value| {
        field.options.as_ref().is_none_or(|options| {
            let text = v.as_str().map_or_else(|| v.to_string(), str::to_string);
            options.iter().any(|(option, _)| *option == text)
        })
    };
    let each = |errors: &mut Errors, check: &dyn Fn(&Value) -> Option<String>| match value.as_array() {
        None => errors.add(key, not_array(key)),
        Some(list) => {
            for (i, item) in list.iter().enumerate() {
                if let Some(message) = check(item) {
                    errors.add(format!("{key}.{i}"), message);
                }
            }
        }
    };
    match field.kind {
        "text" | "textarea" if !value.is_string() => errors.add(key, not_string(key)),
        "richtext" => match value.as_str() {
            None => errors.add(key, not_string(key)),
            Some(text) => {
                for message in restricted_html(text) {
                    errors.add(key, message);
                }
            }
        },
        "tags" => each(errors, &|item| (!item.is_string()).then(|| not_string(key))),
        "select" if field.multiple => each(errors, &|item| (!in_options(item)).then(|| invalid_choice(key))),
        "select" if !in_options(value) => errors.add(key, invalid_choice(key)),
        "media" if field.multiple => each(errors, &|item| as_integer(item).is_none().then(|| not_integer(key))),
        "media" if as_integer(value).is_none() => errors.add(key, not_integer(key)),
        "repeater" => match value.as_array() {
            None => errors.add(key, not_array(key)),
            Some(rows) => {
                let names: Vec<&str> = field.children.iter().map(|c| c.key.as_str()).collect();
                for (i, row) in rows.iter().enumerate() {
                    let row_key = format!("{key}.{i}");
                    if !is_array_of(row, &names) {
                        errors.add(row_key.clone(), not_array(&row_key));
                        continue;
                    }
                    for child in &field.children {
                        if let Some(v) = row.get(&child.key) {
                            shape(child, &format!("{row_key}.{}", child.key), v, errors);
                        }
                    }
                }
            }
        },
        _ => {}
    }
}

/// Laravel's `url:http,https`.
fn is_web_url(text: &str) -> bool {
    let Some((scheme, rest)) = text.split_once("://") else { return false };
    let host = rest.split(['/', '?', '#']).next().unwrap_or("");
    matches!(scheme.to_ascii_lowercase().as_str(), "http" | "https")
        && !host.is_empty()
        && !text.chars().any(char::is_whitespace)
}

/// The tags a richtext value sent to the API may use.
pub const HTML_TAGS: [&str; 11] = ["p", "h2", "h3", "h4", "ul", "ol", "li", "strong", "em", "a", "blockquote"];

/// What is wrong with a richtext value: tags outside [`HTML_TAGS`], any attribute but a
/// link's `href`, a link off the allowed schemes, head elements. Refused rather than dropped,
/// so the caller learns its markup would not survive.
pub fn restricted_html(text: &str) -> Vec<String> {
    if text.trim().is_empty() {
        return Vec::new();
    }
    let fragment = html::parse(text);
    if fragment.has_head {
        return vec!["The HTML must be body content only: no title, meta, style or other head elements.".into()];
    }
    let (mut tags, mut attributes, mut links) = (Vec::new(), Vec::new(), Vec::new());
    walk(&fragment.body, &mut |tag, attrs| {
        if !HTML_TAGS.contains(&tag) && !tags.contains(&tag.to_string()) {
            tags.push(tag.to_string());
        }
        for (name, _) in attrs {
            let named = format!("{tag}[{name}]");
            if (tag != "a" || name != "href") && !attributes.contains(&named) {
                attributes.push(named);
            }
        }
        if tag == "a" {
            let href = attrs.iter().find(|(n, _)| n == "href").map(|(_, v)| v.clone()).unwrap_or_default();
            if !is_allowed_href(&href) && !links.contains(&href) {
                links.push(href);
            }
        }
    });
    let mut out = Vec::new();
    if !tags.is_empty() {
        out.push(format!("The HTML may use only {}; found: {}.", HTML_TAGS.join(", "), tags.join(", ")));
    }
    if !attributes.is_empty() {
        out.push(format!("The HTML may carry no attributes but a link's href; found: {}.", attributes.join(", ")));
    }
    if !links.is_empty() {
        out.push(format!(
            "A link may point only to an http, https, mailto or tel URL or a path on the site; found: {}.",
            links.join(", ")
        ));
    }
    out
}

/// Called with each element's tag and attributes, in document order.
type Visit<'a> = dyn FnMut(&str, &[(String, String)]) + 'a;

fn walk(nodes: &[Html], visit: &mut Visit<'_>) {
    for node in nodes {
        if let Html::Element { tag, attrs, children } = node {
            visit(tag, attrs);
            walk(children, visit);
        }
    }
}

/// The renderer's scheme check plus no protocol-relative URL (`//host`, `/\host`).
fn is_allowed_href(href: &str) -> bool {
    let normalized: String = href.chars().filter(|c| !matches!(c, '\t' | '\r' | '\n')).collect();
    let normalized = normalized.trim_matches(|c: char| c <= ' ');
    if normalized.starts_with("//") || normalized.starts_with("/\\") || normalized.starts_with('\\') {
        return false;
    }
    crate::richtext::is_safe_url(href)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn refuses_markup_outside_the_body_set() {
        assert!(restricted_html("<p>Fine <a href=\"https://x.test\">link</a></p>").is_empty());
        assert_eq!(
            restricted_html("<div class=\"x\"><a href=\"javascript:alert(1)\">x</a><a href=\"//evil\">y</a></div>"),
            [
                "The HTML may use only p, h2, h3, h4, ul, ol, li, strong, em, a, blockquote; found: div.",
                "The HTML may carry no attributes but a link's href; found: div[class].",
                "A link may point only to an http, https, mailto or tel URL or a path on the site; found: javascript:alert(1), //evil.",
            ]
        );
        assert_eq!(restricted_html("<style>p{}</style><p>x</p>").len(), 1);
    }

    #[test]
    fn the_422_body_counts_the_other_errors() {
        let mut errors = Errors::default();
        errors.add("parent_id", required("parent_id"));
        errors.add("translations", required("translations"));
        assert_eq!(errors.body()["message"], "The parent id field is required. (and 1 more error)");
    }
}
