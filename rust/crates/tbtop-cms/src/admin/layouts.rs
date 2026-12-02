//! `/admin/cms/layouts`: the registered layouts as cards (which pages they wrap, their block
//! areas); `/admin/cms/layouts/{layout}`: a card per block area, then the layout's own fields;
//! `/admin/cms/layouts/{layout}/areas/{area}`: the area's blocks in the page editor's block
//! tabs. A port of PHP `LayoutPage`, `LayoutEditPage` and `LayoutAreaEditPage` (no
//! problem-blocks modal, no audit).

use std::sync::Arc;

use serde_json::{Map, Value};
use tbtop_admin::prelude::*;

use super::EditorContext;
use super::page_edit::{Editor, Target, blocks};
use crate::forms::{self, BLOCKS_KIND};
use crate::layouts::AnyLayout;
use crate::site::Site;
use crate::store::{LayoutRow, LayoutWrite};

pub struct LayoutsPage {
    pub(in crate::admin) site: Site,
}

pub struct LayoutEditPage {
    pub(in crate::admin) site: Site,
}

pub struct LayoutAreaEditPage {
    pub(in crate::admin) site: Site,
}

fn internal(e: impl std::error::Error + Send + Sync + 'static) -> AdminError {
    AdminError::internal(e)
}

/// The layout's block list fields: `(name, label)`.
fn areas(layout: &dyn AnyLayout) -> Vec<(String, String)> {
    layout
        .fields(&S::new())
        .iter()
        .filter(|f| f.kind() == BLOCKS_KIND)
        .map(|f| (f.name().to_string(), f.label_text().map_or_else(|| title_case(f.name()), str::to_string)))
        .collect()
}

/// `header_links` → `Header links`.
fn title_case(name: &str) -> String {
    let text = name.replace('_', " ");
    let mut chars = text.chars();
    chars.next().map(|c| c.to_uppercase().chain(chars).collect()).unwrap_or_default()
}

/// The `tbtop_layouts` row of an area.
fn area_slot(layout: &str, area: &str) -> String {
    format!("{layout}.{area}")
}

/// The layout named by the `layout` route parameter.
fn layout_param(site: &Site, s: &S) -> Result<(String, Arc<dyn AnyLayout>), AdminError> {
    let key = s.ctx.param("layout").unwrap_or_default().to_string();
    let layout = site.registries.layouts.get(&key).ok_or_else(|| AdminError::not_found("No such layout."))?;
    Ok((key, layout))
}

/// Which pages a layout wraps: the Shell every page, any other the page types naming it.
fn used_by(site: &Site, key: &str) -> String {
    if key == "shell" {
        return "Every page".into();
    }
    let types: Vec<String> = site
        .registries
        .page_types
        .keys()
        .into_iter()
        .filter(|t| site.registries.page_types.get(t).is_some_and(|r| r.layout.as_deref() == Some(key)))
        .map(|t| site.registries.page_types.get(&t).and_then(|r| r.page_type.label().map(str::to_string)).unwrap_or(t))
        .collect();
    match types.is_empty() {
        true => "No page type uses it yet".into(),
        false => format!("Wraps: {}", types.join(", ")),
    }
}

#[async_trait]
impl Page for LayoutsPage {
    fn path(&self) -> &str {
        "cms/layouts"
    }

    fn title(&self) -> &str {
        "Layouts"
    }

    fn nav_group(&self) -> Option<&str> {
        Some("Design")
    }

    fn icon(&self) -> Option<&str> {
        Some("panels-top-left")
    }

    fn nav_sort(&self) -> i32 {
        40
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let mut cards = Vec::new();
        for key in self.site.registries.layouts.keys() {
            let Some(layout) = self.site.registries.layouts.get(&key) else { continue };
            let areas = areas(layout.as_ref());
            let summary = match areas.len() {
                0 => "No block areas".to_string(),
                _ => format!("Areas: {}", areas.iter().map(|(_, label)| label.as_str()).collect::<Vec<_>>().join(", ")),
            };
            let url = LayoutEditPage::url(&s.ctx, &[("layout", &key)])?;
            let edit = s.action(format!("layoutEdit_{key}")).label("Edit").icon("pencil").url(url);
            cards.push(
                s.section()
                    .title(layout.label().to_string())
                    .description(used_by(&self.site, &key))
                    .schema((s.display_text(summary).variant(TextVariant::Muted), s.actions_row([edit])))
                    .into_node(),
            );
        }
        Ok(s.stack((
            s.display_text("What wraps a page, filled once for every page that uses it.").variant(TextVariant::Muted),
            s.grid(3).gap(4).schema(cards),
        )))
    }
}

/// The layout's own values (block lists left out) as the form's record: stored, else the default.
fn data_record(fields: &[FieldBuilder], stored: Option<&Map<String, Value>>) -> Map<String, Value> {
    let mut record = Map::new();
    for info in fields.iter().map(forms::info) {
        let value = stored.and_then(|s| s.get(&info.name)).cloned().or(info.default).unwrap_or(Value::Null);
        record.insert(info.name, value);
    }
    record
}

#[async_trait]
impl Page for LayoutEditPage {
    fn path(&self) -> &str {
        "cms/layouts/{layout}"
    }

