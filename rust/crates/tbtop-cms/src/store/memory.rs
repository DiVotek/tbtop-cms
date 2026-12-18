use std::collections::HashMap;
use std::sync::RwLock;

use async_trait::async_trait;

use super::{
    ApiTokenRow, BellRow, Claim, ContentStore, EntryRow, LanguageRow, LayoutRow, LayoutWrite, MediaRow, NotFoundFilter,
    NotFoundHit, NotFoundRow, NotificationLogRow, PageChanges, PageRow, PageScan, ProfileRow, RedirectRow,
    SharedBlockRow, SharedPlacement, SlugRow, StoreError, SubmissionChange, SubmissionRow, shared_refs,
};

/// Rows held in memory: a parity fixture's database, or a test's.
#[derive(Debug, Default)]
pub struct MemoryStore {
    pub languages: RwLock<Vec<LanguageRow>>,
    pub pages: RwLock<Vec<PageRow>>,
    pub page_slugs: RwLock<Vec<SlugRow>>,
    pub layouts: RwLock<Vec<LayoutRow>>,
    pub redirects: RwLock<Vec<RedirectRow>>,
    pub settings: RwLock<Vec<(String, Option<String>)>>,
    pub submissions: RwLock<Vec<SubmissionRow>>,
    pub notification_log: RwLock<Vec<NotificationLogRow>>,
    pub bells: RwLock<Vec<BellRow>>,
    pub api_tokens: RwLock<Vec<ApiTokenRow>>,
    pub media: RwLock<Vec<MediaRow>>,
    pub entries: RwLock<Vec<EntryRow>>,
    pub not_found: RwLock<Vec<NotFoundRow>>,
    pub shared_blocks: RwLock<Vec<SharedBlockRow>>,
    pub profiles: RwLock<Vec<ProfileRow>>,
}

/// A redirect from the row's path in its locale, or in every locale.
fn has_redirect(redirects: &[RedirectRow], row: &NotFoundRow) -> bool {
    redirects.iter().any(|r| r.from_path == row.path && r.locale.as_deref().is_none_or(|l| l == row.locale))
}

/// A bell entry `user` sees: theirs, or a panel-wide one.
fn sees(row: &BellRow, user: Option<&str>) -> bool {
    row.user_id.is_none() || row.user_id.as_deref() == user
}

impl MemoryStore {
    fn find(&self, matches: impl Fn(&PageRow) -> bool) -> Option<PageRow> {
        self.pages.read().expect("pages lock").iter().find(|p| matches(p)).cloned()
    }
}

#[async_trait]
impl ContentStore for MemoryStore {
    async fn languages(&self) -> Result<Vec<LanguageRow>, StoreError> {
        Ok(self.languages.read().expect("languages lock").clone())
    }

    async fn insert_language(&self, row: &LanguageRow, _: i64, _: i64) -> Result<bool, StoreError> {
        let mut languages = self.languages.write().expect("languages lock");
        if languages.iter().any(|l| l.locale == row.locale) {
            return Ok(false);
        }
        languages.push(row.clone());
        Ok(true)
    }

    async fn page_id_by_path(&self, locale: &str, path: &str) -> Result<Option<i64>, StoreError> {
        Ok(self
            .page_slugs
            .read()
            .expect("slugs lock")
            .iter()
            .find(|s| s.locale == locale && s.path == path)
            .map(|s| s.page_id))
    }

    async fn page(&self, id: i64) -> Result<Option<PageRow>, StoreError> {
        Ok(self.find(|p| p.id == id))
    }

    async fn pages(&self, ids: &[i64]) -> Result<Vec<PageRow>, StoreError> {
        Ok(self.pages.read().expect("pages lock").iter().filter(|p| ids.contains(&p.id)).cloned().collect())
    }

    async fn search_pages(&self, term: &str, limit: u64) -> Result<Vec<PageRow>, StoreError> {
        let term = term.to_lowercase();
        let pages = self.pages.read().expect("pages lock");
        let named = |p: &&PageRow| p.name.as_ref().is_some_and(|n| n.to_string().to_lowercase().contains(&term));
        Ok(pages.iter().filter(named).take(limit as usize).cloned().collect())
    }

    async fn children(&self, parent_id: i64) -> Result<Vec<PageRow>, StoreError> {
        let mut children: Vec<PageRow> =
            self.pages.read().expect("pages lock").iter().filter(|p| p.parent_id == Some(parent_id)).cloned().collect();
        children.sort_by_key(|p| (p.sort_order, p.id));
        Ok(children)
    }

