//! A page's slugs and paths per frontend locale, written after each save. A port of the part
//! of PHP `PageSlugWriter` a page write runs: a slug from the author's override or the name,
//! a numbered suffix when the path is taken, and the children's paths moved along.
//!
//! Not ported: the automatic redirect from the old path (PHP's `PageSlug` model events).

use laravel::str::Str;

use crate::site::{Site, SiteError};
use crate::store::{PageRow, SlugRow};

const MAX: usize = 120;

/// `Str::slug` over the ASCII transliteration, at most 120 characters.
pub(crate) fn slugify(text: &str) -> String {
    let slug = text.ascii().slug();
    let cut: String = slug.chars().take(MAX).collect();
    cut.trim_end_matches('-').to_string()
}

fn join(parent: &str, slug: &str) -> String {
    match (parent.is_empty(), slug.is_empty()) {
        (true, _) => slug.to_string(),
        (_, true) => parent.to_string(),
        _ => format!("{parent}/{slug}"),
    }
}

impl Site {
    /// Writes `page`'s slug in every frontend locale; `overrides` are author-chosen slugs by
    /// locale. Returns whether a row changed (the children's paths then follow).
    pub(crate) async fn sync_slugs(
        &self,
        page: &PageRow,
        overrides: &[(String, String)],
        frontend: &[String],
        default: &str,
        now: i64,
    ) -> Result<bool, SiteError> {
        let stored = self.store.slugs(&[page.id]).await?;
        let parents = match page.parent_id {
            Some(parent) => self.store.slugs(&[parent]).await?,
            None => Vec::new(),
        };
        let mut changed = false;
        for locale in frontend {
            let existing = stored.iter().find(|s| s.locale == *locale);
            let custom = overrides.iter().find(|(l, _)| l == locale).map(|(_, s)| slugify(s)).unwrap_or_default();
            let base = if !custom.is_empty() && !page.is_home() {
                custom
            } else if let Some(existing) = existing {
                existing.slug.clone()
            } else {
                slug_base(page, locale, default)
            };
            let parent = parents.iter().find(|s| s.locale == *locale).map(|s| s.path.as_str()).unwrap_or("");
            if self.write_slug(page.id, locale, &base, parent, existing, now).await? {
                changed = true;
            }
        }
        if changed {
            self.move_children(page.id, frontend, now).await?;
        }
        Ok(changed)
    }

    /// Re-paths the pages under `parent_id` (their slugs kept), level by level.
    async fn move_children(&self, parent_id: i64, frontend: &[String], now: i64) -> Result<(), SiteError> {
        let mut parents = vec![parent_id];
        while let Some(parent) = parents.pop() {
            let parent_slugs = self.store.slugs(&[parent]).await?;
            for child in self.store.children(parent).await? {
                let stored = self.store.slugs(&[child.id]).await?;
                let mut changed = false;
                for locale in frontend {
                    let existing = stored.iter().find(|s| s.locale == *locale);
                    let base = existing.map_or_else(|| slug_base(&child, locale, ""), |s| s.slug.clone());
                    let path = parent_slugs.iter().find(|s| s.locale == *locale).map(|s| s.path.as_str()).unwrap_or("");
                    changed |= self.write_slug(child.id, locale, &base, path, existing, now).await?;
                }
                if changed {
                    parents.push(child.id);
                }
            }
        }
        Ok(())
    }

    /// Writes `base` under `parent`, numbered (`-2`, `-3`, …) when another page holds the
    /// path; `false` when the row already says so.
    async fn write_slug(
        &self,
        page_id: i64,
        locale: &str,
        base: &str,
        parent: &str,
        existing: Option<&SlugRow>,
        now: i64,
    ) -> Result<bool, SiteError> {
        let mut slug = base.to_string();
        let mut suffix = 2;
        loop {
            let path = join(parent, &slug);
            let holder = self.store.page_id_by_path(locale, &path).await?;
            if holder.is_none_or(|holder| holder == page_id) {
                if existing.is_some_and(|e| e.slug == slug && e.path == path) {
                    return Ok(false);
                }
                let row = SlugRow { page_id, locale: locale.into(), slug, path };
                self.store.save_slug(&row, now).await?;
                return Ok(true);
            }
            slug = format!("{base}-{suffix}");
            suffix += 1;
        }
    }
}

/// The slug a page's name gives it in `locale` (else in the default locale); `page-{id}`
/// when the name gives none, empty for the home page.
fn slug_base(page: &PageRow, locale: &str, default: &str) -> String {
    if page.is_home() {
        return String::new();
    }
    let names = page.translations("name");
    let filled = |l: &str| names.get(l).and_then(|v| v.as_str()).filter(|n| !n.is_empty()).map(str::to_string);
    let slug = slugify(&filled(locale).or_else(|| filled(default)).unwrap_or_default());
    if slug.is_empty() { format!("page-{}", page.id) } else { slug }
}

#[cfg(test)]
mod tests {
    use super::slugify;

    #[test]
    fn transliterates_before_slugging() {
        assert_eq!(slugify("Третій допис"), "tretii-dopis");
        assert_eq!(slugify("Third post!"), "third-post");
        assert_eq!(slugify("a@b_c"), "a-at-b-c");
    }
}
