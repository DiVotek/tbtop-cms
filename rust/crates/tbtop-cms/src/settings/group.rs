//! A set of site settings declared in code, with its own admin page under Settings.

use tbtop_admin::dsl::{FieldBuilder, S};

/// Prefixes the built-in settings pages store under.
pub const RESERVED_KEYS: [&str; 4] = ["site", "seo", "mail", "notifications"];

/// A host's settings, declared with `#[settings_group(key = "shop")]`. Each field is
/// stored as `{key}.{field}`; `->default()` is the value until an editor saves one,
/// `->translatable()` stores one per locale.
///
/// ```ignore
/// #[settings_group(key = "shop")]
/// #[derive(Default)]
/// pub struct ShopSettings;
///
/// impl SettingsGroup for ShopSettings {
///     fn label(&self) -> &str { "Shop" }
///     fn fields(&self, s: &S) -> Vec<FieldBuilder> {
///         fields![s.text("currency").default("EUR"), s.text("banner").translatable()]
///     }
///     fn is_public(&self) -> bool { true }
/// }
/// ```
pub trait SettingsGroup: Send + Sync + 'static {
    fn label(&self) -> &str;

    /// Top-level fields; names may not contain dots.
    fn fields(&self, s: &S) -> Vec<FieldBuilder>;

    fn description(&self) -> Option<&str> {
        None
    }

    /// Whether the site gets the resolved values as `cms.settings.{key}`.
    fn is_public(&self) -> bool {
        false
    }

    /// Position in the admin's Settings menu, after the built-in pages.
    fn order(&self) -> i32 {
        100
    }
}

/// `[a-z][a-z0-9_]*`, at most 64 characters, and not a built-in prefix.
pub fn check_key(key: &str) -> Result<(), String> {
    let mut chars = key.chars();
    let valid = key.len() <= 64
        && chars.next().is_some_and(|c| c.is_ascii_lowercase())
        && chars.all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '_');
    if !valid {
        return Err("must match [a-z][a-z0-9_]*, at most 64 characters".into());
    }
    if RESERVED_KEYS.contains(&key) {
        return Err("is used by the built-in settings".into());
    }
    Ok(())
}
