//! A settings form: fields mapped to store keys, a record from the stored values (or the
//! defaults a never-saved key shows), and a save that writes the submitted ones. A port of
//! PHP `SettingsPageBase` + `SettingsForm` (no audit).

use crate::admin::{tr, ui_locale};
use serde_json::{Map, Value};
use tbtop_admin::prelude::*;

use crate::site::Site;

pub(super) struct SettingsForm {
    pub site: Site,
    /// `(field name, store key)`.
    pub map: Vec<(String, String)>,
    /// What a field shows until its key is saved: the reader's own fallback.
    pub defaults: Map<String, Value>,
    /// Fields whose keys hold a secret: shown empty, stored encrypted, kept when left empty.
    pub secrets: Vec<String>,
}

impl SettingsForm {
    /// The page: `fields`, then a Save button, in a form named `name`.
    pub async fn page(self, s: &S, name: &str, fields: Node) -> Result<Node, AdminError> {
        let ui = ui_locale(s);
        let record = self.record().await?;
        let save =
            s.action("save").label(tr(ui, "settings.common.save")).color(Color::Primary).keybinding("mod+s").submit();
        let form = s.form(name, (fields, s.actions_row([save]))).record(record).on_submit(move |ctx: FormSubmitCtx| {
            let (site, map, secrets) = (self.site.clone(), self.map.clone(), self.secrets.clone());
            async move {
                let mut values = Vec::new();
                for (field, key) in &map {
                    let Some(value) = ctx.data.get(field) else { continue };
                    if !secrets.contains(field) {
                        values.push((key.clone(), value.clone()));
                        continue;
                    }
                    let Some(text) = value.as_str().filter(|t| !t.trim().is_empty()) else { continue };
                    values.push((key.clone(), Value::from(crate::settings::seal_secret(text.trim())?)));
                }
                site.save_settings(values).await.map_err(AdminError::internal)?;
                Ok(Effects::new().notify(tr(ui, "settings.rust.settings_saved")))
            }
        });
        Ok(s.stack((form,)))
    }

    async fn record(&self) -> Result<Map<String, Value>, AdminError> {
        let stored = self.site.settings_map().await.map_err(AdminError::internal)?;
        let mut record = Map::new();
        for (field, key) in self.map.iter().filter(|(field, _)| !self.secrets.contains(field)) {
            // Absent, a field shows its own `->default()`.
            if let Some(value) = stored.get(key).or_else(|| self.defaults.get(field)) {
                record.insert(field.clone(), value.clone());
            }
        }
        Ok(record)
    }
}

/// `seo_robots_extra` → `seo.robots_extra`, for fields named after their key.
pub(super) fn keyed(pairs: &[(&str, &str)]) -> Vec<(String, String)> {
    pairs.iter().map(|(field, key)| ((*field).to_string(), (*key).to_string())).collect()
}
