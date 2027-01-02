//! Redirects an editor manages: path rules and the checks a save runs. The site follows
//! them in `site::redirects`. A port of PHP `RedirectForm`, `RedirectValidator`,
//! `RedirectCycle` and `RedirectPath`.

mod check;
mod path;

pub use check::{RedirectError, RedirectInput};
pub(crate) use path::{is_external, normalize};

use crate::site::Site;
use crate::store::RedirectRow;

impl Site {
    /// Validates `input` and stores it as a new redirect (`id` None) or over `id`.
    /// An editor's save always clears `is_auto`.
    pub async fn save_redirect(&self, input: &RedirectInput, id: Option<i64>, now: i64) -> Result<i64, RedirectError> {
        let row = self.check_redirect(input, id).await?;
        Ok(self.store.save_redirect(&RedirectRow { id: id.unwrap_or(0), ..row }, now).await?)
    }
}
