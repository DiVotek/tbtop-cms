use laravel::db::{self, Values, seeder};
use serde_json::Value;

const TABLES: [&str; 5] = ["tbtop_languages", "tbtop_pages", "tbtop_page_slugs", "tbtop_layouts", "tbtop_settings"];

/// The golden `landing` rows (two languages, a landing page with blocks, the promo layout),
/// then the panel's admin.
/// It empties the cms tables first, so it runs only in the local and testing environments.
#[seeder(default)]
pub async fn database() -> laravel::Result<()> {
    let env = &laravel::config().app.env;
    if !env.is_local() && env.as_str() != "testing" {
        return Err(laravel::Error::msg(format!(
            "the demo seeder replaces all cms content; refusing in `{}`",
            env.as_str()
        )));
    }
    let path = concat!(env!("CARGO_MANIFEST_DIR"), "/../tests/Golden/fixtures/landing/input.json");
    let input: Value = serde_json::from_str(&std::fs::read_to_string(path)?)?;
    for table in TABLES {
        db::table(table).delete().await?;
        for row in input["tables"][table].as_array().into_iter().flatten() {
            db::table(table).insert(values(row)).await?;
        }
    }
    super::users().await
}

fn values(row: &Value) -> Values {
    let mut values = Values::new();
    for (column, value) in row.as_object().into_iter().flatten() {
        values = match value {
            Value::String(s) => values.set(column, s.clone()),
            Value::Number(n) if n.is_i64() => values.set(column, n.as_i64()),
            Value::Number(n) => values.set(column, n.as_f64()),
            Value::Bool(b) => values.set(column, *b),
            Value::Null => values.set(column, Option::<String>::None),
            // A JSON column given as a value, not as its encoded string: store it encoded.
            Value::Array(_) | Value::Object(_) => values.set(column, value.to_string()),
        };
    }
    values
}
