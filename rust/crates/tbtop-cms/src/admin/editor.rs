//! What a field type's editor hook can read: the site, the editor's URL and the locales.

use tbtop_admin::dsl::FieldBuilder;

use crate::forms;
use crate::site::Site;

/// The page editor a field is shown in. See `FieldType::editor`.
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
    /// `field` as its field type shows it in the editor; as is for a built-in kind.
    pub async fn field(&self, field: FieldBuilder) -> FieldBuilder {
        let key = forms::info(&field).resolver;
        match self.site.registries.fields.get(&key) {
            Some(field_type) => field_type.editor(field, self).await,
            None => field,
        }
    }
}
