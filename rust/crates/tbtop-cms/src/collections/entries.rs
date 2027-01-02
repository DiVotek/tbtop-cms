//! Entries: the published ones as the site gets them, and the admin form's reads and writes.
//! A port of PHP `CollectionEntries` and `EntryForm`.

use std::sync::Arc;

use serde_json::{Map, Value, json};
use tbtop_admin::dsl::S;

use super::AnyCollection;
use crate::blocks::ResolveContext;
use crate::forms;
use crate::site::{Site, SiteError};
use crate::store::EntryRow;

/// The published entries of `collection`, each `{id, ...fields}` in the locale, in the
/// editor's order. An entry that fails to resolve is logged and left out.
pub(crate) async fn load(key: &str, collection: &dyn AnyCollection, ctx: &ResolveContext) -> Vec<Map<String, Value>> {
    let rows = match ctx.site.store.entries(key, false).await {
        Ok(rows) => rows,
        Err(e) => {
            tracing::warn!(collection = key, error = %e, "collection.load_failed");
            return Vec::new();
        }
    };
    let paths = forms::translatable_paths(&collection.fields(&S::new()));
    let mut out = Vec::with_capacity(rows.len());
    for row in rows {
        let input = ctx.locales.flatten(&row.data, Some(&paths));
        let mut entry = Map::new();
        entry.insert("id".into(), json!(row.id));
        entry.extend(collection.resolve(input, ctx).await);
        out.push(entry);
    }
    out
}

/// The entry form's values and its saves: the collection's own fields under their names,
/// plus `status` and `lock_version`.
pub struct EntryForm<'a> {
    pub site: &'a Site,
    pub key: &'a str,
    pub collection: Arc<dyn AnyCollection>,
}

impl EntryForm<'_> {
    /// The form's starting values for a stored entry.
    pub fn record(row: &EntryRow) -> Map<String, Value> {
        let mut record = row.data.clone();
        record.insert("status".into(), json!(row.status));
        record.insert("lock_version".into(), json!(row.lock_version));
        record
    }

    /// A new entry, last in the editor's order; returns its id.
    pub async fn create(&self, form: &Map<String, Value>, now: i64) -> Result<i64, SiteError> {
        let data = self.data(form, &Map::new());
        let row = EntryRow {
            collection: self.key.to_string(),
            title: self.title(&data).await?,
            data,
            status: status(form),
            ..EntryRow::default()
        };
        Ok(self.site.store.insert_entry(&row, now).await?)
    }

    /// Writes the form over `row`; `false` when another save came first (the form's
    /// `lock_version` is behind).
    pub async fn update(&self, row: &EntryRow, form: &Map<String, Value>, now: i64) -> Result<bool, SiteError> {
        let expected = form.get("lock_version").and_then(|v| v.as_i64().or_else(|| v.as_str()?.parse().ok()));
        if expected.is_some_and(|v| v != row.lock_version) {
            return Ok(false);
        }
        let data = self.data(form, &row.data);
        let title = self.title(&data).await?;
        let updated = EntryRow { data, title, status: status(form), ..row.clone() };
        Ok(self.site.store.update_entry(&updated, now).await?)
    }

    /// The collection's fields from the form; a field the form did not post keeps what is
    /// stored.
    fn data(&self, form: &Map<String, Value>, stored: &Map<String, Value>) -> Map<String, Value> {
        let mut data = Map::new();
        for field in self.collection.fields(&S::new()) {
            let name = field.name();
            if let Some(value) = form.get(name).or_else(|| stored.get(name)) {
                data.insert(name.to_string(), value.clone());
            }
        }
        data
    }

    /// The title field in the default locale (else any locale), for the list and pickers.
    async fn title(&self, data: &Map<String, Value>) -> Result<String, SiteError> {
        let Some(field) = self.collection.title_field() else { return Ok(String::new()) };
        let languages = self.site.store.languages().await?;
        let default = languages.iter().find(|l| l.is_default).map(|l| l.locale.as_str()).unwrap_or("en");
        let text = |v: &Value| forms::php_string(v).map(|s| s.trim().to_string()).filter(|s| !s.is_empty());
        let title = match data.get(&field) {
            Some(Value::Object(by_locale)) => {
                by_locale.get(default).and_then(text).or_else(|| by_locale.values().find_map(text))
            }
            Some(value) => text(value),
            None => None,
        };
        Ok(title.map(|t| t.chars().take(255).collect()).unwrap_or_default())
    }
}

fn status(form: &Map<String, Value>) -> String {
    match form.get("status").and_then(Value::as_str) {
        Some(EntryRow::PUBLISHED) => EntryRow::PUBLISHED.into(),
        _ => EntryRow::DRAFT.into(),
    }
}
