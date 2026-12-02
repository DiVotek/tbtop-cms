//! The cms admin on tbtop-admin: the pages table and the page editor.
//!
//! ```ignore
//! let admin = TabletopAdmin::in_memory(PanelConfig::new("admin", "/admin")).cms(cms.site());
//! ```

mod driver;
mod editor;
mod page_edit;
mod pages_index;

use std::sync::Arc;

use tbtop_admin::prelude::{QueryDriver, TabletopAdmin};

use crate::site::Site;

pub use driver::{CmsDriver, PAGES_SOURCE};
pub use editor::EditorContext;
pub use page_edit::PageEditPage;
pub use pages_index::PagesIndexPage;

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
    admin.driver(Arc::new(CmsDriver::new("en", host))).page(PagesIndexPage).page(PageEditPage { site: site.clone() })
}
