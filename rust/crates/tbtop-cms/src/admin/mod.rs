//! The cms admin on tbtop-admin: pages and their editor, redirects, form submissions, site
//! and SEO settings, and a page per host settings group.
//!
//! ```ignore
//! let admin = TabletopAdmin::in_memory(PanelConfig::new("admin", "/admin")).cms(cms.site());
//! ```

mod driver;
mod editor;
mod page_edit;
mod pages_index;
mod redirects;
mod settings;
mod submissions;

use std::sync::Arc;

use tbtop_admin::prelude::{QueryDriver, TabletopAdmin};

use crate::site::Site;

pub use driver::{CmsDriver, PAGES_SOURCE};
pub use editor::EditorContext;
pub use page_edit::PageEditPage;
pub use pages_index::PagesIndexPage;
pub use redirects::{REDIRECTS_SOURCE, RedirectsPage};
pub use settings::{SeoSettingsPage, SettingsGroupPage, SiteSettingsPage};
pub use submissions::{SUBMISSIONS_SOURCE, SubmissionPage, SubmissionsPage};

/// Adds the cms pages to a panel.
pub trait CmsAdmin {
    /// The pages table and editor, on a [`CmsDriver`] with no host driver behind it.
    fn cms(self, site: &Site) -> Self;

    /// The same, with `host` answering the panel's other tables.
    fn cms_with_driver(self, site: &Site, host: Arc<dyn QueryDriver>) -> Self;
}

impl CmsAdmin for TabletopAdmin {
    fn cms(self, site: &Site) -> Self {
        install(self, site, None)
    }

    fn cms_with_driver(self, site: &Site, host: Arc<dyn QueryDriver>) -> Self {
        install(self, site, Some(host))
    }
}

fn install(admin: TabletopAdmin, site: &Site, host: Option<Arc<dyn QueryDriver>>) -> TabletopAdmin {
    let mut admin = admin
        .driver(Arc::new(CmsDriver::new(site, "en", host)))
        .page(PagesIndexPage)
        .page(PageEditPage { site: site.clone() })
        .page(RedirectsPage { site: site.clone() })
        .page(SubmissionsPage { site: site.clone() })
        .page(SubmissionPage { site: site.clone() })
        .page(SiteSettingsPage { site: site.clone() })
        .page(SeoSettingsPage { site: site.clone() });
    for (order, key) in site.registries.settings_groups.keys().into_iter().enumerate() {
        admin = admin.page(SettingsGroupPage::new(site, &key, order));
    }
    admin
}
