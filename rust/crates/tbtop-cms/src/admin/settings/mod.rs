//! Settings pages: the site's own (name), SEO, and one per host [`SettingsGroup`]. Each
//! edits `tbtop_settings` keys through a [`form::SettingsForm`].
//!
//! [`SettingsGroup`]: crate::settings::SettingsGroup

mod form;
mod group;
mod notifications;
mod seo;
mod site;

pub use group::SettingsGroupPage;
pub use notifications::NotificationSettingsPage;
pub use seo::SeoSettingsPage;
pub use site::SiteSettingsPage;

/// The admin nav group of every settings page.
const NAV_GROUP: &str = "Settings";

/// The URL of the panel page at `path`. A group page has no type of its own to name, so
/// the panel prefix comes from the site settings page's URL.
fn page_url(ctx: &tbtop_admin::prelude::RenderContext, path: &str) -> Result<String, tbtop_admin::prelude::AdminError> {
    use tbtop_admin::prelude::Page;
    let site = SiteSettingsPage::url(ctx, &[]).map_err(tbtop_admin::prelude::AdminError::internal)?;
    let prefix = site.strip_suffix("cms/site-settings").unwrap_or(&site);
    Ok(format!("{prefix}{path}"))
}
