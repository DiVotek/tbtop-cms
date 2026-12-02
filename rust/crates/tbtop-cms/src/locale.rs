//! Locale maps (`{"en": "..", "uk": ".."}`) flattened to one locale, with the default
//! locale as fallback. A port of PHP `LocaleFlattener` and `BlankValue`.

use serde_json::{Map, Value};

/// A value an editor left empty: null, whitespace, `[]`/`{}`, or an empty richtext document.
pub fn is_blank(value: &Value) -> bool {
    match value {
        Value::Null => true,
        Value::String(s) => s.trim().is_empty(),
        Value::Array(a) => a.is_empty(),
        Value::Object(o) => o.is_empty() || is_blank_document(o),
        _ => false,
    }
}

fn is_blank_document(doc: &Map<String, Value>) -> bool {
    let Some(children) = doc.get("root").and_then(|r| r.get("children")).and_then(Value::as_array) else {
        return false;
    };
    children.iter().all(|p| {
        p.get("type").and_then(Value::as_str) == Some("paragraph")
            && p.get("children").and_then(Value::as_array).is_none_or(|inl| inl.iter().all(is_blank_inline))
    })
}

fn is_blank_inline(inline: &Value) -> bool {
    match inline.get("type").and_then(Value::as_str) {
        Some("linebreak") => true,
        Some("text") => {
            inline.get("text").map(scalar_text).is_none_or(|t| t.chars().all(|c| c.is_whitespace() || c == '\u{a0}'))
        }
        _ => false,
    }
}

fn scalar_text(v: &Value) -> String {
    match v {
        Value::String(s) => s.clone(),
        Value::Null => String::new(),
        other => other.to_string(),
    }
}

/// The locale being rendered, its fallback and every configured locale.
#[derive(Clone, Debug)]
pub struct Locales {
    pub locale: String,
    pub fallback: String,
    pub all: Vec<String>,
}

impl Locales {
    /// The value in `locale`, else in `fallback`, skipping blanks; else whatever is stored.
    pub fn pick<'a>(&self, map: &'a Map<String, Value>) -> Option<&'a Value> {
        for candidate in [&self.locale, &self.fallback] {
            if let Some(v) = map.get(candidate.as_str())
                && !is_blank(v)
            {
                return Some(v);
            }
        }
        let present = |k: &str| map.get(k).filter(|v| !v.is_null());
        present(&self.locale).or_else(|| present(&self.fallback))
    }

    /// Flattens every locale map in `data`. `translatable` lists the dotted paths that are
    /// translatable; `None` treats every map keyed only by locales as one.
    pub fn flatten(&self, data: &Map<String, Value>, translatable: Option<&[String]>) -> Map<String, Value> {
        let all_translatable = translatable.is_none();
        match self.walk(&Value::Object(data.clone()), translatable, "", all_translatable) {
            Value::Object(o) => o,
            _ => Map::new(),
        }
    }

    fn walk(&self, data: &Value, paths: Option<&[String]>, path: &str, translatable: bool) -> Value {
        match data {
            Value::Array(items) if !items.is_empty() => {
                Value::Array(items.iter().map(|i| self.walk(i, paths, path, translatable)).collect())
            }
            Value::Object(map) if !map.is_empty() => {
                if self.is_locale_map(map, translatable) {
                    return self.pick(map).cloned().unwrap_or(Value::Null);
                }
                let mut out = Map::new();
                for (key, value) in map {
                    let child = if path.is_empty() { key.clone() } else { format!("{path}.{key}") };
                    let child_translatable = paths.is_some_and(|p| p.contains(&child));
                    out.insert(key.clone(), self.walk(value, paths, &child, child_translatable));
                }
                Value::Object(out)
            }
            other => other.clone(),
        }
    }

    fn is_locale_map(&self, map: &Map<String, Value>, translatable: bool) -> bool {
        if translatable && (map.contains_key(&self.locale) || map.contains_key(&self.fallback)) {
            return true;
        }
        map.keys().all(|k| self.all.iter().any(|l| l == k))
    }
}
