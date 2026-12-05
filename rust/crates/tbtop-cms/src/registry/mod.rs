//! Runtime-fillable registries for blocks, field types, page types and layouts.
//!
//! The attribute macros submit an entry per struct at link time and
//! [`Registries::discover`] copies them in at boot. Anything else (a test, a plugin loaded
//! later, a block declared in JavaScript and run in a sandbox) calls `register` with its own
//! value: the registry does not care where an entry came from.

mod discover;

use std::sync::{Arc, RwLock};

use indexmap::IndexMap;

use crate::blocks::{AnyBlock, Block};
use crate::collections::{AnyCollection, Collection};
use crate::forms::{AnyFieldType, FieldType};
use crate::layouts::{AnyLayout, Layout};
use crate::notifications::{AnyChannel, Channel, NotificationType};
use crate::page_types::{AnyPageType, PageType};
use crate::settings::{self, SettingsGroup};
use crate::submissions::{FormBlock, FormOf};

pub use discover::{
    BlockEntry, CollectionEntry, Discover, FieldTypeEntry, LayoutEntry, PageTypeEntry, SettingsGroupEntry,
};

#[derive(Debug, thiserror::Error, PartialEq, Eq)]
pub enum RegistryError {
    #[error("{what} [{key}] is already registered")]
    Duplicate { what: &'static str, key: String },
    #[error("{what} key [{key}] must not be empty")]
    Empty { what: &'static str, key: String },
    #[error("{what} key [{key}] {reason}")]
    Invalid { what: &'static str, key: String, reason: String },
}

/// Key → entry, in registration order.
pub struct Registry<T: ?Sized> {
    what: &'static str,
    items: RwLock<IndexMap<String, Arc<T>>>,
}

impl<T: ?Sized> Registry<T> {
    fn new(what: &'static str) -> Self {
        Self { what, items: RwLock::new(IndexMap::new()) }
    }

    fn insert(&self, key: String, item: Arc<T>) -> Result<(), RegistryError> {
        if key.is_empty() {
            return Err(RegistryError::Empty { what: self.what, key });
        }
        let mut items = self.items.write().expect("registry lock");
        if items.contains_key(&key) {
            return Err(RegistryError::Duplicate { what: self.what, key });
        }
        items.insert(key, item);
        Ok(())
    }

    pub fn get(&self, key: &str) -> Option<Arc<T>> {
        self.items.read().expect("registry lock").get(key).cloned()
    }

    pub fn has(&self, key: &str) -> bool {
        self.items.read().expect("registry lock").contains_key(key)
    }

    pub fn keys(&self) -> Vec<String> {
        self.items.read().expect("registry lock").keys().cloned().collect()
    }
}

impl Registry<dyn AnyBlock> {
    /// Adds a block kind. A second one under the same kind is an error, as in PHP.
    pub fn register(&self, kind: impl Into<String>, block: impl Block) -> Result<(), RegistryError> {
        self.insert(kind.into(), Arc::new(block))
    }

    /// Adds a form block kind (no `as_form` needed). `register` with a `FormBlock` adds it as a
    /// plain block: its submits answer 404.
    pub fn register_form(&self, kind: impl Into<String>, block: impl FormBlock) -> Result<(), RegistryError> {
        self.insert(kind.into(), Arc::new(FormOf(block)))
    }
}

impl Registry<dyn AnyFieldType> {
    /// Adds a field type under its `KIND`. A second one under the same kind is an error.
    pub fn register<T: FieldType>(&self, field_type: T) -> Result<(), RegistryError> {
        self.insert(T::KIND.into(), Arc::new(field_type))
    }
}

impl Registry<dyn AnyLayout> {
    pub fn register(&self, key: impl Into<String>, layout: impl Layout) -> Result<(), RegistryError> {
        self.insert(key.into(), Arc::new(layout))
    }
}

impl Registry<RegisteredType> {
    /// Adds a page type rendered in `layout` (a layout key), if any.
    pub fn register(
        &self,
        key: impl Into<String>,
        page_type: impl PageType,
        layout: Option<&str>,
    ) -> Result<(), RegistryError> {
        let key = key.into();
        let registered =
            RegisteredType { key: key.clone(), layout: layout.map(str::to_string), page_type: Arc::new(page_type) };
        self.insert(key, Arc::new(registered))
    }
}

impl Registry<dyn SettingsGroup> {
    /// Adds a settings group; its key is a store prefix and an admin URL segment.
    pub fn register(&self, key: impl Into<String>, group: impl SettingsGroup) -> Result<(), RegistryError> {
        self.insert_group(key.into(), Arc::new(group))
    }

    fn insert_group(&self, key: String, group: Arc<dyn SettingsGroup>) -> Result<(), RegistryError> {
        settings::check_key(&key).map_err(|reason| RegistryError::Invalid {
            what: self.what,
            key: key.clone(),
            reason,
        })?;
        self.insert(key, group)
    }
}

impl Registry<dyn AnyCollection> {
    /// Adds a collection; its key is stored with each entry and used in admin URLs.
    pub fn register(&self, key: impl Into<String>, collection: impl Collection) -> Result<(), RegistryError> {
        self.insert_collection(key.into(), Arc::new(collection))
    }

    fn insert_collection(&self, key: String, collection: Arc<dyn AnyCollection>) -> Result<(), RegistryError> {
        crate::collections::check(&key, collection.as_ref()).map_err(|reason| RegistryError::Invalid {
            what: self.what,
            key: key.clone(),
            reason,
        })?;
        self.insert(key, collection)
    }
}

impl Registry<dyn NotificationType> {
    /// Adds a notification type, such as `form.submission`.
    pub fn register(&self, key: impl Into<String>, kind: impl NotificationType) -> Result<(), RegistryError> {
        self.insert(key.into(), Arc::new(kind))
    }
}

impl Registry<dyn AnyChannel> {
    /// Adds a channel; its key is what `notifications.{type}.channels` lists.
    pub fn register(&self, key: impl Into<String>, channel: impl Channel) -> Result<(), RegistryError> {
        self.insert(key.into(), Arc::new(channel))
    }
}

/// A page type as registered: the instance plus the layout it renders in.
pub struct RegisteredType {
    pub key: String,
    pub layout: Option<String>,
    pub page_type: Arc<dyn AnyPageType>,
}

/// The registries the cms reads; one per application.
pub struct Registries {
    pub blocks: Registry<dyn AnyBlock>,
    /// Field kind → field type; `link`, `richtext` and `pages` are built in.
    pub fields: Registry<dyn AnyFieldType>,
    pub page_types: Registry<RegisteredType>,
    pub layouts: Registry<dyn AnyLayout>,
    /// Host settings groups by key, in menu order.
    pub settings_groups: Registry<dyn SettingsGroup>,
    /// Notification types by key; `form.submission` is built in.
    pub notification_types: Registry<dyn NotificationType>,
    /// Delivery channels by key; `mail`, `telegram` and `bell` are built in.
    pub channels: Registry<dyn AnyChannel>,
    /// Collections by key: `phones`, `emails` and `socials` first, then the host's.
    pub collections: Registry<dyn AnyCollection>,
}

impl Default for Registries {
    fn default() -> Self {
        let registries = Self {
            blocks: Registry::new("Block"),
            fields: Registry::new("Field type"),
            page_types: Registry::new("Page type"),
            layouts: Registry::new("Layout"),
            settings_groups: Registry::new("Settings group"),
            notification_types: Registry::new("Notification type"),
            channels: Registry::new("Notification channel"),
            collections: Registry::new("Collection"),
        };
        registries.fields.register(crate::links::Link).expect("empty registry");
        registries.fields.register(crate::richtext::Richtext).expect("empty registry");
        registries.fields.register(crate::page_refs::Pages).expect("empty registry");
        registries.fields.register(crate::media::Media).expect("empty registry");
        registries.fields.register(crate::collections::CollectionField).expect("empty registry");
        let collections = &registries.collections;
        collections.register(crate::collections::Phones::KEY, crate::collections::Phones).expect("empty registry");
        collections.register(crate::collections::Emails::KEY, crate::collections::Emails).expect("empty registry");
        collections.register(crate::collections::Socials::KEY, crate::collections::Socials).expect("empty registry");
        let types = &registries.page_types;
        types.register("page", crate::page_types::BasicPage, None).expect("empty registry");
        types.register("category", crate::page_types::CategoryType, None).expect("empty registry");
        types.register("article", crate::page_types::ArticleType, None).expect("empty registry");
        let channels = &registries.channels;
        channels.register("mail", crate::notifications::MailChannel).expect("empty registry");
        channels.register("telegram", crate::notifications::TelegramChannel).expect("empty registry");
        channels.register("bell", crate::notifications::BellChannel).expect("empty registry");
        let kinds = &registries.notification_types;
        kinds
            .register(crate::submissions::FORM_SUBMISSION, crate::submissions::FormSubmissionType)
            .expect("empty registry");
        registries
    }
}
