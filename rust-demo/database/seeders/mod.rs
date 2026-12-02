//! `laravel db:seed` fills the site from the PHP golden `landing` scenario, the same rows
//! the parity tests replay.

mod golden;

pub use golden::database;