    async fn indexable_pages(&self, now: i64) -> Result<Vec<PageRow>, StoreError> {
        let pages = self.pages.read().expect("pages lock");
        let mut listed: Vec<PageRow> =
            pages.iter().filter(|p| p.is_live(now) && p.is_indexable != Some(false)).cloned().collect();
        listed.sort_by_key(|p| p.id);
        Ok(listed)
    }

    async fn page_by_system_key(&self, key: &str) -> Result<Option<PageRow>, StoreError> {
        Ok(self.find(|p| p.system_key.as_deref() == Some(key)))
    }

    async fn paths(&self, locale: &str, ids: &[i64]) -> Result<HashMap<i64, String>, StoreError> {
        let slugs = self.page_slugs.read().expect("slugs lock");
        Ok(slugs
            .iter()
            .filter(|s| s.locale == locale && ids.contains(&s.page_id))
            .map(|s| (s.page_id, s.path.clone()))
            .collect())
    }

    async fn redirect(&self, from: &str, locale: Option<&str>) -> Result<Option<RedirectRow>, StoreError> {
        let redirects = self.redirects.read().expect("redirects lock");
        Ok(redirects.iter().find(|r| r.from_path == from && r.locale.as_deref() == locale).cloned())
    }

    async fn layouts(&self) -> Result<Vec<LayoutRow>, StoreError> {
        Ok(self.layouts.read().expect("layouts lock").clone())
    }

    async fn save_layout(&self, slot: &str, write: LayoutWrite, now: i64) -> Result<(), StoreError> {
        let mut layouts = self.layouts.write().expect("layouts lock");
        let index = match layouts.iter().position(|l| l.slot == slot) {
            Some(index) => index,
            None => {
                layouts.push(LayoutRow { slot: slot.to_string(), ..LayoutRow::default() });
                layouts.len() - 1
            }
        };
        match write {
            LayoutWrite::Content(content) => layouts[index].content = Some(content),
            LayoutWrite::Data(data) => layouts[index].data = Some(data),
        }
        layouts[index].updated_at = Some(now);
        Ok(())
    }

    async fn settings(&self) -> Result<Vec<(String, Option<String>)>, StoreError> {
        Ok(self.settings.read().expect("settings lock").clone())
    }

    async fn save_page(&self, id: i64, changes: &PageChanges, now: i64) -> Result<(), StoreError> {
        let mut pages = self.pages.write().expect("pages lock");
        let page = pages.iter_mut().find(|p| p.id == id).ok_or_else(|| StoreError(format!("no page {id}")))?;
        page.name = Some(changes.name.clone());
        page.title = Some(changes.title.clone());
        page.heading = Some(changes.heading.clone());
        page.summary = Some(changes.summary.clone());
        page.status = changes.status.clone();
        page.fields = Some(changes.fields.clone());
        page.seo = Some(changes.seo.clone());
        page.content = Some(changes.content.clone());
        page.image = changes.image.clone();
        page.updated_at = Some(now);
        Ok(())
    }

    async fn slugs(&self, page_ids: &[i64]) -> Result<Vec<SlugRow>, StoreError> {
        let slugs = self.page_slugs.read().expect("slugs lock");
        Ok(slugs.iter().filter(|s| page_ids.contains(&s.page_id)).cloned().collect())
    }

    async fn save_slug(&self, row: &SlugRow, _now: i64) -> Result<(), StoreError> {
        let mut slugs = self.page_slugs.write().expect("slugs lock");
        if slugs.iter().any(|s| s.locale == row.locale && s.path == row.path && s.page_id != row.page_id) {
            return Err(StoreError(format!("path [{}] is taken in [{}]", row.path, row.locale)));
        }
        match slugs.iter_mut().find(|s| s.page_id == row.page_id && s.locale == row.locale) {
            Some(stored) => *stored = row.clone(),
            None => slugs.push(row.clone()),
        }
        Ok(())
    }

    async fn insert_page(&self, row: &PageRow, now: i64) -> Result<i64, StoreError> {
        let mut pages = self.pages.write().expect("pages lock");
        let id = pages.iter().map(|p| p.id).max().unwrap_or(0) + 1;
        pages.push(PageRow { id, created_at: Some(now), updated_at: Some(now), ..row.clone() });
        Ok(id)
    }

