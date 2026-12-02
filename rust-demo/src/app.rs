use laravel::foundation::ApplicationBuilder;
use laravel::prelude::*;
use tbtop_admin::prelude::TabletopServiceProvider;
use tbtop_cms::{CmsServiceProvider, SiteConfig};

/// The application: the cms and its admin panel, and the site's routes.
pub fn configure() -> ApplicationBuilder {
    Application::configure()
        .with_providers(|providers| {
            let cms = CmsServiceProvider::new(SiteConfig::default());
            providers.add(TabletopServiceProvider::new(crate::admin::panel(cms.site())));
            providers.add(cms);
        })
        .with_routing(|routing, _| {
            routing.web(crate::routes::web);
            routing.api(crate::routes::api);
        })
}
