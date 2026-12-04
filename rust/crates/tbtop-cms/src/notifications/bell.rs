//! The admin header bell over the cms store: what [`BellChannel`](super::BellChannel) writes,
//! the panel reads.
//!
//! ```ignore
//! let admin = TabletopAdmin::new(config).cms(&site).notifications(Arc::new(BellStore::new(&site)));
//! ```

use tbtop_admin::async_trait;
use tbtop_admin::dsl::AuthUser;
use tbtop_admin::prelude::{Notification, NotificationStore};

use crate::site::Site;
use crate::store::BellRow;

/// How many entries the bell lists.
const LIMIT: u64 = 50;

pub struct BellStore {
    site: Site,
}

impl BellStore {
    pub fn new(site: &Site) -> Self {
        Self { site: site.clone() }
    }
}

fn user_id(user: Option<&AuthUser>) -> Option<&str> {
    user.map(|u| u.id.as_str())
}

fn iso(at: Option<i64>) -> Option<String> {
    at.and_then(|t| chrono::DateTime::from_timestamp(t, 0))
        .map(|t| t.to_rfc3339_opts(chrono::SecondsFormat::Secs, true))
}

fn notification(row: BellRow) -> Notification {
    let mut out = Notification::new(row.id, row.title).created_at(iso(row.created_at).unwrap_or_default());
    out.body = row.body;
    out.actions = row.actions.as_array().cloned().unwrap_or_default();
    out.read = row.read_at.is_some();
    out.read_at = iso(row.read_at);
    out
}

#[async_trait]
impl NotificationStore for BellStore {
    async fn list(&self, user: Option<&AuthUser>) -> Vec<Notification> {
        match self.site.store.bells(user_id(user), LIMIT).await {
            Ok(rows) => rows.into_iter().map(notification).collect(),
            Err(e) => {
                tracing::error!(error = %e, "notifications.bell_list_failed");
                Vec::new()
            }
        }
    }

    async fn mark_read(&self, user: Option<&AuthUser>, id: Option<&str>) {
        let now = laravel::now().timestamp().as_second();
        if let Err(e) = self.site.store.read_bells(user_id(user), id, now).await {
            tracing::error!(error = %e, "notifications.bell_read_failed");
        }
    }

    async fn delete(&self, user: Option<&AuthUser>, id: &str) {
        if let Err(e) = self.site.store.delete_bells(user_id(user), Some(id)).await {
            tracing::error!(error = %e, "notifications.bell_delete_failed");
        }
    }

    async fn clear(&self, user: Option<&AuthUser>) {
        if let Err(e) = self.site.store.delete_bells(user_id(user), None).await {
            tracing::error!(error = %e, "notifications.bell_delete_failed");
        }
    }
}
