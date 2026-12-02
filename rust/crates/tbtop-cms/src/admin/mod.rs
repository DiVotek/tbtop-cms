//! The cms admin on tbtop-admin: pages and their editor, collections, redirects, the 404 log, layouts,
//! shared blocks, form submissions, site and SEO settings, and a page per host settings group. The host mounts
//! the `collection` field's picker, [`entry_search`], at `POST {admin}/entry-search` in its
//! `web` routes.
//!
//! ```ignore
//! let admin = TabletopAdmin::new(PanelConfig::new("admin", "/admin"))
//!     .cms(&site)
//!     .notifications(Arc::new(BellStore::new(&site)));
//! ```
//!
//! The cms tables bring their own drivers, so the panel's driver stays the host's.

mod collections;
mod driver;
mod editor;
mod layouts;
mod not_found;
mod page_edit;
mod pages_index;
mod redirects;
mod settings;
mod shared_blocks;
mod submissions;

use tbtop_admin::prelude::TabletopAdmin;

use crate::site::Site;

pub use collections::{CollectionEntryPage, CollectionsPage, entry_search};
pub use driver::PAGES_SOURCE;
pub use editor::EditorContext;
pub use layouts::{LayoutAreaEditPage, LayoutEditPage, LayoutsPage};
pub use not_found::{NOT_FOUND_SOURCE, NotFoundLogPage};
pub use page_edit::PageEditPage;
pub use pages_index::PagesIndexPage;
pub use redirects::{REDIRECTS_SOURCE, RedirectsPage};
pub use settings::{NotificationSettingsPage, SeoSettingsPage, SettingsGroupPage, SiteSettingsPage};
pub use shared_blocks::{SharedBlockEditPage, SharedBlocksPage};
pub use submissions::{SUBMISSIONS_SOURCE, SubmissionPage, SubmissionsPage};

/// Adds the cms pages to a panel.
pub trait CmsAdmin {
    /// Pages and their editor, redirects, form submissions, notification and site settings.
    fn cms(self, site: &Site) -> Self;
}

impl CmsAdmin for TabletopAdmin {
    fn cms(self, site: &Site) -> Self {
        install(self, site)
    }
}

fn install(admin: TabletopAdmin, site: &Site) -> TabletopAdmin {
    let mut admin = admin
        .page(PagesIndexPage)
        .page(CollectionsPage { site: site.clone() })
        .page(CollectionEntryPage { site: site.clone() })
        .page(PageEditPage { site: site.clone() })
        .page(RedirectsPage { site: site.clone() })
        .page(NotFoundLogPage { site: site.clone() })
        .page(LayoutsPage { site: site.clone() })
        .page(LayoutEditPage { site: site.clone() })
        .page(LayoutAreaEditPage { site: site.clone() })
        .page(SharedBlocksPage { site: site.clone() })
        .page(SharedBlockEditPage { site: site.clone() })
        .page(SubmissionsPage { site: site.clone() })
        .page(SubmissionPage { site: site.clone() })
        .page(SiteSettingsPage { site: site.clone() })
        .page(SeoSettingsPage { site: site.clone() })
        .page(NotificationSettingsPage { site: site.clone() });
    for (order, key) in site.registries.settings_groups.keys().into_iter().enumerate() {
        admin = admin.page(SettingsGroupPage::new(site, &key, order));
    }
    admin
}
