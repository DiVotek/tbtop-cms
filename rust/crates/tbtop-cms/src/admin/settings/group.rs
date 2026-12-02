//! `/admin/cms/settings/{key}`: one host settings group's form. A port of PHP
//! `SettingsGroupPage`. One page per group, so each gets its own menu entry.

use crate::admin::{tr, ui_locale};
use futures::future::join_all;
use serde_json::Map;
use tbtop_admin::prelude::*;

use super::NAV_GROUP;
use super::form::SettingsForm;
use crate::admin::EditorContext;
use crate::forms;
use crate::site::Site;

pub struct SettingsGroupPage {
    site: Site,
    key: String,
    path: String,
    title: String,
    /// Menu position: after the built-in pages, in the groups' order.
    sort: i32,
}

impl SettingsGroupPage {
    pub(in crate::admin) fn new(site: &Site, key: &str, index: usize) -> Self {
        let title = site.registries.settings_groups.get(key).map_or_else(|| key.to_string(), |g| g.label().to_string());
        Self {
            site: site.clone(),
            key: key.to_string(),
            path: format!("cms/settings/{key}"),
            title,
            sort: 100 + i32::try_from(index).unwrap_or(0),
        }
    }
}

#[async_trait]
impl Page for SettingsGroupPage {
    fn path(&self) -> &str {
        &self.path
    }

    fn title(&self) -> &str {
        &self.title
    }

    fn nav_group(&self) -> Option<&str> {
        Some(NAV_GROUP)
    }

    fn icon(&self) -> Option<&str> {
        Some("sliders-horizontal")
    }

    fn nav_sort(&self) -> i32 {
        self.sort
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let ui = ui_locale(s);
        let group = self
            .site
            .registries
            .settings_groups
            .get(&self.key)
            .ok_or_else(|| AdminError::not_found(tr(ui, "settings.rust.no_group")))?;
        let editor = EditorContext::new(&self.site, super::page_url(&s.ctx, &self.path)?).await?;
        let fields: Vec<FieldBuilder> = join_all(group.fields(s).into_iter().map(|f| editor.field(f))).await;
        let map =
            fields.iter().map(forms::info).map(|f| (f.name.clone(), format!("{}.{}", self.key, f.name))).collect();
        // A never-saved field shows its `->default()`: the form applies it to a missing value.
        let form = SettingsForm { site: self.site.clone(), map, defaults: Map::new(), secrets: Vec::new() };
        let mut children = Vec::new();
        if let Some(description) = group.description() {
            children.push(s.display_text(description).variant(TextVariant::Muted).into_node());
        }
        children.extend(fields.into_iter().map(IntoNode::into_node));
        form.page(s, "settingsGroup", s.stack(children)).await
    }
}
