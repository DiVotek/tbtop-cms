//! The locales an API request may write (admin- or frontend-active, and the default) and the
//! ones publish needs a name in (frontend-active). A port of PHP `ApiLocales`.

use crate::store::LanguageRow;

#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct ApiLocales {
    pub default: String,
    pub writable: Vec<String>,
    pub active: Vec<String>,
}

impl ApiLocales {
    pub fn new(languages: &[LanguageRow]) -> Self {
        let default = languages.iter().find(|l| l.is_default).map(|l| l.locale.clone()).unwrap_or_default();
        let writable = languages
            .iter()
            .filter(|l| l.is_admin_active || l.is_frontend_active || l.locale == default)
            .map(|l| l.locale.clone())
            .collect();
        let active = languages.iter().filter(|l| l.is_frontend_active).map(|l| l.locale.clone()).collect();
        Self { default, writable, active }
    }
}
