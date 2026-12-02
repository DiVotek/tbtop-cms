use laravel::inertia;
use laravel::routing::Router;

use crate::http::middleware::HandleInertiaRequests;

/// The site's routes. They, not the whole `web` group, run `HandleInertiaRequests`: the
/// admin panel renders through its own Inertia middleware, and two would fight over the
/// asset version. Every path no other route takes is a cms page.
pub fn web(route: &mut Router) {
    route.middleware(inertia::middleware(HandleInertiaRequests)).group(|route| {
        route.fallback(tbtop_cms::site::show);
    });
}