    async fn update_page(&self, row: &PageRow, now: i64) -> Result<(), StoreError> {
        let mut pages = self.pages.write().expect("pages lock");
        let page =
            pages.iter_mut().find(|p| p.id == row.id).ok_or_else(|| StoreError(format!("no page {}", row.id)))?;
        *page = PageRow {
            page_type: page.page_type.clone(),
            is_system: page.is_system,
            system_key: page.system_key.clone(),
            created_at: page.created_at,
            updated_at: Some(now),
            ..row.clone()
        };
        Ok(())
    }

    async fn delete_page(&self, id: i64, _now: i64) -> Result<(), StoreError> {
        self.pages.write().expect("pages lock").retain(|p| p.id != id);
        self.page_slugs.write().expect("slugs lock").retain(|s| s.page_id != id);
        Ok(())
    }

    async fn entries(&self, collection: &str, drafts: bool) -> Result<Vec<EntryRow>, StoreError> {
        let entries = self.entries.read().expect("entries lock");
        let mut found: Vec<EntryRow> =
            entries.iter().filter(|e| e.collection == collection && (drafts || e.is_published())).cloned().collect();
        found.sort_by_key(|e| (e.sort_order, e.id));
        Ok(found)
    }

    async fn entry(&self, id: i64) -> Result<Option<EntryRow>, StoreError> {
        Ok(self.entries.read().expect("entries lock").iter().find(|e| e.id == id).cloned())
    }

    async fn search_entries(&self, collection: &str, term: &str, limit: u64) -> Result<Vec<EntryRow>, StoreError> {
        let term = term.to_lowercase();
        let mut found = self.entries(collection, true).await?;
        found.retain(|e| e.title.to_lowercase().contains(&term));
        found.truncate(limit as usize);
        Ok(found)
    }

    async fn insert_entry(&self, row: &EntryRow, now: i64) -> Result<i64, StoreError> {
        let mut entries = self.entries.write().expect("entries lock");
        let id = entries.iter().map(|e| e.id).max().unwrap_or(0) + 1;
        let last = entries.iter().filter(|e| e.collection == row.collection).map(|e| e.sort_order).max();
        let sort_order = last.map_or(0, |s| s + 1);
        entries.push(EntryRow { id, sort_order, lock_version: 0, updated_at: Some(now), ..row.clone() });
        Ok(id)
    }

    async fn update_entry(&self, row: &EntryRow, now: i64) -> Result<bool, StoreError> {
        let mut entries = self.entries.write().expect("entries lock");
        let Some(entry) = entries.iter_mut().find(|e| e.id == row.id && e.lock_version == row.lock_version) else {
            return Ok(false);
        };
        entry.data = row.data.clone();
        entry.title = row.title.clone();
        entry.status = row.status.clone();
        entry.lock_version += 1;
        entry.updated_at = Some(now);
        Ok(true)
    }

    async fn delete_entry(&self, id: i64) -> Result<(), StoreError> {
        self.entries.write().expect("entries lock").retain(|e| e.id != id);
        Ok(())
    }

    async fn media(&self, ids: &[i64]) -> Result<Vec<MediaRow>, StoreError> {
        Ok(self.media.read().expect("media lock").iter().filter(|m| ids.contains(&m.id)).cloned().collect())
    }

    async fn api_token(&self, id: i64) -> Result<Option<ApiTokenRow>, StoreError> {
        Ok(self.api_tokens.read().expect("tokens lock").iter().find(|t| t.id == id).cloned())
    }

    async fn insert_api_token(&self, row: &ApiTokenRow, _now: i64) -> Result<i64, StoreError> {
        let mut tokens = self.api_tokens.write().expect("tokens lock");
        let id = tokens.iter().map(|t| t.id).max().unwrap_or(0) + 1;
        tokens.push(ApiTokenRow { id, ..row.clone() });
        Ok(id)
    }

    async fn touch_api_token(&self, id: i64, now: i64) -> Result<(), StoreError> {
        if let Some(token) = self.api_tokens.write().expect("tokens lock").iter_mut().find(|t| t.id == id) {
            token.last_used_at = Some(now);
        }
        Ok(())
    }

    async fn redirects_from(&self, from: &str) -> Result<Vec<RedirectRow>, StoreError> {
        let redirects = self.redirects.read().expect("redirects lock");
        Ok(redirects.iter().filter(|r| r.from_path == from).cloned().collect())
    }

    async fn redirect_by_id(&self, id: i64) -> Result<Option<RedirectRow>, StoreError> {
        Ok(self.redirects.read().expect("redirects lock").iter().find(|r| r.id == id).cloned())
    }

