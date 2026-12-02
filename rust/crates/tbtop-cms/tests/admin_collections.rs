//! The Collections admin inside a panel: the "New" modal's fields go through their field
//! types like the entry editor's, and the `collection` field's picker sits under the panel's
//! prefix behind its sign-in.

mod support;

use laravel::testing::prelude::*;
use serde_json::json;
use support::{editor, find, language};
use tbtop_cms::prelude::*;
use tbtop_cms::store::{EntryRow, MemoryStore, PageRow};

#[derive(Default)]
struct Reviews;

impl Collection for Reviews {
    fn label(&self) -> &str {
        "Reviews"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("author"), pages("about"), link("more"), collection("seeAlso", "reviews")]
    }
}

fn entry(id: i64, title: &str, status: &str) -> EntryRow {
    EntryRow {
        id,
        collection: "reviews".into(),
        data: json!({ "author": title }).as_object().unwrap().clone(),
        title: title.into(),
        status: status.into(),
        ..EntryRow::default()
    }
}

/// The panel with a `reviews` collection.
async fn app() -> (laravel::Application, tbtop_cms::Site) {
    support::app(store(), |site| site.registries.collections.register("reviews", Reviews).unwrap()).await
}

fn store() -> MemoryStore {
    MemoryStore {
        languages: vec![language()].into(),
        pages: vec![PageRow {
            id: 5,
            page_type: "page".into(),
            status: "published".into(),
            name: Some(json!({ "en": "Services" })),
            ..PageRow::default()
        }]
        .into(),
        entries: vec![entry(1, "Bo", EntryRow::PUBLISHED), entry(2, "Cy", EntryRow::DRAFT)].into(),
        ..MemoryStore::default()
    }
}

#[tokio::test]
async fn the_new_entry_modal_offers_pages_like_the_editor() {
    let (app, site) = app().await;
    let page = app
        .get("/cp/cms/collections")
        .header("x-inertia", "true")
        .header("x-inertia-version", "1")
        .acting_as(&editor())
        .await;
    page.assert_ok();
    let modal =
        find(&page.json()["props"]["structure"], "form", "entryCreate_reviews").expect("the New Review form").clone();
    let more = find(&modal, "link", "more").expect("the link field");
    assert_eq!(more["options"]["searchEndpoint"], "/cp/cms/collections/select-options/more", "{more}");
    // The `collection` field's picker under the panel's own prefix.
    let see_also = modal.to_string();
    assert!(see_also.contains("\"searchEndpoint\":\"/cp/entry-search\""), "{see_also}");

    // The pages field answers from the collections page, as on the entry editor.
    for field in ["about", "more"] {
        let options = app
            .post(format!("/cp/cms/collections/select-options/{field}"))
            .acting_as(&editor())
            .json(json!({ "search": "Serv" }))
            .await;
        options.assert_ok();
        assert_eq!(options.json()["options"][0]["value"], "5", "{field}: {}", options.text());
        assert_eq!(options.json()["options"][0]["label"], "Services");
    }

    // The picked page is saved with the new entry.
    let saved = app
        .post("/cp/cms/collections/actions/entryCreateSave_reviews")
        .acting_as(&editor())
        .json(json!({
            "formName": "entryCreate_reviews",
            "payload": { "form": { "author": "Al", "about": ["5"], "status": "published" } },
        }))
        .await;
    saved.assert_ok();
    let entries = site.store.entries("reviews", true).await.unwrap();
    let al = entries.iter().find(|e| e.title == "Al").expect("the new entry");
    assert_eq!(al.data["about"], json!(["5"]), "{:?}", al.data);
}

#[tokio::test]
async fn the_entry_picker_is_under_the_panel_behind_its_sign_in() {
    let (app, _) = app().await;
    let body = json!({ "collection": "reviews", "search": "" });

    let guest = app.post("/cp/entry-search").header("accept", "application/json").json(body.clone()).await;
    guest.assert_status(401);
    assert!(!guest.text().contains("Cy"), "{}", guest.text());
    app.post("/admin/entry-search").json(body.clone()).await.assert_status(404);

    let signed_in = app.post("/cp/entry-search").acting_as(&editor()).json(body).await;
    signed_in.assert_ok();
    let options = signed_in.json()["options"].clone();
    assert_eq!(options.as_array().map(Vec::len), Some(2), "{options}");
}
