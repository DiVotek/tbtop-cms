//! `cms:not-found:prune`: deletes the 404 rows not seen within the retention. Schedule it
//! daily in the host (PHP schedules it itself).

use laravel::console::{Console, command};
use laravel::container::Inject;

use crate::site::Site;

/// Delete 404 log rows not seen within the configured retention window.
#[command("cms:not-found:prune")]
pub async fn prune_not_found(console: &mut Console, cms: Inject<Site>) -> laravel::Result<u8> {
    let now = laravel::now().timestamp().as_second();
    let (deleted, days) = cms.prune_not_found(now).await.map_err(|e| laravel::Error::msg(e.to_string()))?;
    let rows = if deleted == 1 { "row" } else { "rows" };
    console.info(format!("Deleted {deleted} 404 log {rows} older than {days} days."));
    Ok(0)
}
