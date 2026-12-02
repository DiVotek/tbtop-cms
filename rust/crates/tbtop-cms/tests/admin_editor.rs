//! The page editor's block tabs and the Layouts index, through the panel.

mod support;

use laravel::testing::prelude::*;
use serde_json::{Value, json};
use support::{editor, find, language};
use tbtop_cms::prelude::*;
use tbtop_cms::store::{MemoryStore, PageRow};

struct Note;

impl Block for Note {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("text")]
    }
}

struct Promo;

impl Layout for Promo {
    fn label(&self) -> &str {
        "Promo"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("tagline"), blocks("banner"), blocks("aside")]
    }
}

fn store() -> MemoryStore {
    let content = json!([
        { "id": "inline", "kind": "note", "active": true, "sort": 0, "data": { "text": "Hi" } },
        { "id": "gone", "kind": "note", "active": true, "sort": 1, "shared": 99 },
    ]);
    MemoryStore {
        languages: vec![language()].into(),
        pages: vec![PageRow {
            id: 5,
            page_type: "page".into(),
            status: "published".into(),
            name: Some(json!({ "en": "Services" })),
            content: Some(content),
            ..PageRow::default()
        }]
        .into(),
        ..MemoryStore::default()
    }
}

async fn app() -> (laravel::Application, tbtop_cms::Site) {
    support::app(store(), |site| {
        site.registries.blocks.register("note", Note).unwrap();
        site.registries.layouts.register("promo", Promo).unwrap();
    })
    .await
}

async fn structure(app: &laravel::Application, url: &str) -> Value {
    let page = app.get(url).header("x-inertia", "true").header("x-inertia-version", "1").acting_as(&editor()).await;
    page.assert_ok();
    page.json()["props"]["structure"].clone()
}

/// The tab panel named `name` (`{name, label, body}`) under `node`.
fn tab<'a>(node: &'a Value, name: &str) -> Option<&'a Value> {
    if node["name"] == name && node.get("body").is_some() {
        return Some(node);
    }
    match node {
        Value::Array(items) => items.iter().find_map(|n| tab(n, name)),
        Value::Object(map) => map.values().find_map(|n| tab(n, name)),
        _ => None,
    }
}

#[tokio::test]
async fn a_reference_to_a_deleted_shared_block_gets_a_tab_that_can_only_remove_it() {
    let (app, site) = app().await;
    let tree = structure(&app, "/cp/cms/pages/5/edit").await;
    let tab = tab(&tree, "block_gone_tab").unwrap_or_else(|| panic!("{tree}")).clone();
    assert_eq!(tab["label"], "Shared block is missing", "{tab}");
    let body = tab.to_string();
    assert!(body.contains("removeBlock_gone"), "{body}");
    for other in ["shareBlock_gone", "detachShared_gone", "block_gone_active"] {
        assert!(!body.contains(other), "{other} in {body}");
    }

    // Remove drops the row and keeps the inline block.
    app.post("/cp/cms/pages/5/edit/actions/removeBlock_gone")
        .acting_as(&editor())
        .json(json!({ "payload": { "form": {} } }))
        .await
        .assert_ok();
    let page = site.store.page(5).await.unwrap().expect("the page");
    let ids: Vec<_> = page.content.unwrap().as_array().unwrap().iter().map(|r| r["id"].clone()).collect();
    assert_eq!(ids, [json!("inline")]);
}

#[tokio::test]
async fn make_shared_confirms_in_the_primary_color() {
    let (app, _) = app().await;
    let tree = structure(&app, "/cp/cms/pages/5/edit").await;
    let share = find(&tree, "action", "shareBlock_inline").expect("the Make shared action");
    assert_eq!(share["options"]["color"], "primary", "{share}");
    assert!(share["options"]["confirm"].is_object(), "{share}");
}

#[tokio::test]
async fn layouts_are_listed_in_a_table_that_opens_each_layout() {
    let (app, site) = app().await;
    site.store
        .save_layout("promo.banner", tbtop_cms::store::LayoutWrite::Content(json!([])), 1_764_000_000)
        .await
        .unwrap();
    let tree = structure(&app, "/cp/cms/layouts").await;
    assert!(find(&tree, "table", "layouts").is_some(), "{tree}");

    let res = app.get("/cp/cms/layouts/tables/layouts").acting_as(&editor()).await;
    res.assert_ok();
    let rows = res.json()["data"]["data"].clone();
    let promo = rows.as_array().unwrap().iter().find(|r| r["label"] == "Promo").expect("the Promo row").clone();
    assert_eq!(promo["areas"], json!(2), "{promo}");
    assert_eq!(promo["used_by"], "No page type uses it yet", "{promo}");
    assert_eq!(promo["updated_at"], "2025-11-24 16:00", "{promo}");
    assert_eq!(promo["_recordUrl"], "/cp/cms/layouts/promo", "{promo}");
}

#[tokio::test]
async fn the_panel_speaks_the_admins_locale() {
    let (app, _) = app().await;
    let text = |tree: &Value| tree.to_string();
    let en = text(&structure(&app, "/cp/cms/redirects").await);
    assert!(en.contains("Redirects from old URLs"), "{en}");
    let uk = text(&structure(&app, "/cp/cms/redirects?locale=uk").await);
    assert!(uk.contains("Перенаправлення зі старих URL"), "{uk}");
    assert!(uk.contains("Створіть перше перенаправлення"), "PHP's own uk strings: {uk}");
    let editor = text(&structure(&app, "/cp/cms/pages/5/edit?locale=uk").await);
    assert!(editor.contains("+ Додати блок"), "{editor}");
}
