use laravel::foundation::ApplicationBuilder;
use laravel::model;
use laravel::prelude::*;
use tbtop_admin::prelude::{AuthUser, TabletopServiceProvider};
use tbtop_cms::{CmsServiceProvider, SiteConfig};

use crate::models::User;

laravel::db::migrations!(fn migrations = "database/migrations");

/// The application: the host's users and session guard, the cms and its admin panel, and
/// the site's routes.
pub fn configure() -> ApplicationBuilder {
    Application::configure()
        .with_migrations(migrations())
        .with_auth(|auth, _| {
            auth.session::<model::Users<User>>();
        })
        .with_providers(|providers| {
            let cms = CmsServiceProvider::new(SiteConfig::default());
            let panel = crate::admin::panel(cms.site());
            providers.add(
                TabletopServiceProvider::new(panel)
                    .auth(|user: &User| AuthUser::new(user.id.to_string(), &user.name, &user.email)),
            );
            providers.add(cms);
        })
        .with_routing(|routing, _| {
            routing.web(crate::routes::web);
            routing.api(crate::routes::api);
        })
}
