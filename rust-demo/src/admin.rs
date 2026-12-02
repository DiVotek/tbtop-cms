//! The admin panel at `/admin`: the cms pages and nothing else yet, with the cms bell.

use std::path::Path;
use std::sync::Arc;

use tbtop_admin::prelude::{PanelConfig, TabletopAdmin};
use tbtop_admin::server::vite_manifest_tags;
use tbtop_cms::Site;
use tbtop_cms::admin::CmsAdmin;
use tbtop_cms::notifications::BellStore;

/// The admin client's entry, built by `npm run build` with the site's.
const ENTRY: &str = "resources/js/admin.tsx";

pub fn panel(site: &Site) -> TabletopAdmin {
    let config = PanelConfig::new("admin", "/admin")
        .brand_name("tbtop cms")
        .locales(["en", "uk"])
        .content_locales(["en", "uk"])
        .head_html(assets());
    // No auth guard yet: the panel is open, as in the admin's own Rust demo.
    TabletopAdmin::in_memory(config).cms(site).notifications(Arc::new(BellStore::new(site)))
}

/// Script and style tags of the admin entry from the Vite manifest.
fn assets() -> String {
    let manifest = Path::new(env!("CARGO_MANIFEST_DIR")).join("public/build/.vite/manifest.json");
    vite_manifest_tags(&manifest, ENTRY, "/build/").unwrap_or_else(|e| {
        tracing::warn!(error = %e, "admin assets missing: run `npm run build`");
        String::new()
    })
}
