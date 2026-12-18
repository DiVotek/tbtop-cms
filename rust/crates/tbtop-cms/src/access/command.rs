//! `cms:admin:create / grant / revoke` on the host's users table (`SiteConfig.users_table`,
//! Laravel's `users` shape: integer `id`, `name`, `email`, `password`). A host on other keys
//! calls `Site::grant_admin` itself.

use laravel::console::{Console, command};
use laravel::container::Inject;
use laravel::db::{self, col};

use super::Revoked;
use crate::site::Site;

#[derive(db::FromRow)]
struct UserId {
    id: i64,
}

fn failed(error: impl std::fmt::Display) -> laravel::Error {
    laravel::Error::msg(error.to_string())
}

fn now() -> i64 {
    laravel::now().timestamp().as_second()
}

async fn find_user(cms: &Site, email: &str) -> laravel::Result<Option<String>> {
    let row: Option<UserId> =
        db::table(cms.config.users_table.as_str()).select(["id"]).filter(col("email").eq(email)).first().await?;
    Ok(row.map(|r| r.id.to_string()))
}

/// The same check as PHP's `FILTER_VALIDATE_EMAIL` in spirit: one `@`, a dotted domain.
fn is_email(email: &str) -> bool {
    crate::submissions::notify::is_email(email)
}

/// Create a CMS admin user, or give an existing user CMS admin access.
#[command("cms:admin:create")]
pub async fn create_admin(
    /// The user's email.
    email: String,
    /// The user's name (default: the email).
    #[arg(long)]
    name: Option<String>,
    /// The password (default: a generated one, printed once).
    #[arg(long)]
    password: Option<String>,
    console: &mut Console,
    cms: Inject<Site>,
) -> laravel::Result<u8> {
    let user_id = match find_user(&cms, &email).await? {
        Some(id) => id,
        None => {
            if !is_email(&email) {
                console.error("The email must be a valid email address.");
                return Ok(1);
            }
            if password.as_ref().is_some_and(|p| p.chars().count() < 8) {
                console.error("The password must be at least 8 characters.");
                return Ok(1);
            }
            let plain = password.clone().unwrap_or_else(|| laravel::str::password(20));
            let hash = laravel::hash::make(&plain).await?;
            let stamp = laravel::now();
            let values = db::Values::new()
                .set("name", name.clone().unwrap_or_else(|| email.clone()))
                .set("email", email.clone())
                .set("password", String::from(hash))
                .set("created_at", stamp.clone())
                .set("updated_at", stamp);
            let id = db::table(cms.config.users_table.as_str()).insert_get_id(values, "id").await?;
            if password.is_none() {
                console.info(format!("Generated password: {plain}"));
            }
            id.to_string()
        }
    };
    grant(&cms, &email, &user_id, console).await
}

/// Give an existing user CMS admin access.
#[command("cms:admin:grant")]
pub async fn grant_admin(email: String, console: &mut Console, cms: Inject<Site>) -> laravel::Result<u8> {
    let Some(user_id) = find_user(&cms, &email).await? else {
        console.error(format!("No user found for {email}."));
        return Ok(1);
    };
    grant(&cms, &email, &user_id, console).await
}

async fn grant(cms: &Site, email: &str, user_id: &str, console: &mut Console) -> laravel::Result<u8> {
    let owner = cms.grant_admin(user_id, now()).await.map_err(failed)?;
    let suffix = if owner == Some(true) { " (the owner)" } else { "" };
    console.info(format!("Granted CMS admin access to {email}{suffix}."));
    Ok(0)
}

/// Take CMS admin access from a user (never from the owner).
#[command("cms:admin:revoke")]
pub async fn revoke_admin(email: String, console: &mut Console, cms: Inject<Site>) -> laravel::Result<u8> {
    let Some(user_id) = find_user(&cms, &email).await? else {
        console.error(format!("No user found for {email}."));
        return Ok(1);
    };
    match cms.revoke_admin(&user_id).await.map_err(failed)? {
        Revoked::Owner => {
            console.error(format!("{email} is the protected owner and cannot be revoked."));
            Ok(1)
        }
        Revoked::NotAdmin => {
            console.warn(format!("{email} has no CMS admin access; nothing to revoke."));
            Ok(0)
        }
        Revoked::Revoked => {
            console.info(format!("Revoked CMS admin access from {email}."));
            Ok(0)
        }
    }
}
