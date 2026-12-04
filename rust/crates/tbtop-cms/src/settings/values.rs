//! Reading and writing settings as decoded JSON, and a group's values.

use std::collections::HashMap;

use serde_json::{Map, Value};
use tbtop_admin::dsl::S;

use super::SettingsGroup;
use crate::blocks::ResolveContext;
use crate::forms;
use crate::site::{Site, SiteError};

/// Every stored setting, JSON-decoded; a value that fails to decode is left out.
pub type SettingsMap = HashMap<String, Value>;

/// A secret setting (a bot token, a password), decrypted with the app key; `None` when unset
/// or unreadable. Secrets are stored as [`seal_secret`] wrote them, never in plain text.
pub fn secret(settings: &SettingsMap, key: &str) -> Option<String> {
    let stored = settings.get(key)?.as_str().filter(|s| !s.is_empty())?;
    match laravel::crypt::decrypt_string(stored) {
        Ok(value) => Some(value),
        Err(e) => {
            tracing::warn!(key, error = %e, "settings.secret_unreadable");
            None
        }
    }
}

/// `value` encrypted with the app key, for storing a secret setting.
pub fn seal_secret(value: &str) -> laravel::Result<String> {
    laravel::crypt::encrypt_string(value)
}

impl Site {
    pub async fn settings_map(&self) -> Result<SettingsMap, SiteError> {
        let mut out = SettingsMap::new();
        for (key, raw) in self.store.settings().await? {
            match raw.as_deref().map_or(Ok(Value::Null), serde_json::from_str) {
                Ok(value) => {
                    out.insert(key, value);
                }
                Err(e) => tracing::warn!(key, error = %e, "settings.decode_failed"),
            }
        }
        Ok(out)
    }

    /// Stores each `(key, value)` JSON-encoded.
    pub async fn save_settings(&self, values: impl IntoIterator<Item = (String, Value)>) -> Result<(), SiteError> {
        let encoded: Vec<(String, String)> = values.into_iter().map(|(k, v)| (k, v.to_string())).collect();
        Ok(self.store.save_settings(&encoded).await?)
    }

    /// The group's stored values by field; a never-saved field is absent.
    pub async fn group_record(&self, key: &str, group: &dyn SettingsGroup) -> Result<Map<String, Value>, SiteError> {
        let stored = self.settings_map().await?;
        let mut record = Map::new();
        for info in group.fields(&S::new()).iter().map(forms::info) {
            if let Some(value) = stored.get(&format!("{key}.{}", info.name)) {
                record.insert(info.name, value.clone());
            }
        }
        Ok(record)
    }

    /// Stores the group's fields found in `form`; other keys are ignored.
    pub async fn save_group(
        &self,
        key: &str,
        group: &dyn SettingsGroup,
        form: &Map<String, Value>,
    ) -> Result<(), SiteError> {
        let values = group
            .fields(&S::new())
            .iter()
            .map(forms::info)
            .filter_map(|info| form.get(&info.name).map(|v| (format!("{key}.{}", info.name), v.clone())))
            .collect::<Vec<_>>();
        self.save_settings(values).await
    }

    /// Every public group resolved for the request's locale, by key.
    pub(crate) async fn public_groups(&self, ctx: &ResolveContext) -> Result<Map<String, Value>, SiteError> {
        let stored = self.settings_map().await?;
        let groups = &self.registries.settings_groups;
        let mut out = Map::new();
        for key in groups.keys() {
            let Some(group) = groups.get(&key).filter(|g| g.is_public()) else { continue };
            let fields = group.fields(&S::new());
            let mut values = Map::new();
            for info in fields.iter().map(forms::info) {
                let stored = stored.get(&format!("{key}.{}", info.name)).cloned();
                values.insert(info.name, stored.or(info.default).unwrap_or(Value::Null));
            }
            let input = ctx.locales.flatten(&values, Some(&forms::translatable_paths(&fields)));
            out.insert(key, Value::Object(forms::resolve(&fields, &input, ctx).await));
        }
        Ok(out)
    }
}
