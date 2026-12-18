//! Who may use the cms admin: a host user with a `tbtop_user_profiles` row, the first one
//! the owner (never revoked). A port of PHP `AdminAccess` + `EnsureCmsAdmin`: the host owns
//! its users and the sign-in, the cms gates its panel ([`CmsGate`], added by
//! `TabletopAdmin::cms`) and grants access with `cms:admin:create / grant / revoke`.
//! No `CmsAdmin` override, profile page or access log yet.

mod command;

use tbtop_admin::prelude::{AdminError, AuthUser, PanelGate};

pub use command::{create_admin, grant_admin, revoke_admin};

use crate::site::{Site, SiteError};

/// What [`Site::revoke_admin`] did.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Revoked {
    Revoked,
    /// The owner keeps access.
    Owner,
    /// The user had no access.
    NotAdmin,
}

impl Site {
    /// Whether the host user `user_id` may use the cms admin.
    pub async fn is_admin(&self, user_id: &str) -> Result<bool, SiteError> {
        Ok(self.store.admin_profile(user_id).await?.is_some())
    }

    /// Gives `user_id` access; `None` when it had it, else whether it became the owner
    /// (the first admin does).
    pub async fn grant_admin(&self, user_id: &str, now: i64) -> Result<Option<bool>, SiteError> {
        let granted = self.store.grant_admin(user_id, now).await?;
        if let Some(owner) = granted {
            tracing::info!(user_id, owner, "tbtop-cms: admin access granted");
        }
        Ok(granted)
    }

    /// Takes access from `user_id`, unless it is the owner.
    pub async fn revoke_admin(&self, user_id: &str) -> Result<Revoked, SiteError> {
        let Some(profile) = self.store.admin_profile(user_id).await? else { return Ok(Revoked::NotAdmin) };
        if profile.is_owner {
            return Ok(Revoked::Owner);
        }
        self.store.revoke_admin(user_id).await?;
        tracing::info!(user_id, "tbtop-cms: admin access revoked");
        Ok(Revoked::Revoked)
    }
}

/// The cms panel's gate: a signed-in user without a profile row gets a `403`.
pub struct CmsGate {
    pub(crate) site: Site,
}

#[async_trait::async_trait]
impl PanelGate for CmsGate {
    async fn allows(&self, user: &AuthUser) -> Result<bool, AdminError> {
        self.site.is_admin(&user.id).await.map_err(AdminError::internal)
    }
}
