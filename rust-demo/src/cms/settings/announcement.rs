//! A site-wide announcement bar: its own page under Settings in the admin, and
//! `cms.settings.announcement` on every site page (the bar in `Page.tsx`).

use tbtop_cms::prelude::*;

#[settings_group]
#[derive(Default)]
pub struct AnnouncementSettings;

impl SettingsGroup for AnnouncementSettings {
    fn label(&self) -> &str {
        "Announcement"
    }

    fn description(&self) -> Option<&str> {
        Some("A bar above every page of the site.")
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![
            s.boolean("enabled").label("Show the bar"),
            s.text("text").label("Text").translatable(),
            link("link").label("Link"),
        ]
    }

    fn is_public(&self) -> bool {
        true
    }
}
