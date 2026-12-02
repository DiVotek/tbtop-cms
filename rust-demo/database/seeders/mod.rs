//! `laravel db:seed` fills the site from the PHP golden `landing` scenario, the same rows
//! the parity tests replay, and signs up the panel's admin (`users`).

mod golden;
mod users;

pub use golden::database;
pub use users::users;
