//! Runtime-fillable registries for blocks, page types and layouts.
//!
//! The attribute macros submit an entry per struct through `inventory` at link time;
//! [`Registries::discover`] copies them in at boot. Anything else (a test, a plugin loaded
//! later, a block declared in JavaScript and run in a sandbox) calls `register` with its own
//! `Arc<dyn Block>`: the registry does not care where an entry came from.

use std::sync::{Arc, RwLock};

use indexmap::IndexMap;

use crate::block::Block;
use crate::layout::Layout;
use crate::page_type::PageType;

/// A `#[block]` registration (built by the macro).
pub struct BlockEntry {
    kind: &'static str,
    crate_name: &'static str,
    make: fn() -> Arc<dyn Block>,
}

impl BlockEntry {
    #[doc(hidden)]
    pub const fn new(kind: &'static str, crate_name: &'static str, make: fn() -> Arc<dyn Block>) -> Self {
        Self { kind, crate_name, make }
    }
}

/// A `#[page_type]` registration (built by the macro).
pub struct PageTypeEntry {
    key: &'static str,
    layout: Option<&'static str>,
    crate_name: &'static str,
    make: fn() -> Arc<dyn PageType>,
}

impl PageTypeEntry {
    #[doc(hidden)]
    pub const fn new(
        key: &'static str,
        layout: Option<&'static str>,
        crate_name: &'static str,
        make: fn() -> Arc<dyn PageType>,
    ) -> Self {
        Self { key, layout, crate_name, make }
    }
}

/// A `#[layout]` registration (built by the macro).
pub struct LayoutEntry {
    key: &'static str,
    shell: bool,
    crate_name: &'static str,
    make: fn() -> Arc<dyn Layout>,
}

impl LayoutEntry {
    #[doc(hidden)]
    pub const fn new(key: &'static str, shell: bool, crate_name: &'static str, make: fn() -> Arc<dyn Layout>) -> Self {
        Self { key, shell, crate_name, make }
    }
}

inventory::collect!(BlockEntry);
inventory::collect!(PageTypeEntry);
inventory::collect!(LayoutEntry);

#[derive(Debug, thiserror::Error, PartialEq, Eq)]
pub enum RegistryError {
    #[error("{what} [{key}] is already registered")]
    Duplicate { what: &'static str, key: String },
    #[error("{what} key [{key}] must not be empty")]
    Empty { what: &'static str, key: String },
}

/// Name → entry, in registration order. Cheap to share (`Arc` inside).
pub struct Registry<T: ?Sized> {
    what: &'static str,
    items: RwLock<IndexMap<String, Arc<T>>>,
}

impl<T: ?Sized> Registry<T> {
    fn new(what: &'static str) -> Self {
        Self { what, items: RwLock::new(IndexMap::new()) }
    }

    /// Adds an entry at runtime. A second entry under the same key is an error, like PHP.
    pub fn register(&self, key: impl Into<String>, item: Arc<T>) -> Result<(), RegistryError> {
        let key = key.into();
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

    /// Replaces an entry (or adds it): the host's own Shell over the built-in one.
    pub fn replace(&self, key: impl Into<String>, item: Arc<T>) {
        self.items.write().expect("registry lock").insert(key.into(), item);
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

/// A page type as registered: the instance plus what its attribute declared.
pub struct RegisteredType {
    pub key: String,
    pub layout: Option<String>,
    pub page_type: Arc<dyn PageType>,
}

/// The three registries the cms reads. One per application, in the container.
pub struct Registries {
    pub blocks: Registry<dyn Block>,
    pub page_types: Registry<RegisteredType>,
    pub layouts: Registry<dyn Layout>,
}

impl Default for Registries {
    fn default() -> Self {
        Self {
            blocks: Registry::new("Block"),
            page_types: Registry::new("Page type"),
            layouts: Registry::new("Layout"),
        }
    }
}

/// Which linked crates' attribute registrations to collect.
#[derive(Clone, Debug, Default)]
pub enum Discover {
    /// Every crate linked into the binary (the default).
    #[default]
    All,
    /// Only these crates (`CARGO_CRATE_NAME`s), e.g. `["app", "tbtop_cms"]`.
    Crates(Vec<String>),
}

impl Discover {
    fn includes(&self, crate_name: &str) -> bool {
        match self {
            Discover::All => true,
            Discover::Crates(names) => names.iter().any(|n| n == crate_name),
        }
    }
}

impl Registries {
    /// Collects every `#[block]`, `#[page_type]` and `#[layout]` from the chosen crates. A
    /// Shell from a crate other than the cms replaces the built-in `DefaultShell`.
    pub fn discover(&self, which: &Discover) -> Result<(), RegistryError> {
        for entry in inventory::iter::<BlockEntry> {
            if which.includes(entry.crate_name) {
                self.blocks.register(entry.kind, (entry.make)())?;
            }
        }
        for entry in inventory::iter::<PageTypeEntry> {
            if which.includes(entry.crate_name) {
                let registered = RegisteredType {
                    key: entry.key.to_string(),
                    layout: entry.layout.map(str::to_string),
                    page_type: (entry.make)(),
                };
                self.page_types.register(entry.key, Arc::new(registered))?;
            }
        }
        self.discover_layouts(which)
    }

    fn discover_layouts(&self, which: &Discover) -> Result<(), RegistryError> {
        let mut host_shell = None;
        for entry in inventory::iter::<LayoutEntry> {
            if !which.includes(entry.crate_name) {
                continue;
            }
            if entry.shell {
                let ours = entry.crate_name == "tbtop_cms";
                if ours && self.layouts.has("shell") {
                    continue;
                }
                if !ours {
                    host_shell = Some((entry.make)());
                    continue;
                }
            }
            self.layouts.register(entry.key, (entry.make)())?;
        }
        if let Some(shell) = host_shell {
            self.layouts.replace("shell", shell);
        }
        Ok(())
    }
}
