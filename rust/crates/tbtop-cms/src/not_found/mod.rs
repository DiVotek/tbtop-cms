//! The 404 log: every path the site answered 404 to (past the redirects) counted per locale,
//! for the admin's "404 log" page and the API. A port of PHP `RecordsNotFoundHit`,
//! `NotFoundNoise` and `PruneNotFoundHitsCommand`.
//!
//! The site route records a miss after the response ([`Site::record_not_found`]); scanner
//! noise (`SiteConfig::not_found_ignore`) is dropped first. `seo.not_found.enabled` turns it
//! off, `seo.not_found.retention_days` (90) is what `cms:not-found:prune` keeps.

mod command;

use serde_json::Value;

use crate::site::{Site, SiteError};
use crate::store::NotFoundHit;

pub use command::prune_not_found;

/// Fragments of scanner probes (PHP, WordPress, env files): a path holding one, in any case,
/// is not recorded.
pub const DEFAULT_IGNORE: [&str; 8] = [".php", ".env", "wp-", ".git", ".well-known", "xmlrpc", ".aspx", ".cgi"];

/// A path longer than this is never a real route.
const MAX_LENGTH: usize = 2048;

/// The retention when the setting is unset, blank or below one day.
const RETENTION_DAYS: i64 = 90;

/// Whether `path` is noise: empty, too long, or holding one of `ignore`.
pub fn is_noise(path: &str, ignore: &[String]) -> bool {
    if path.is_empty() || path.chars().count() > MAX_LENGTH {
        return true;
    }
    let path = path.to_lowercase();
    ignore.iter().any(|fragment| !fragment.is_empty() && path.contains(&fragment.to_lowercase()))
}

impl Site {
    /// Counts a 404 at `now`, unless the log is off or the path is noise.
    pub async fn record_not_found(&self, hit: &NotFoundHit, now: i64) -> Result<(), SiteError> {
        if is_noise(&hit.path, &self.config.not_found_ignore) {
            return Ok(());
        }
        // A stored null reads as on, like a missing key: an untouched toggle saves null.
        let settings = self.settings_map().await?;
        if settings.get("seo.not_found.enabled").is_some_and(|v| *v == Value::Bool(false)) {
            return Ok(());
        }
        let hit = NotFoundHit {
            referer: truncate(hit.referer.as_deref(), 2048),
            user_agent: truncate(hit.user_agent.as_deref(), 512),
            ..hit.clone()
        };
        Ok(self.store.record_not_found(&hit, now).await?)
    }

    /// Deletes the 404 rows not seen within the retention; returns how many and the days kept.
    pub async fn prune_not_found(&self, now: i64) -> Result<(u64, i64), SiteError> {
        let settings = self.settings_map().await?;
        let days = settings.get("seo.not_found.retention_days").and_then(as_days).filter(|d| *d >= 1);
        let days = days.unwrap_or(RETENTION_DAYS);
        Ok((self.store.prune_not_found(now - days * 86_400).await?, days))
    }
}

fn as_days(value: &Value) -> Option<i64> {
    value.as_i64().or_else(|| value.as_str()?.trim().parse().ok())
}

/// `None` for blank; else at most `limit` characters.
fn truncate(value: Option<&str>, limit: usize) -> Option<String> {
    value.filter(|v| !v.is_empty()).map(|v| v.chars().take(limit).collect())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn noise_is_a_scanner_fragment_in_any_case_or_a_path_no_route_has() {
        let ignore: Vec<String> = DEFAULT_IGNORE.iter().map(|s| s.to_string()).collect();
        assert!(is_noise("WP-Login.PHP", &ignore));
        assert!(is_noise("", &ignore));
        assert!(is_noise(&"a".repeat(2049), &ignore));
        assert!(!is_noise("old-page", &ignore));
        assert!(!is_noise("old-page", &[String::new()]));
    }
}
