use std::collections::HashMap;
use std::sync::{Arc, Mutex};

use futures::FutureExt;
use futures::future::Shared;

use serde_json::{Map, Value};
use tbtop_admin::dsl::FieldBuilder;

use super::Input;
use crate::BoxFuture;
use crate::forms;
use crate::loader::Loaders;
use crate::locale::Locales;
use crate::media::{MediaDetails, MediaImage, media_id};
use crate::registry::Registries;
use crate::site::Site;
use crate::store::{MediaRow, PageRow, SharedBlockRow};

/// What a block can read while resolving: the locale, the page and its type fields, and
/// lookups (`page`, `link`) batched across every block of the request.
#[derive(Clone)]
pub struct ResolveContext {
    pub locales: Locales,
    pub page: Option<PageRow>,
    /// The page's resolved type fields, filled before its blocks resolve.
    pub fields: Map<String, Value>,
    pub(crate) site: Site,
    /// Unix seconds the request renders at (publish windows).
    pub(crate) now: i64,
    loaders: Arc<Loaders>,
    /// Collections resolved in this request, by key.
    collections: CollectionMemo,
    /// Every shared block, read on the request's first reference.
    shared_blocks: SharedMemo,
}

/// Each collection's entries, loaded once per request.
type CollectionMemo = Arc<Mutex<HashMap<String, Shared<BoxFuture<'static, Arc<Vec<Map<String, Value>>>>>>>>;

/// The shared blocks by id, loaded once per request.
type SharedMemo = Arc<Mutex<Option<Shared<BoxFuture<'static, Arc<HashMap<i64, SharedBlockRow>>>>>>>;

impl ResolveContext {
    pub fn new(site: &Site, locales: Locales, page: Option<PageRow>, now: i64) -> Self {
        let loaders = Arc::new(Loaders::new(site.store.clone(), &locales.locale));
        Self {
            locales,
            page,
            fields: Map::new(),
            site: site.clone(),
            now,
            loaders,
            collections: Arc::default(),
            shared_blocks: Arc::default(),
        }
    }

    /// The same request (locale, loaders) for another page, or for none (a layout).
    pub(crate) fn for_page(&self, page: Option<PageRow>) -> Self {
        Self { page, fields: Map::new(), ..self.clone() }
    }

    pub fn locale(&self) -> &str {
        &self.locales.locale
    }

    pub fn field(&self, name: &str) -> Option<&Value> {
        self.fields.get(name)
    }

    pub(crate) fn registries(&self) -> &Registries {
        &self.site.registries
    }

    /// The default resolve of `fields`, for a block that overrides `resolve` and adjusts
    /// the result (PHP `parent::resolve`).
    pub async fn resolve_fields(&self, fields: &[FieldBuilder], input: &Input) -> Map<String, Value> {
        forms::resolve(fields, input.as_map(), self).await
    }

    /// A published page, `None` when it is missing, a draft or outside its window.
    pub async fn page(&self, id: i64) -> Option<PageRow> {
        let found = self.loaders.pages.load(id).await.unwrap_or_else(|e| {
            tracing::warn!(id, error = %e, "cms.page_lookup_failed");
            None
        });
        found.filter(|p| p.is_live(self.now))
    }

    /// The shared block `id`; `None` when it does not exist. Every shared block is read
    /// once per request, on the first reference (PHP `SharedBlocks::find`).
    pub async fn shared_block(&self, id: i64) -> Option<SharedBlockRow> {
        let pending = {
            let mut memo = self.shared_blocks.lock().expect("shared blocks lock");
            memo.get_or_insert_with(|| {
                let store = self.site.store.clone();
                let load: BoxFuture<'static, _> = Box::pin(async move {
                    let rows = store.shared_blocks().await.unwrap_or_else(|e| {
                        tracing::warn!(error = %e, "cms.shared_blocks_lookup_failed");
                        Vec::new()
                    });
                    Arc::new(rows.into_iter().map(|row| (row.id, row)).collect())
                });
                load.shared()
            })
            .clone()
        };
        pending.await.get(&id).cloned()
    }

    /// The published entries of a collection, each `{id, ...fields}` in this locale, in the
    /// editor's order; empty for an unknown key. Read once per request and key.
    pub async fn collection(&self, key: &str) -> Arc<Vec<Map<String, Value>>> {
        let pending = {
            let mut memo = self.collections.lock().expect("collections lock");
            memo.entry(key.to_string())
                .or_insert_with(|| {
                    // Its own memo: an entry's own collection fields do not hold this one.
                    let ctx = Self { collections: Arc::default(), ..self.for_page(None) };
                    let key = key.to_string();
                    let load: BoxFuture<'static, _> = Box::pin(async move {
                        let Some(collection) = ctx.registries().collections.get(&key) else { return Arc::default() };
                        Arc::new(crate::collections::load(&key, collection.as_ref(), &ctx).await)
                    });
                    load.shared()
                })
                .clone()
        };
        pending.await
    }

    /// The media URL of a stored reference (`12` or `"12"`); `None` for a missing or
    /// pathless item. Batched with the request's other media reads.
    pub async fn media_url(&self, value: &Value) -> Option<String> {
        self.site.media_url(&self.media_item(value).await?)
    }

    /// The media as an `<img>`: `src`, a `srcset` of its proportional variants, the size
    /// and the alt text (PHP `mediaImage`).
    pub async fn media_image(&self, value: &Value) -> Option<MediaImage> {
        self.site.media_image(&self.media_item(value).await?)
    }

    /// The media's URL, alt text, mime type and size.
    pub async fn media_details(&self, value: &Value) -> Option<MediaDetails> {
        self.site.media_details(&self.media_item(value).await?)
    }

    async fn media_item(&self, value: &Value) -> Option<MediaRow> {
        let id = media_id(value)?;
        self.loaders.media.load(id).await.unwrap_or_else(|e| {
            tracing::warn!(id, error = %e, "cms.media_lookup_failed");
            None
        })
    }

    /// The page's site URL (`/uk/pro-nas`) in this locale; `None` without a slug there.
    pub async fn page_url(&self, id: i64) -> Option<String> {
        let path = self.loaders.paths.load(id).await.unwrap_or_else(|e| {
            tracing::warn!(id, error = %e, "cms.page_path_lookup_failed");
            None
        })?;
        Some(self.site.url_path(&path, &self.locales.locale, &self.locales.fallback))
    }
}

/// Page-level values a block's schema node may need.
pub struct SchemaContext {
    /// The page's canonical URL (`mainEntityOfPage`).
    pub url: String,
    pub locale: String,
}
