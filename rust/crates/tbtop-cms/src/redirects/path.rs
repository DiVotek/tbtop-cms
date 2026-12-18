//! How redirect paths are compared and classified.

/// Browsers fold `\` into `/`, so `\\evil.example` is as external as `//evil.example`.
pub(crate) fn is_external(target: &str) -> bool {
    let target = target.replace('\\', "/");
    target.starts_with("http://") || target.starts_with("https://") || target.starts_with("//")
}

/// Paths are stored without leading or trailing slashes; the home page is `""`.
/// Backslashes go too: a stored `\evil.example` would answer with an external Location.
pub(crate) fn normalize(path: &str) -> String {
    path.trim_matches(['/', '\\']).to_string()
}

/// The scheme and lower-cased host of an absolute URL (`//host` has no scheme).
pub(super) fn scheme_and_host(url: &str) -> (Option<&str>, Option<String>) {
    let (scheme, rest) = match url.split_once("://") {
        Some((scheme, rest)) => (Some(scheme), rest),
        None => (None, url.trim_start_matches('/')),
    };
    let authority = rest.split(['/', '?', '#']).next().unwrap_or_default();
    let host_port = authority.rsplit_once('@').map_or(authority, |(_, host)| host);
    let host = host_port.split(':').next().unwrap_or_default().to_lowercase();
    (scheme, (!host.is_empty()).then_some(host))
}