    async fn save_redirect(&self, row: &RedirectRow, _now: i64) -> Result<i64, StoreError> {
        let mut redirects = self.redirects.write().expect("redirects lock");
        if row.id == 0 {
            let id = redirects.iter().map(|r| r.id).max().unwrap_or(0) + 1;
            redirects.push(RedirectRow { id, created_at: Some(_now), ..row.clone() });
            return Ok(id);
        }
        let stored = redirects
            .iter_mut()
            .find(|r| r.id == row.id)
            .ok_or_else(|| StoreError(format!("no redirect {}", row.id)))?;
        *stored = RedirectRow {
            created_via_token_id: stored.created_via_token_id,
            created_at: stored.created_at,
            ..row.clone()
        };
        Ok(row.id)
    }

    async fn delete_redirect(&self, id: i64) -> Result<(), StoreError> {
        self.redirects.write().expect("redirects lock").retain(|r| r.id != id);
        Ok(())
    }

    async fn set_redirect_token(&self, id: i64, token: i64) -> Result<(), StoreError> {
        let mut redirects = self.redirects.write().expect("redirects lock");
        if let Some(row) = redirects.iter_mut().find(|r| r.id == id) {
            row.created_via_token_id = Some(token);
        }
        Ok(())
    }

    async fn redirects_page(
        &self,
        locale: Option<&str>,
        offset: u64,
        limit: u64,
    ) -> Result<(Vec<RedirectRow>, u64), StoreError> {
        let mut rows: Vec<RedirectRow> = self
            .redirects
            .read()
            .expect("redirects lock")
            .iter()
            .filter(|r| locale.is_none_or(|l| r.locale.as_deref() == Some(l)))
            .cloned()
            .collect();
        rows.sort_by_key(|r| std::cmp::Reverse(r.id));
        let total = rows.len() as u64;
        Ok((rows.into_iter().skip(offset as usize).take(limit as usize).collect(), total))
    }

    async fn record_not_found(&self, hit: &NotFoundHit, now: i64) -> Result<(), StoreError> {
        let mut rows = self.not_found.write().expect("not_found lock");
        if let Some(row) = rows.iter_mut().find(|r| r.locale == hit.locale && r.path == hit.path) {
            row.hits += 1;
            row.last_seen_at = now;
            row.last_referer.clone_from(&hit.referer);
            row.last_user_agent.clone_from(&hit.user_agent);
            return Ok(());
        }
        let id = rows.iter().map(|r| r.id).max().unwrap_or(0) + 1;
        rows.push(NotFoundRow {
            id,
            locale: hit.locale.clone(),
            path: hit.path.clone(),
            hits: 1,
            last_referer: hit.referer.clone(),
            last_user_agent: hit.user_agent.clone(),
            first_seen_at: now,
            last_seen_at: now,
            is_ignored: false,
            has_redirect: false,
        });
        Ok(())
    }

    async fn not_found_hits(&self, filter: &NotFoundFilter) -> Result<(Vec<NotFoundRow>, u64), StoreError> {
        let redirects = self.redirects.read().expect("redirects lock").clone();
        let mut rows: Vec<NotFoundRow> = self
            .not_found
            .read()
            .expect("not_found lock")
            .iter()
            .map(|r| NotFoundRow { has_redirect: has_redirect(&redirects, r), ..r.clone() })
            .filter(|r| {
                filter.ignored.is_none_or(|i| r.is_ignored == i)
                    && filter.min_hits.is_none_or(|m| r.hits >= m)
                    && filter.since.is_none_or(|s| r.last_seen_at >= s)
                    && filter.locale.as_deref().is_none_or(|l| r.locale == l)
                    && filter.has_redirect.is_none_or(|h| r.has_redirect == h)
            })
            .collect();
        rows.sort_by_key(|r| std::cmp::Reverse((r.last_seen_at, r.id)));
        let total = rows.len() as u64;
        Ok((rows.into_iter().skip(filter.offset as usize).take(filter.limit as usize).collect(), total))
    }

    async fn not_found_hit(&self, id: i64) -> Result<Option<NotFoundRow>, StoreError> {
        let redirects = self.redirects.read().expect("redirects lock").clone();
        let rows = self.not_found.read().expect("not_found lock");
        Ok(rows
            .iter()
            .find(|r| r.id == id)
            .map(|r| NotFoundRow { has_redirect: has_redirect(&redirects, r), ..r.clone() }))
    }

