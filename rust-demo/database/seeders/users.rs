use laravel::db::seeder;
use laravel::model::create;
use tbtop_cms::Site;

use crate::models::User;

/// The panel's admin, `admin@admin.com` / `password`, granted by the cms (the first one
/// granted is the owner). Local and testing environments only.
#[seeder]
pub async fn users() -> laravel::Result<()> {
    super::local_only("the demo admin has a known password")?;
    let user = User::first_or_create(
        User::email.eq("admin@admin.com"),
        create!(User { name: "Admin", email: "admin@admin.com", password: "password", .. }),
    )
    .await?;
    let site = laravel::resolve::<Site>().await?;
    let now = laravel::now().timestamp().as_second();
    site.grant_admin(&user.id.to_string(), now).await.map_err(|e| laravel::Error::msg(e.to_string()))?;
    Ok(())
}
