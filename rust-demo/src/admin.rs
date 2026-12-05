//! The admin panel at `/admin`: the cms pages, with the cms bell and the media library.

use std::path::Path;
use std::sync::Arc;

use tbtop_admin::prelude::*;
use tbtop_admin::server::vite_manifest_tags;
use tbtop_admin::server::{Chrome, SqlMediaLibrary};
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
        .head_html(assets())
        .require_auth("/admin/login")
        .user_menu_items([UserMenuItem::new("Profile", "/admin/profile").icon("user")])
        .chrome(Header);
    // Sign-in is the host's (`users`, session guard); `.cms(site)` gates the panel to the
    // users the cms granted (`tbtop_user_profiles`).
    // The media library on `tbtop_media`, files on the `public` disk (served at `/storage`).
    TabletopAdmin::in_memory(config)
        .cms(site)
        .notifications(Arc::new(BellStore::new(site)))
        .media(Arc::new(SqlMediaLibrary::new()))
        .disk(Arc::new(StorageDisk::public()))
        .page(LoginPage::new())
        .page(crate::profile::page())
}

/// The header: the bell the cms notifications land in, and the user menu.
struct Header;

impl Chrome for Header {
    fn header(&self, s: &S) -> Option<Node> {
        Some(
            s.flex()
                .justify(Justify::End)
                .align(Align::Center)
                .schema([s.notifications(), s.user_menu(None)])
                .into_node(),
        )
    }
}

/// Script and style tags of the admin entry from the Vite manifest.
fn assets() -> String {
    let manifest = Path::new(env!("CARGO_MANIFEST_DIR")).join("public/build/.vite/manifest.json");
    vite_manifest_tags(&manifest, ENTRY, "/build/").unwrap_or_else(|e| {
        tracing::warn!(error = %e, "admin assets missing: run `npm run build`");
        String::new()
    })
}
