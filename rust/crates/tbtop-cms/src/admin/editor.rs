//! What a field type's editor hook can read: the site, the admin page's URL and the locales.

use tbtop_admin::dsl::FieldBuilder;
use tbtop_admin::prelude::AdminError;

use crate::forms;
use crate::site::Site;

/// The admin form a field is shown in (the page editor, a settings group). See
/// `FieldType::editor`.
#[derive(Clone)]
pub struct EditorContext {
    pub site: Site,
    /// The editor page's URL; the admin's own endpoints (`{url}/select-options/{field}`)
    /// hang off it.
    pub url: String,
    /// The site's locales, the default first or in stored order.
    pub locales: Vec<String>,
    pub default_locale: String,
}

impl EditorContext {
    /// The context of the admin page at `url`, with the site's locales.
    pub async fn new(site: &Site, url: String) -> Result<Self, AdminError> {
        let languages = site.store.languages().await.map_err(AdminError::internal)?;
        let default_locale = languages.iter().find(|l| l.is_default).map_or("en", |l| l.locale.as_str()).to_string();
        let locales = languages.into_iter().map(|l| l.locale).collect();
        Ok(Self { site: site.clone(), url, locales, default_locale })
    }

    /// `field` as its field type shows it in the editor; as is for a built-in kind.
    pub async fn field(&self, field: FieldBuilder) -> FieldBuilder {
        let key = forms::info(&field).resolver;
        match self.site.registries.fields.get(&key) {
            Some(field_type) => field_type.editor(field, self).await,
            None => field,
        }
    }
}
