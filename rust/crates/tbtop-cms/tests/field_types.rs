//! Field types: a host's own kind plugs in without touching the cms, and a value or a kind
//! the cms cannot resolve becomes null with a warning, never a broken block.

use std::io::Write;
use std::sync::{Arc, Mutex};

use pretty_assertions::assert_eq;
use serde::Deserialize;
use tbtop_admin::dsl::IntoNode;
use tbtop_cms::blocks::resolve_list;
use tbtop_cms::links::LinkValue;
use tbtop_cms::locale::Locales;
use tbtop_cms::page_refs::PageIds;
use tbtop_cms::prelude::*;
use tbtop_cms::registry::{Discover, Registries, RegistryError};
use tbtop_cms::store::MemoryStore;
use tbtop_cms::{Site, SiteConfig};

/// A host's own field kind: discovered by the attribute, `KIND` from the type name.
#[derive(Default)]
pub struct StarsField;

#[field_type]
impl FieldType for StarsField {
    type Stored = u64;
    type Prop = u64;

    fn field(s: &S, name: &str) -> FieldBuilder {
        s.slider(name).into()
    }

    async fn resolve(&self, value: Option<u64>, _: &FieldBuilder, _: &ResolveContext) -> Result<u64, ResolveError> {
        Ok(value.unwrap_or(0).min(5))
    }

    async fn editor(&self, field: FieldBuilder, ctx: &EditorContext) -> FieldBuilder {
        field.set("max", 5).set("hint", format!("{} locales", ctx.locales.len()))
    }
}

/// A struct-shaped stored value whose resolve can fail.
#[derive(Default)]
pub struct Price;

#[derive(Deserialize)]
pub struct Money {
    amount: i64,
    currency: String,
}

#[field_type(kind = "money")]
impl FieldType for Price {
    type Stored = Money;
    type Prop = String;

    fn field(s: &S, name: &str) -> FieldBuilder {
        s.keyvalue(name).into()
    }

    async fn resolve(
        &self,
        value: Option<Money>,
        _: &FieldBuilder,
        _: &ResolveContext,
    ) -> Result<String, ResolveError> {
        let money = value.ok_or_else(|| ResolveError::new("no price"))?;
        if money.amount < 0 {
            return Err(ResolveError::new("a negative price"));
        }
        Ok(format!("{} {}", money.amount, money.currency))
    }
}

struct Review;

impl Block for Review {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("title"), field::<StarsField>(s, "rating").label("Rating"), field::<Price>(s, "price")]
    }
}

/// Fields whose kind nobody resolves: an admin kind the rules do not know, and a cms
/// marker with no field type behind it.
struct Strange;

impl Block for Strange {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![
            s.text("title"),
            FieldBuilder::custom("hologram", "x"),
            FieldBuilder::from(s.text("y")).set("cmsField", "gallery")
        ]
    }
}

fn site() -> Site {
    let registries = Registries::default();
    registries.discover(&Discover::Crates(vec!["field_types".into()])).unwrap();
    registries.blocks.register("Review", Review).unwrap();
    registries.blocks.register("Strange", Strange).unwrap();
    Site { registries: Arc::new(registries), store: Arc::new(MemoryStore::default()), config: SiteConfig::default() }
}

async fn props(kind: &str, data: Value) -> Value {
    let site = site();
    let locales = Locales { locale: "en".into(), fallback: "en".into(), all: vec!["en".into()] };
    let ctx = ResolveContext::new(&site, locales, None, 0);
    let content = [json!({ "id": "b", "kind": kind, "data": data })];
    let blocks = resolve_list(&content, &ctx).await;
    assert_eq!(blocks.len(), 1, "the block renders");
    blocks[0].props.clone()
}

/// The warnings logged while `run` runs.
async fn logged<T>(run: impl Future<Output = T>) -> (T, String) {
    #[derive(Clone, Default)]
    struct Buffer(Arc<Mutex<Vec<u8>>>);
    impl Write for Buffer {
        fn write(&mut self, bytes: &[u8]) -> std::io::Result<usize> {
            self.0.lock().unwrap().extend_from_slice(bytes);
            Ok(bytes.len())
        }
        fn flush(&mut self) -> std::io::Result<()> {
            Ok(())
        }
    }
    let buffer = Buffer::default();
    let writer = buffer.clone();
    let subscriber = tracing_subscriber::fmt().with_writer(move || writer.clone()).with_ansi(false).finish();
    let _guard = tracing::subscriber::set_default(subscriber);
    let out = run.await;
    let text = String::from_utf8(buffer.0.lock().unwrap().clone()).unwrap();
    (out, text)
}

