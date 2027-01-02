use laravel::http::middleware::Throttle;
use laravel::routing::Router;

/// The cms pages API under `/api/cms/v1` (the `api` group adds `/api`), 60 calls a minute,
/// as PHP's `tbtop-cms.api.throttle`. Issue a token with `cms:api-token --parents=…`.
pub fn api(route: &mut Router) {
    route.any("/cms/v1/{*path}", tbtop_cms::api::handle).middleware(Throttle::per_minute(60));
}
