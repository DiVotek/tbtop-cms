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

    /// The values as your own `Deserialize` struct.
    pub fn parse<T: DeserializeOwned>(&self) -> Result<T, ResolveError> {
        Ok(serde_json::from_value(Value::Object(self.0.clone()))?)
    }

    pub fn as_map(&self) -> &Map<String, Value> {
        &self.0
    }
}
