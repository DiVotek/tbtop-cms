//! Site health: checks for common install and content mistakes, run by `cms:doctor` and
//! shown on the admin's Site health page. A port of PHP `Health` with the checks that apply
//! to the Rust port (no Blade, Composer, owner or scheduler checks yet). Messages are lang
//! keys rendered in the reader's locale, as in PHP.

mod checks;
mod command;

use std::panic::AssertUnwindSafe;

use futures::FutureExt;

pub use checks::defaults;
pub use command::doctor;

use crate::BoxFuture;
use crate::lang;
use crate::site::Site;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum HealthStatus {
    Ok,
    Warning,
    Error,
}

impl HealthStatus {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::Ok => "ok",
            Self::Warning => "warning",
            Self::Error => "error",
        }
    }
}

/// A check's outcome. Keys are relative to `health.checks.{check}.` unless they start with
/// `health.`; values fill `:name` placeholders when rendered.
#[derive(Clone, Debug, PartialEq)]
pub struct CheckResult {
    pub check: String,
    pub status: HealthStatus,
    message: String,
    message_replace: Vec<(String, String)>,
    hint: Option<String>,
    hint_replace: Vec<(String, String)>,
    /// Hint keys rendered in the reader's locale and joined into `:details`.
    hint_parts: Vec<String>,
}

impl CheckResult {
    /// `message` is the key under the check (`"ok"`, `"present"`).
    pub fn new(check: &str, status: HealthStatus, message: &str) -> Self {
        Self {
            check: check.to_string(),
            status,
            message: message.to_string(),
            message_replace: Vec::new(),
            hint: None,
            hint_replace: Vec::new(),
            hint_parts: Vec::new(),
        }
    }

    pub fn ok(check: &str) -> Self {
        Self::new(check, HealthStatus::Ok, "ok")
    }

    #[must_use]
    pub fn with(mut self, name: &str, value: impl Into<String>) -> Self {
        let value = value.into();
        self.hint_replace.push((name.to_string(), value.clone()));
        self.message_replace.push((name.to_string(), value));
        self
    }

    /// The hint's key under the check (`"hints.present"`).
    #[must_use]
    pub fn hint(mut self, key: &str) -> Self {
        self.hint = Some(key.to_string());
        self
    }

    /// A hint made of several lines (`hints.combined` = `:details`), each a key under the
    /// check, rendered in the reader's locale.
    #[must_use]
    pub fn hint_lines(mut self, keys: &[&str]) -> Self {
        self.hint = Some("hints.combined".to_string());
        self.hint_parts = keys.iter().map(|k| (*k).to_string()).collect();
        self
    }

    fn key(&self, key: &str) -> String {
        match key.starts_with("health.") {
            true => key.to_string(),
            false => format!("health.checks.{}.{key}", self.check),
        }
    }

    pub fn label(&self, locale: &str) -> String {
        lang::t(locale, &self.key("label"))
    }

    pub fn message(&self, locale: &str) -> String {
        render(locale, &self.key(&self.message), &self.message_replace)
    }

    pub fn hint_text(&self, locale: &str) -> Option<String> {
        let key = self.hint.as_ref()?;
        let mut replace = self.hint_replace.clone();
        if !self.hint_parts.is_empty() {
            let lines: Vec<String> = self.hint_parts.iter().map(|k| lang::t(locale, &self.key(k))).collect();
            replace.push(("details".to_string(), lines.join(" ")));
        }
        Some(render(locale, &self.key(key), &replace))
    }
}

fn render(locale: &str, key: &str, replace: &[(String, String)]) -> String {
    let pairs: Vec<(&str, &str)> = replace.iter().map(|(k, v)| (k.as_str(), v.as_str())).collect();
    lang::t_with(locale, key, &pairs)
}

/// One diagnostic. A check that cannot finish returns an Error result saying why; a panic
/// or store error becomes the runner's generic Error, so one broken check never hides the
/// others.
pub trait HealthCheck: Send + Sync {
    /// Stable and unique (`"robots_txt"`); its strings live under `health.checks.{id}`.
    fn id(&self) -> &str;
    fn run<'a>(&'a self, site: &'a Site) -> BoxFuture<'a, Result<CheckResult, crate::site::SiteError>>;
}

/// Every check's result, in order.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct HealthReport {
    pub results: Vec<CheckResult>,
}

impl HealthReport {
    pub fn count(&self, status: HealthStatus) -> usize {
        self.results.iter().filter(|r| r.status == status).count()
    }

    pub fn has_errors(&self) -> bool {
        self.count(HealthStatus::Error) > 0
    }

    /// What `cms:doctor` exits with: 1 on an error, else 0 (warnings pass, as in PHP).
    pub fn exit_code(&self) -> i32 {
        i32::from(self.has_errors())
    }
}

impl Site {
    /// Runs [`defaults`] plus `extra` (a host's own checks).
    pub async fn health(&self, extra: &[Box<dyn HealthCheck>]) -> HealthReport {
        let built_in = defaults();
        let mut results = Vec::new();
        for check in built_in.iter().chain(extra) {
            results.push(run_one(self, check.as_ref()).await);
        }
        HealthReport { results }
    }
}

async fn run_one(site: &Site, check: &dyn HealthCheck) -> CheckResult {
    let failed = |error: String| {
        CheckResult::new(check.id(), HealthStatus::Error, "health.runner.threw")
            .with("error", error)
            .hint("health.runner.threw_hint")
    };
    match AssertUnwindSafe(check.run(site)).catch_unwind().await {
        Ok(Ok(result)) => result,
        Ok(Err(e)) => failed(e.to_string()),
        Err(panic) => {
            let text = panic
                .downcast_ref::<&str>()
                .map(|s| (*s).to_string())
                .or_else(|| panic.downcast_ref::<String>().cloned())
                .unwrap_or_else(|| "panic".into());
            failed(text)
        }
    }
}
