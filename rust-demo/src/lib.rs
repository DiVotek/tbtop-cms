//! A Laravel for Rust application on tbtop-cms: the site at `/`, its admin at `/admin`.

mod admin;
mod app;
pub mod cms;
pub mod http;
mod routes;
pub mod testing;

#[path = "../database/seeders/mod.rs"]
pub mod seeders;

pub use app::configure;