    fn title(&self) -> &str {
        "Edit layout"
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let (key, layout) = layout_param(&self.site, s)?;
        let rows = self.site.store.layouts().await.map_err(internal)?;
        let reload = Self::url(&s.ctx, &[("layout", &key)])?;

        let mut area_cards = Vec::new();
        for (name, label) in areas(layout.as_ref()) {
            let content = rows.iter().find(|r| r.slot == area_slot(&key, &name)).and_then(|r| r.content.as_ref());
            let count = blocks::rows(content).len();
            let url = LayoutAreaEditPage::url(&s.ctx, &[("layout", &key), ("area", &name)])?;
            let edit = s.action(format!("areaEdit_{name}")).label("Edit blocks").icon("pencil").url(url);
            let summary = match count {
                0 => "No blocks yet".to_string(),
                1 => "1 block".to_string(),
                n => format!("{n} blocks"),
            };
            area_cards.push(
                s.section()
                    .title(label)
                    .schema((s.display_text(summary).variant(TextVariant::Muted), s.actions_row([edit])))
                    .into_node(),
            );
        }

        let own: Vec<FieldBuilder> = layout.fields(s).into_iter().filter(|f| f.kind() != BLOCKS_KIND).collect();
        let mut parts: Vec<Node> = vec![s.heading(layout.label().to_string()).into_node()];
        parts.push(s.display_text(used_by(&self.site, &key)).variant(TextVariant::Muted).into_node());
        if !area_cards.is_empty() {
            parts.push(s.section().title("Block areas").schema(s.grid(2).gap(4).schema(area_cards)).into_node());
        }
        if !own.is_empty() {
            parts.push(self.data_form(s, &key, own, &rows, reload).await?);
        }
        Ok(s.stack(parts))
    }
}

impl LayoutEditPage {
    async fn data_form(
        &self,
        s: &S,
        key: &str,
        own: Vec<FieldBuilder>,
        rows: &[LayoutRow],
        reload: String,
    ) -> Result<Node, AdminError> {
        let stored =
            rows.iter().find(|r| r.slot == key).and_then(|r| r.data.as_ref()).and_then(Value::as_object).cloned();
        let record = data_record(&own, stored.as_ref());
        let names: Vec<String> = own.iter().map(|f| f.name().to_string()).collect();
        let editor = EditorContext::new(&self.site, reload.clone()).await?;
        let mut inputs = Vec::new();
        for field in own {
            let field = match field.label_text() {
                Some(_) => field,
                None => {
                    let label = title_case(field.name());
                    field.label(label)
                }
            };
            inputs.push(editor.field(field).await);
        }
        let save = s.action("save").label("Save").color(Color::Primary).submit();
        let (site, key) = (self.site.clone(), key.to_string());
        let form = s.form("layoutFields", (s.stack(inputs), s.actions_row([save]))).record(record).on_submit(
            move |ctx: FormSubmitCtx| {
                let (site, key, names, reload) = (site.clone(), key.clone(), names.clone(), reload.clone());
                let mut data = stored.clone().unwrap_or_default();
                async move {
                    for name in names {
                        data.insert(name.clone(), ctx.data.get(&name).cloned().unwrap_or(Value::Null));
                    }
                    let now = laravel::now().timestamp().as_second();
                    site.store
                        .save_layout(&key, LayoutWrite::Data(Value::Object(data)), now)
                        .await
                        .map_err(internal)?;
                    Ok(Effects::new().notify("Saved.").redirect(reload))
                }
            },
        );
        Ok(s.section().title("Fields").schema(form).into_node())
    }
}

#[async_trait]
impl Page for LayoutAreaEditPage {
    fn path(&self) -> &str {
        "cms/layouts/{layout}/areas/{area}"
    }

    fn title(&self) -> &str {
        "Edit layout area"
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let (key, layout) = layout_param(&self.site, s)?;
        let area = s.ctx.param("area").unwrap_or_default().to_string();
        let (_, label) = areas(layout.as_ref())
            .into_iter()
            .find(|(name, _)| *name == area)
            .ok_or_else(|| AdminError::not_found("No such area."))?;
        let slot = area_slot(&key, &area);
        let content = self.site.store.layouts().await.map_err(internal)?.into_iter().find(|r| r.slot == slot);
        let content = content.and_then(|r| r.content);
        let reload = Self::url(&s.ctx, &[("layout", &key), ("area", &area)])?;
        let back = LayoutEditPage::url(&s.ctx, &[("layout", &key)])?;

        let rows = blocks::rows(content.as_ref());
        let fields = EditorContext::new(&self.site, reload.clone()).await?;
        let label = format!("{} · {label}", layout.label());
        let target = Target::Area { slot, label: label.clone(), content };
        let editor = Editor { site: self.site.clone(), target, reload };
        let tabs = editor.block_tabs(s, &rows, &fields).await?;

        let save = s.action("save").label("Save").color(Color::Primary).submit();
        let back = s.action("back").label("Back").url(back);
        let form = s
            .form("layoutEditor", (s.tabs().tabs(tabs), s.actions_row([back, save])))
            .record(blocks::record(&rows, &self.site.registries))
            .on_submit(move |ctx: FormSubmitCtx| {
                let editor = editor.clone();
                async move { editor.save(&ctx.data, None).await }
            });
        Ok(s.stack((s.heading(label), form)))
    }
}
