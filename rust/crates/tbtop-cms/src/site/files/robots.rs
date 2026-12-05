//! `robots.txt`. A port of PHP `RobotsTxt` with the stock disallow list (`/admin`, `/login`);
//! `seo.robots.disallow` config and host extensions are not ported.

use super::super::{Discovery, Site};

/// Directives the cms writes itself; a custom line claiming one is dropped.
const OWNED: [&str; 5] = ["user-agent", "allow", "disallow", "sitemap", "content-signal"];
const DISALLOW: [&str; 2] = ["/admin", "/login"];

impl Site {
    pub(super) fn robots_txt(&self, discovery: &Discovery) -> String {
        let mut lines: Vec<String> = vec!["User-agent: *".into()];
        if discovery.indexing {
            lines.push("Allow: /".into());
            lines.extend(DISALLOW.iter().map(|path| format!("Disallow: {path}")));
            lines.extend(discovery.signals.iter().map(|value| format!("Content-Signal: {value}")));
        } else {
            lines.push("Disallow: /".into());
        }
        lines.extend(custom_lines(discovery.robots_extra.as_deref().unwrap_or_default()));
        if discovery.indexing {
            lines.push(String::new());
            lines.push(format!("Sitemap: {}", self.absolute("/sitemap.xml")));
        }
        lines.push(String::new());
        lines.join("\n")
    }
}

/// The editor's own lines, without ones that claim an owned directive.
fn custom_lines(raw: &str) -> Vec<String> {
    raw.trim()
        .lines()
        .map(str::trim_end)
        .filter(|line| !line.trim().is_empty())
        .filter(|line| line.trim().starts_with('#') || !claims_owned(line))
        .map(str::to_string)
        .collect()
}

fn claims_owned(line: &str) -> bool {
    let directive = line.split(':').next().unwrap_or_default().trim().to_lowercase();
    OWNED.contains(&directive.as_str())
}
