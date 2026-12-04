//! `cms:doctor`: runs the health checks and prints each result, exiting 1 on an error.

use laravel::console::{Console, command, escape_markup};
use laravel::container::Inject;

use super::HealthStatus;
use crate::lang;
use crate::site::Site;

/// Run the CMS health checks and report anything that needs attention.
#[command("cms:doctor")]
pub async fn doctor(
    /// The language of the report (en, uk).
    #[arg(long, default_value = "en")]
    locale: String,
    console: &mut Console,
    cms: Inject<Site>,
) -> laravel::Result<u8> {
    let report = cms.health(&[]).await;
    for result in &report.results {
        let (color, key) = match result.status {
            HealthStatus::Ok => ("green", "ok"),
            HealthStatus::Warning => ("yellow", "warning"),
            HealthStatus::Error => ("red", "error"),
        };
        let prefix = lang::t(&locale, &format!("health.console.{key}"));
        let line = format!("{}: {}", result.label(&locale), result.message(&locale));
        console.markup(format!("<fg={color}>[{}]</> {}", escape_markup(prefix), escape_markup(line)));
        if let Some(hint) = result.hint_text(&locale) {
            console.line(format!("  {hint}"));
        }
    }
    console.new_line();
    let counts = [HealthStatus::Ok, HealthStatus::Warning, HealthStatus::Error].map(|s| report.count(s).to_string());
    let summary = lang::t_with(
        &locale,
        "health.console.summary",
        &[("ok", &counts[0]), ("warnings", &counts[1]), ("errors", &counts[2])],
    );
    match report.has_errors() {
        true => console.error(summary),
        false => console.info(summary),
    }
    Ok(u8::from(report.has_errors()))
}