    async fn set_not_found_ignored(&self, ids: &[i64], ignored: bool) -> Result<Vec<i64>, StoreError> {
        let mut rows = self.not_found.write().expect("not_found lock");
        let mut changed = Vec::new();
        for row in rows.iter_mut().filter(|r| ids.contains(&r.id) && r.is_ignored != ignored) {
            row.is_ignored = ignored;
            changed.push(row.id);
        }
        Ok(changed)
    }

    async fn ignore_not_found_path(&self, locale: &str, path: &str) -> Result<(), StoreError> {
        let mut rows = self.not_found.write().expect("not_found lock");
        if let Some(row) = rows.iter_mut().find(|r| r.locale == locale && r.path == path) {
            row.is_ignored = true;
        }
        Ok(())
    }

    async fn delete_not_found(&self, ids: &[i64]) -> Result<u64, StoreError> {
        let mut rows = self.not_found.write().expect("not_found lock");
        let before = rows.len();
        rows.retain(|r| !ids.contains(&r.id));
        Ok((before - rows.len()) as u64)
    }

    async fn shared_blocks(&self) -> Result<Vec<SharedBlockRow>, StoreError> {
        let mut rows = self.shared_blocks.read().expect("shared lock").clone();
        rows.sort_by(|a, b| a.name.cmp(&b.name).then(a.id.cmp(&b.id)));
        Ok(rows)
    }

    async fn shared_block(&self, id: i64) -> Result<Option<SharedBlockRow>, StoreError> {
        Ok(self.shared_blocks.read().expect("shared lock").iter().find(|b| b.id == id).cloned())
    }

    async fn insert_shared_block(&self, row: &SharedBlockRow, now: i64) -> Result<i64, StoreError> {
        let mut rows = self.shared_blocks.write().expect("shared lock");
        let id = rows.iter().map(|b| b.id).max().unwrap_or(0) + 1;
        rows.push(SharedBlockRow { id, lock_version: 0, updated_at: Some(now), ..row.clone() });
        Ok(id)
    }

    async fn update_shared_block(&self, row: &SharedBlockRow, now: i64) -> Result<bool, StoreError> {
        let mut rows = self.shared_blocks.write().expect("shared lock");
        let Some(stored) = rows.iter_mut().find(|b| b.id == row.id && b.lock_version == row.lock_version) else {
            return Ok(false);
        };
        *stored = SharedBlockRow { lock_version: row.lock_version + 1, updated_at: Some(now), ..row.clone() };
        Ok(true)
    }

    async fn delete_shared_block(&self, id: i64) -> Result<(), StoreError> {
        self.shared_blocks.write().expect("shared lock").retain(|b| b.id != id);
        Ok(())
    }

    async fn admin_profile(&self, user_id: &str) -> Result<Option<ProfileRow>, StoreError> {
        Ok(self.profiles.read().expect("profiles lock").iter().find(|p| p.user_id == user_id).cloned())
    }

    async fn grant_admin(&self, user_id: &str, _: i64) -> Result<Option<bool>, StoreError> {
        let mut profiles = self.profiles.write().expect("profiles lock");
        if profiles.iter().any(|p| p.user_id == user_id) {
            return Ok(None);
        }
        let is_owner = !profiles.iter().any(|p| p.is_owner);
        profiles.push(ProfileRow { user_id: user_id.into(), is_owner, ..ProfileRow::default() });
        Ok(Some(is_owner))
    }

    async fn revoke_admin(&self, user_id: &str) -> Result<u64, StoreError> {
        let mut profiles = self.profiles.write().expect("profiles lock");
        let before = profiles.len();
        profiles.retain(|p| p.user_id != user_id || p.is_owner);
        Ok((before - profiles.len()) as u64)
    }

    async fn shared_placements(&self) -> Result<Vec<SharedPlacement>, StoreError> {
        let mut out = Vec::new();
        for page in self.pages.read().expect("pages lock").iter() {
            for shared in shared_refs(page.content.as_ref()) {
                out.push(SharedPlacement::Page { id: page.id, name: page.name.clone(), shared });
            }
        }
        for layout in self.layouts.read().expect("layouts lock").iter() {
            for shared in shared_refs(layout.content.as_ref()) {
                out.push(SharedPlacement::Layout { slot: layout.slot.clone(), shared });
            }
        }
        Ok(out)
    }

    async fn page_scan(&self) -> Result<Vec<PageScan>, StoreError> {
        let mut out: Vec<PageScan> = self
            .pages
            .read()
            .expect("pages lock")
            .iter()
            .map(|p| PageScan { id: p.id, page_type: p.page_type.clone(), content: p.content.clone() })
            .collect();
        out.sort_by_key(|p| p.id);
        Ok(out)
    }

