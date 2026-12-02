//! `/admin/cms/site-settings`: the site name. A port of PHP `SiteSettingsPage` without the
//! logo and favicon (media is not ported) and the contacts tab (collections).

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
        let form = SettingsForm {
            site: self.site.clone(),
            map: keyed(&[("site_name", "site.name")]),
            defaults: Map::new(),
            secrets: Vec::new(),
        };
        let fields = s.stack((s.text("site_name").label("Site name").required().rule(Rule::max(255)),));
        form.page(s, "siteSettings", fields).await
    }
}
