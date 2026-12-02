//! `cargo run -p tbtop-cms-spike -- migrate --force`, `-- golden:seed landing`, then
//! `-- serve`: the landing page at `/about-us` and `/uk/pro-nas`, the pages table at
//! `/admin/cms/pages`.

use std::process::ExitCode;
use std::sync::Arc;

use laravel::console::{Console, command};
use laravel::db::{self, Values};
use laravel::prelude::*;
use serde_json::Value;
use tbtop_admin::prelude::{PanelConfig, TabletopAdmin, TabletopServiceProvider};
use tbtop_cms::admin::{CmsDriver, PagesIndexPage};
use tbtop_cms::{CmsServiceProvider, SiteConfig};

// Link the host's blocks, page types and layouts.
use tbtop_cms_spike as _;

fn main() -> ExitCode {
    let base_url = std::env::var("APP_URL").unwrap_or_else(|_| "http://localhost:8000".into());
    let cms = CmsServiceProvider::new(SiteConfig { base_url, ..SiteConfig::default() });
    let admin = TabletopAdmin::in_memory(PanelConfig::new("admin", "/admin").brand_name("tbtop cms · rust spike"))
        .driver(Arc::new(CmsDriver::new("en", None)))
        .page(PagesIndexPage);

    Application::configure()
        .with_providers(move |providers| {
            providers.add(TabletopServiceProvider::new(admin));
            providers.add(cms);
            providers.add(HostProvider);
        })
        .run()
}

/// Laravel discovers `#[command]`s by itself only in a crate named `app`.
struct HostProvider;

impl laravel::foundation::ServiceProvider for HostProvider {
    fn register(&self, app: &mut laravel::container::Registrar) {
        app.discover(env!("CARGO_CRATE_NAME"));
    }
}

/// Load a PHP golden scenario's `input.json` rows into the database (tables emptied first).
#[command("golden:seed")]
pub async fn golden_seed(
    /// Scenario folder under tests/Golden/fixtures, e.g. `landing`.
    scenario: String,
    console: &mut Console,
) -> laravel::Result<()> {
    let path = format!("{}/../../../tests/Golden/fixtures/{scenario}/input.json", env!("CARGO_MANIFEST_DIR"));
    let input: Value = serde_json::from_str(&std::fs::read_to_string(&path)?)?;
    let tables = input["tables"].as_object().cloned().unwrap_or_default();
    for table in ["tbtop_languages", "tbtop_pages", "tbtop_page_slugs", "tbtop_layouts", "tbtop_settings"] {
        db::table(table).delete().await?;
        for row in tables.get(table).and_then(Value::as_array).into_iter().flatten() {
            let mut values = Values::new();
            for (column, value) in row.as_object().into_iter().flatten() {
                values = match value {
                    Value::String(s) => values.set(column, s.clone()),
                    Value::Number(n) if n.is_i64() => values.set(column, n.as_i64().unwrap_or_default()),
                    Value::Number(n) => values.set(column, n.as_f64().unwrap_or_default()),
                    Value::Bool(b) => values.set(column, *b),
                    _ => values.set(column, Option::<String>::None),
                };
            }
            db::table(table).insert(values).await?;
        }
        console.info(format!("{table}: seeded"));
    }
    Ok(())
}