#[test]
fn the_kind_comes_from_the_type_name_or_the_attribute() {
    assert_eq!(StarsField::KIND, "stars");
    assert_eq!(Price::KIND, "money");
    assert!(site().registries.fields.has("stars"));
}

#[test]
fn a_field_of_a_type_is_its_builder_marked_with_the_kind() {
    let node = field::<StarsField>(&S::new(), "rating").label("Rating").into_node();
    assert_eq!(node.kind, "slider");
    assert_eq!(node.options["cmsField"], "stars");
    assert_eq!(node.options["label"], "Rating");
    assert!(link("cta").into_node().options.get("cmsField").is_none(), "a type on its own wire kind is not marked");
}

#[test]
fn a_kind_is_taken_once() {
    assert_eq!(
        site().registries.fields.register(StarsField),
        Err(RegistryError::Duplicate { what: "Field type", key: "stars".into() })
    );
}

#[tokio::test]
async fn a_host_field_kind_resolves_through_its_registered_resolver() {
    let props = props("Review", json!({ "title": "Nice", "rating": 9, "price": { "amount": 10, "currency": "UAH" } }));
    assert_eq!(props.await, json!({ "title": "Nice", "rating": 5, "price": "10 UAH" }));
}

#[tokio::test]
async fn a_value_of_the_wrong_shape_is_null_and_logged_and_the_other_fields_stay() {
    let (props, log) = logged(props("Review", json!({ "title": "Nice", "rating": "lots", "price": 12 }))).await;

    assert_eq!(props, json!({ "title": "Nice", "rating": null, "price": null }));
    assert!(log.contains("cms.field_value_invalid") && log.contains("field=\"rating\""), "{log}");
    assert!(log.contains("field=\"price\""), "{log}");
}

#[tokio::test]
async fn a_failed_resolve_is_null_and_logged() {
    let data = json!({ "title": "Nice", "rating": 3, "price": { "amount": -1, "currency": "UAH" } });
    let (props, log) = logged(props("Review", data)).await;

    assert_eq!(props, json!({ "title": "Nice", "rating": 3, "price": null }));
    assert!(log.contains("cms.field_resolve_failed") && log.contains("a negative price"), "{log}");
}

#[tokio::test]
async fn a_kind_nobody_resolves_is_null_and_logged() {
    let (props, log) = logged(props("Strange", json!({ "title": "Hi", "x": "beam", "y": "photo" }))).await;

    assert_eq!(props, json!({ "title": "Hi", "x": null, "y": null }));
    assert!(log.contains("kind=\"hologram\"") && log.contains("kind=\"gallery\""), "{log}");
}

#[tokio::test]
async fn the_editor_shows_a_field_as_its_type_wants() {
    let editor = EditorContext {
        site: site(),
        url: "/admin/cms/pages/7/edit".into(),
        locales: vec!["en".into(), "uk".into()],
        default_locale: "en".into(),
    };
    let s = S::new();

    let stars = editor.field(field::<StarsField>(&s, "rating")).await.into_node();
    let cta = editor.field(link("cta")).await.into_node();
    let plain = editor.field(s.text("title").into()).await.into_node();

    assert_eq!((stars.options["max"].clone(), stars.options["hint"].clone()), (json!(5), json!("2 locales")));
    assert_eq!(cta.options["searchEndpoint"], "/admin/cms/pages/7/edit/select-options/cta");
    assert!(plain.options.get("searchEndpoint").is_none());
}

#[test]
fn stored_pages_take_any_mix_of_ids() {
    let ids: PageIds = serde_json::from_value(json!(["2", 1, "1", 3, "x", -4, null, "01"])).unwrap();
    assert_eq!(ids, PageIds(vec![2, 1, 3]));
    let not_a_list: PageIds = serde_json::from_value(json!({ "a": 1 })).unwrap();
    assert_eq!(not_a_list, PageIds(vec![]));
}

#[test]
fn a_stored_link_label_is_a_string_or_a_locale_map() {
    let plain: LinkValue = serde_json::from_value(json!({ "type": "page", "page": 1, "label": "Go" })).unwrap();
    assert_eq!(plain.label("uk", "en").as_deref(), Some("Go"));
    let map: LinkValue =
        serde_json::from_value(json!({ "type": "page", "page": "1", "label": { "en": "Go", "uk": "Йди" } })).unwrap();
    assert_eq!(map.label("uk", "en").as_deref(), Some("Йди"));
    assert!(serde_json::from_value::<LinkValue>(json!({ "type": "ftp" })).is_err());
}
