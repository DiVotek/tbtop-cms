//! Link-time registrations from `#[block]`, `#[field_type]`, `#[page_type]`, `#[layout]`,
//! `#[settings_group]` and `#[collection]`.

use std::sync::Arc;

use super::{RegisteredType, Registries, RegistryError};
use crate::blocks::AnyBlock;
use crate::collections::AnyCollection;
use crate::forms::AnyFieldType;
use crate::layouts::AnyLayout;
use crate::page_types::AnyPageType;
use crate::settings::SettingsGroup;

/// A `#[block]` registration (built by the macro).
pub struct BlockEntry {
    kind: &'static str,
    crate_name: &'static str,
    make: fn() -> Arc<dyn AnyBlock>,
}

impl BlockEntry {
    pub const fn new(kind: &'static str, crate_name: &'static str, make: fn() -> Arc<dyn AnyBlock>) -> Self {
        Self { kind, crate_name, make }
    }
}

/// A `#[field_type]` registration (built by the macro).
pub struct FieldTypeEntry {
    kind: &'static str,
    crate_name: &'static str,
    make: fn() -> Arc<dyn AnyFieldType>,
}

impl FieldTypeEntry {
    pub const fn new(kind: &'static str, crate_name: &'static str, make: fn() -> Arc<dyn AnyFieldType>) -> Self {
        Self { kind, crate_name, make }
    }
}

/// A `#[page_type]` registration (built by the macro).
pub struct PageTypeEntry {
    key: &'static str,
    layout: Option<&'static str>,
    crate_name: &'static str,
    make: fn() -> Arc<dyn AnyPageType>,
}

impl PageTypeEntry {
    pub const fn new(
        key: &'static str,
        layout: Option<&'static str>,
        crate_name: &'static str,
        make: fn() -> Arc<dyn AnyPageType>,
    ) -> Self {
        Self { key, layout, crate_name, make }
    }
}

/// A `#[layout]` registration (built by the macro).
pub struct LayoutEntry {
    key: &'static str,
    shell: bool,
    crate_name: &'static str,
    make: fn() -> Arc<dyn AnyLayout>,
}

impl LayoutEntry {
    pub const fn new(
        key: &'static str,
        shell: bool,
        crate_name: &'static str,
        make: fn() -> Arc<dyn AnyLayout>,
    ) -> Self {
        Self { key, shell, crate_name, make }
    }
}

/// A `#[collection]` registration (built by the macro).
pub struct CollectionEntry {
    key: &'static str,
    crate_name: &'static str,
    make: fn() -> Arc<dyn AnyCollection>,
}

impl CollectionEntry {
    pub const fn new(key: &'static str, crate_name: &'static str, make: fn() -> Arc<dyn AnyCollection>) -> Self {
        Self { key, crate_name, make }
    }
}

/// A `#[settings_group]` registration (built by the macro).
pub struct SettingsGroupEntry {
    key: &'static str,
    crate_name: &'static str,
    make: fn() -> Arc<dyn SettingsGroup>,
}

impl SettingsGroupEntry {
    pub const fn new(key: &'static str, crate_name: &'static str, make: fn() -> Arc<dyn SettingsGroup>) -> Self {
        Self { key, crate_name, make }
    }
}

inventory::collect!(BlockEntry);
inventory::collect!(FieldTypeEntry);
inventory::collect!(SettingsGroupEntry);
inventory::collect!(CollectionEntry);
inventory::collect!(PageTypeEntry);
inventory::collect!(LayoutEntry);

/// Which linked crates' registrations to collect.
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
    /// Collects every registration from the chosen crates. A Shell from a crate other than
    /// the cms replaces the built-in one.
    pub fn discover(&self, which: &Discover) -> Result<(), RegistryError> {
        for entry in inventory::iter::<BlockEntry>.into_iter().filter(|e| which.includes(e.crate_name)) {
            self.blocks.insert(entry.kind.into(), (entry.make)())?;
        }
        for entry in inventory::iter::<FieldTypeEntry>.into_iter().filter(|e| which.includes(e.crate_name)) {
            self.fields.insert(entry.kind.into(), (entry.make)())?;
        }
        // Link order is not stable: host page types list by key, after the built-ins.
        let mut types: Vec<&PageTypeEntry> =
            inventory::iter::<PageTypeEntry>.into_iter().filter(|e| which.includes(e.crate_name)).collect();
        types.sort_by_key(|e| e.key);
        for entry in types {
            let registered = RegisteredType {
                key: entry.key.into(),
                layout: entry.layout.map(str::to_string),
                page_type: (entry.make)(),
            };
            self.page_types.insert(entry.key.into(), Arc::new(registered))?;
        }
        self.discover_layouts(which)?;
        // Link order is not stable: host collections list by key, after the built-ins.
        let mut collections: Vec<&CollectionEntry> =
            inventory::iter::<CollectionEntry>.into_iter().filter(|e| which.includes(e.crate_name)).collect();
        collections.sort_by_key(|e| e.key);
        for entry in collections {
            self.collections.insert_collection(entry.key.into(), (entry.make)())?;
        }
        self.discover_settings_groups(which)
    }

    /// In menu order: `order()`, then key.
    fn discover_settings_groups(&self, which: &Discover) -> Result<(), RegistryError> {
        let mut groups: Vec<(&'static str, Arc<dyn SettingsGroup>)> = inventory::iter::<SettingsGroupEntry>
            .into_iter()
            .filter(|e| which.includes(e.crate_name))
            .map(|e| (e.key, (e.make)()))
            .collect();
        groups.sort_by_key(|(key, group)| (group.order(), *key));
        for (key, group) in groups {
            self.settings_groups.insert_group(key.into(), group)?;
        }
        Ok(())
    }

    fn discover_layouts(&self, which: &Discover) -> Result<(), RegistryError> {
        let entries: Vec<&LayoutEntry> =
            inventory::iter::<LayoutEntry>.into_iter().filter(|e| which.includes(e.crate_name)).collect();
        let host_shell = entries.iter().any(|e| e.shell && e.crate_name != "tbtop_cms");
        for entry in entries {
            if entry.shell && host_shell == (entry.crate_name == "tbtop_cms") {
                continue;
            }
            self.layouts.insert(entry.key.into(), (entry.make)())?;
        }
        Ok(())
    }
}
