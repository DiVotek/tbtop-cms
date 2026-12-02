//! [`Payload`]: the Request of a form whose fields are not known at compile time.

use laravel::http::Request;
use laravel::validation::__private::{Decoded, Project, ProjectContext};
use laravel::validation::{InputValue, Rules, Validate, ValidatesRequest};
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};

/// The submitted fields as a map, for a form built from the block's data (a form builder,
/// fields read from the database by `formId`). It has no rules of its own: the block names
/// each field in [`FormBlock::rules`](super::FormBlock::rules), and only those fields are
/// kept. Anyone may submit.
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
#[serde(transparent)]
pub struct Payload(pub Map<String, Value>);

impl Payload {
    pub fn get(&self, key: &str) -> Option<&Value> {
        self.0.get(key)
    }

    pub fn as_map(&self) -> &Map<String, Value> {
        &self.0
    }

    /// Only the fields named in `names`.
    pub(super) fn keep(&mut self, names: &[String]) {
        self.0.retain(|key, _| names.contains(key));
    }
}

impl Project for Payload {
    fn project<'a>(&'a self, raw: Option<&'a InputValue>, path: &str, ctx: &ProjectContext) -> Decoded<'a> {
        self.0.project(raw, path, ctx)
    }
}

impl Validate for Payload {
    fn declared_rules() -> Rules {
        Rules::new()
    }
}

impl ValidatesRequest for Payload {
    async fn authorize(_: &Request) -> laravel::Result<bool> {
        Ok(true)
    }
}
