//! Site settings: `tbtop_settings` keys holding JSON values, and the host's own
//! [`SettingsGroup`]s. A port of PHP `Settings` and `SettingsGroups` (no secrets yet).

mod group;
mod values;

pub use group::{RESERVED_KEYS, SettingsGroup, check_key};
pub use values::{SettingsMap, seal_secret, secret};