    async fn prune_not_found(&self, before: i64) -> Result<u64, StoreError> {
        let mut rows = self.not_found.write().expect("not_found lock");
        let count = rows.len();
        rows.retain(|r| r.last_seen_at >= before);
        Ok((count - rows.len()) as u64)
    }

    async fn save_settings(&self, values: &[(String, String)]) -> Result<(), StoreError> {
        let mut settings = self.settings.write().expect("settings lock");
        for (key, value) in values {
            match settings.iter_mut().find(|(k, _)| k == key) {
                Some(slot) => slot.1 = Some(value.clone()),
                None => settings.push((key.clone(), Some(value.clone()))),
            }
        }
        Ok(())
    }

    async fn insert_submission(&self, row: &SubmissionRow, now: i64) -> Result<i64, StoreError> {
        let mut submissions = self.submissions.write().expect("submissions lock");
        let id = submissions.iter().map(|r| r.id).max().unwrap_or(0) + 1;
        submissions.push(SubmissionRow { id, created_at: Some(now), updated_at: Some(now), ..row.clone() });
        Ok(id)
    }

    async fn submission(&self, id: i64) -> Result<Option<SubmissionRow>, StoreError> {
        Ok(self.submissions.read().expect("submissions lock").iter().find(|r| r.id == id).cloned())
    }

    async fn update_submissions(
        &self,
        ids: &[i64],
        change: &SubmissionChange,
        only_from: Option<Claim>,
        now: i64,
    ) -> Result<u64, StoreError> {
        let mut submissions = self.submissions.write().expect("submissions lock");
        let mut changed = 0;
        for row in
            submissions.iter_mut().filter(|r| ids.contains(&r.id) && only_from.is_none_or(|claim| claim.takes(r)))
        {
            if let Some(status) = change.status {
                row.status = status;
            }
            if let Some(error) = &change.error {
                row.error.clone_from(error);
            }
            if let Some(lead) = change.lead_status {
                row.lead_status = lead;
            }
            if change.handled {
                row.handled_at = Some(now);
            }
            row.updated_at = Some(now);
            changed += 1;
        }
        Ok(changed)
    }

    async fn delete_submissions(&self, ids: &[i64]) -> Result<u64, StoreError> {
        let mut submissions = self.submissions.write().expect("submissions lock");
        let before = submissions.len();
        submissions.retain(|r| !ids.contains(&r.id));
        Ok((before - submissions.len()) as u64)
    }

    async fn insert_notification_log(&self, row: &NotificationLogRow, now: i64) -> Result<i64, StoreError> {
        let mut log = self.notification_log.write().expect("log lock");
        let id = log.iter().map(|r| r.id).max().unwrap_or(0) + 1;
        log.push(NotificationLogRow { id, created_at: Some(now), ..row.clone() });
        Ok(id)
    }

    async fn finish_notification_log(&self, id: i64, error: Option<&str>, now: i64) -> Result<(), StoreError> {
        let mut log = self.notification_log.write().expect("log lock");
        if let Some(row) = log.iter_mut().find(|r| r.id == id) {
            row.status = if error.is_some() { "failed" } else { "sent" }.to_string();
            row.error = error.map(str::to_string);
            row.sent_at = error.is_none().then_some(now);
        }
        Ok(())
    }

    async fn push_bell(&self, row: &BellRow, now: i64) -> Result<(), StoreError> {
        self.bells.write().expect("bells lock").push(BellRow { created_at: Some(now), ..row.clone() });
        Ok(())
    }

    async fn bells(&self, user: Option<&str>, limit: u64) -> Result<Vec<BellRow>, StoreError> {
        let bells = self.bells.read().expect("bells lock");
        Ok(bells.iter().rev().filter(|r| sees(r, user)).take(limit as usize).cloned().collect())
    }

    async fn read_bells(&self, user: Option<&str>, id: Option<&str>, now: i64) -> Result<(), StoreError> {
        let mut bells = self.bells.write().expect("bells lock");
        for row in bells.iter_mut().filter(|r| sees(r, user) && id.is_none_or(|id| r.id == id)) {
            row.read_at.get_or_insert(now);
        }
        Ok(())
    }

    async fn delete_bells(&self, user: Option<&str>, id: Option<&str>) -> Result<(), StoreError> {
        self.bells.write().expect("bells lock").retain(|r| !(sees(r, user) && id.is_none_or(|id| r.id == id)));
        Ok(())
    }
}
