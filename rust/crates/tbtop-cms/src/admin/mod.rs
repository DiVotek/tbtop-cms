//! The cms admin on tbtop-admin: pages and their editor, collections, redirects, the 404 log,
//! layouts, shared blocks, form submissions, site and SEO settings, and a page per host
//! settings group, plus the `collection` field's picker at `POST {panel}/entry-search`
//! behind the panel's sign-in.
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
mod entry_search;
mod layouts;
mod layouts_index;
mod not_found;
mod page_edit;
mod pages_index;
mod redirects;
mod settings;
mod shared_blocks;
mod submissions;

use tbtop_admin::prelude::TabletopAdmin;

use crate::site::Site;

pub use collections::{CollectionEntryPage, CollectionsPage};
pub use driver::PAGES_SOURCE;
pub use editor::EditorContext;
pub use layouts::{LayoutAreaEditPage, LayoutEditPage};
pub use layouts_index::LayoutsPage;
pub use not_found::{NOT_FOUND_SOURCE, NotFoundLogPage};
pub use page_edit::PageEditPage;
pub use pages_index::PagesIndexPage;
pub use redirects::{REDIRECTS_SOURCE, RedirectsPage};
pub use settings::{NotificationSettingsPage, SeoSettingsPage, SettingsGroupPage, SiteSettingsPage};
pub use shared_blocks::{SharedBlockEditPage, SharedBlocksPage};
pub use submissions::{SUBMISSIONS_SOURCE, SubmissionPage, SubmissionsPage};

/// Adds the cms pages to a panel.
pub trait CmsAdmin {
    /// Pages and their editor, collections, redirects, form submissions, notification and
    /// site settings, and the panel routes they call. The pages link to the admin under the
    /// panel's own prefix.
    fn cms(self, site: &Site) -> Self;
}

impl CmsAdmin for TabletopAdmin {
    fn cms(self, site: &Site) -> Self {
        install(self, site)
    }
}

fn install(admin: TabletopAdmin, site: &Site) -> TabletopAdmin {
    let mut site = site.clone();
    site.config.admin_path = admin.prefix().to_string();
    let site = &site;
    let search = site.clone();
    let mut admin = admin
        .routes(move |route| {
            let site = search.clone();
            route.post("/entry-search", move |request| entry_search::entry_search(site.clone(), request));
        })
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
