use serde::de::DeserializeOwned;
use serde_json::{Map, Value};

use super::ResolveError;
use crate::forms::php_string;

/// A block's stored values, already flattened to the page's locale.
#[derive(Clone, Debug, Default)]
pub struct Input(Map<String, Value>);

impl Input {
    pub fn new(values: Map<String, Value>) -> Self {
        Self(values)
    }

    pub fn get(&self, key: &str) -> Option<&Value> {
        self.0.get(key)
    }

    /// A field as text, the way PHP casts it: `""` when missing or not a scalar.
    pub fn text(&self, key: &str) -> String {
        self.get(key).and_then(php_string).unwrap_or_default()
    }

    /// A list field's text items (a repeater of strings, a multiple select): each item as
    /// [`text`](Self::text) casts it, blanks dropped. Empty when missing or not a list.
    pub fn strings(&self, key: &str) -> Vec<String> {
        let Some(Value::Array(items)) = self.get(key) else { return Vec::new() };
        items.iter().filter_map(php_string).filter(|text| !text.trim().is_empty()).collect()
    }

    /// The values as your own `Deserialize` struct.
    pub fn parse<T: DeserializeOwned>(&self) -> Result<T, ResolveError> {
        Ok(serde_json::from_value(Value::Object(self.0.clone()))?)
    }

    pub fn as_map(&self) -> &Map<String, Value> {
        &self.0
    }
}
