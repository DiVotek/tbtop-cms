//! `laravel db:seed` fills the site from the PHP golden `landing` scenario, the same rows
//! the parity tests replay, and signs up the panel's admin (`users`).

mod golden;
mod users;

pub use golden::database;
pub use users::users;

/// Refuses outside the local and testing environments.
fn local_only(why: &str) -> laravel::Result<()> {
    let env = &laravel::config().app.env;
    if env.is_local() || env.as_str() == "testing" {
        return Ok(());
    }
    Err(laravel::Error::msg(format!("{why}; refusing in `{}`", env.as_str())))
}
