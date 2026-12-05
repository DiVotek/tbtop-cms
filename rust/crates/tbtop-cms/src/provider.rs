//! `CmsServiceProvider`: collects blocks, page types and layouts, binds the [`Site`] and
//! adds the cms migrations. The host routes its pages: `route.fallback(tbtop_cms::site::show)`
//! inside the group that runs its Inertia middleware.

use std::sync::Arc;

use laravel::container::Registrar;
use laravel::foundation::ServiceProvider;

use crate::registry::{Discover, Registries};
use crate::site::{Site, SiteConfig};
use crate::store::{ContentStore, SqlStore};

laravel::db::migrations!(fn migrations = "database/migrations");

pub struct CmsServiceProvider {
    site: Site,
}

impl CmsServiceProvider {
    /// Every `#[block]`, `#[page_type]` and `#[layout]` linked into the binary, on the
    /// application's database. Panics on a duplicate kind or key, as PHP throws on boot.
    pub fn new(config: SiteConfig) -> Self {
        Self::with_store(config, Arc::new(SqlStore), &Discover::All)
    }

    pub fn with_store(config: SiteConfig, store: Arc<dyn ContentStore>, discover: &Discover) -> Self {
        let registries = Registries::default();
        if let Err(e) = registries.discover(discover) {
            panic!("tbtop-cms: {e}");
        }
        Self { site: Site { registries: Arc::new(registries), store, config } }
    }

    /// The site the provider binds: hand it to the admin (`admin.cms(provider.site())`) or
    /// register more blocks on `site().registries` before the app runs.
    pub fn site(&self) -> &Site {
        &self.site
    }
}

impl ServiceProvider for CmsServiceProvider {
    fn register(&self, app: &mut Registrar) {
        app.migrations().add(migrations());
        app.commands().add::<crate::api::api_token>();
        app.commands().add::<crate::not_found::prune_not_found>();
        app.commands().add::<crate::health::doctor>();
        app.commands().add::<crate::install::install>();
        app.commands().add::<crate::access::create_admin>();
        app.commands().add::<crate::access::grant_admin>();
        app.commands().add::<crate::access::revoke_admin>();
        app.commands().add::<crate::install::system_pages>();
        let site = self.site.clone();
        app.singleton(move |_| {
            let site = site.clone();
            async move { Ok(site) }
        });
    }
}
