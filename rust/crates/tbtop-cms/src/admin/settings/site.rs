//! `/admin/cms/site-settings`: the site name, logo and favicon. A port of PHP
//! `SiteSettingsPage` without the contacts tab (collections).

use crate::admin::{tr, ui_locale};
use serde_json::Map;
use tbtop_admin::prelude::*;

use super::NAV_GROUP;
use super::form::{SettingsForm, keyed};
use crate::site::Site;

pub struct SiteSettingsPage {
    pub(in crate::admin) site: Site,
}

#[async_trait]
impl Page for SiteSettingsPage {
    fn path(&self) -> &str {
        "cms/site-settings"
    }

    fn title(&self) -> &str {
        "Site"
    }

    fn nav_group(&self) -> Option<&str> {
        Some(NAV_GROUP)
    }

    fn icon(&self) -> Option<&str> {
        Some("settings")
    }

    fn nav_sort(&self) -> i32 {
        20
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let ui = ui_locale(s);
        let form = SettingsForm {
            site: self.site.clone(),
            map: keyed(&[("site_name", "site.name"), ("site_logo", "site.logo"), ("site_favicon", "site.favicon")]),
            defaults: Map::new(),
            secrets: Vec::new(),
        };
        let fields = s.stack((
            s.text("site_name").label(tr(ui, "settings.site.fields.site_name")).required().rule(Rule::max(255)),
            s.media("site_logo").label(tr(ui, "settings.site.fields.logo")).accept(["image/*"]),
            s.media("site_favicon").label(tr(ui, "settings.site.fields.favicon")).accept(["image/*"]),
        ));
        form.page(s, "siteSettings", fields).await
    }
}
