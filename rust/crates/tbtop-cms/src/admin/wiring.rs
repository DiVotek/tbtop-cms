//! What a cms field kind needs in an admin form: a link or pages field searches pages
//! through the form page's own `select-options/{field}` endpoint.

use tbtop_admin::prelude::*;

use crate::site::Site;
use crate::{forms, links, page_refs};

/// The editor context of one admin page.
pub(super) struct FieldWiring {
    site: Site,
    /// The page's URL: the base of its `select-options` endpoint.
    url: String,
    locales: Vec<String>,
    default: String,
}

impl FieldWiring {
    pub async fn new(site: &Site, url: String) -> Result<Self, AdminError> {
        let languages = site.store.languages().await.map_err(AdminError::internal)?;
        let default = languages.iter().find(|l| l.is_default).map_or("en", |l| l.locale.as_str()).to_string();
        let locales = languages.into_iter().map(|l| l.locale).collect();
        Ok(Self { site: site.clone(), url, locales, default })
    }

    /// `field` as the editor needs it; any other kind is returned as it is.
    pub fn wire(&self, field: FieldBuilder) -> FieldBuilder {
        match forms::info(&field).resolver.as_str() {
            links::KIND => links::editor_field(field, &self.site, &self.url, &self.locales, &self.default),
            page_refs::KIND => page_refs::editor_field(field, &self.site, &self.default),
            _ => field,
        }
    }
}
