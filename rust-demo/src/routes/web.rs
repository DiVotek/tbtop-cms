use laravel::http::middleware::Throttle;
use laravel::inertia;
use laravel::routing::Router;

use crate::http::middleware::HandleInertiaRequests;

/// The site's routes. They, not the whole `web` group, run `HandleInertiaRequests`: the
/// admin panel renders through its own Inertia middleware, and two would fight over the
/// asset version. A form block posts to the cms submit route (10 a minute per visitor, as
/// PHP's `tbtop-cms.forms.throttle`); every path no other route takes is a cms page.
pub fn web(route: &mut Router) {
    route.middleware(inertia::middleware(HandleInertiaRequests)).group(|route| {
        route
            .post("/_cms/forms/{locale}/{page}/{block}", tbtop_cms::submissions::submit)
            .middleware(Throttle::per_minute(10));
        route.fallback(tbtop_cms::site::show);
    });
}
