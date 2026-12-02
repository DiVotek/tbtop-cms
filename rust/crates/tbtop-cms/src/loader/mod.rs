//! Per-request batching (a dataloader). While a page's blocks and fields resolve
//! together, every `load` made in the same turn joins one batch, and the batch is one
//! store call: five `link` fields to five pages read `tbtop_pages` once.

mod batch;

use std::collections::HashMap;
use std::sync::Arc;

use crate::store::{ContentStore, MediaRow, PageRow, StoreError};

pub use batch::Loader;

/// The loaders one request shares, read through [`ResolveContext`](crate::ResolveContext).
pub(crate) struct Loaders {
    /// Live and draft pages by id; the caller decides what it may show.
    pub pages: Arc<Loader<i64, PageRow>>,
    /// Page paths in the request's locale.
    pub paths: Arc<Loader<i64, String>>,
    /// `tbtop_media` rows by id.
    pub media: Arc<Loader<i64, MediaRow>>,
}

impl Loaders {
    pub fn new(store: Arc<dyn ContentStore>, locale: &str) -> Self {
        let pages_store = store.clone();
        let media_store = store.clone();
        let locale = locale.to_string();
        Self {
            pages: Loader::new(move |ids: Vec<i64>| {
                let store = pages_store.clone();
                async move {
                    let rows = store.pages(&ids).await?;
                    Ok::<_, StoreError>(rows.into_iter().map(|p| (p.id, p)).collect::<HashMap<_, _>>())
                }
            }),
            media: Loader::new(move |ids: Vec<i64>| {
                let store = media_store.clone();
                async move {
                    let rows = store.media(&ids).await?;
                    Ok::<_, StoreError>(rows.into_iter().map(|m| (m.id, m)).collect::<HashMap<_, _>>())
                }
            }),
            paths: Loader::new(move |ids: Vec<i64>| {
                let (store, locale) = (store.clone(), locale.clone());
                async move { store.paths(&locale, &ids).await }
            }),
        }
    }
}
