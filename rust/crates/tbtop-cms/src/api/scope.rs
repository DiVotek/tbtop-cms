//! What one API token may reach, kept in the token's own abilities. A port of PHP
//! `TokenScope`, `TokenAction`, `FieldGroup` and `SiteAbility`.
//!
//! Three ways to name pages: `pages:page:{id}` (that page alone, any type, a system page
//! too), `pages:parent:{id}` (a category, read, and its direct children) and
//! `pages:tree:{id}` (the page and every descendant, read). Children and descendants are
//! written only when their type is in `pages:type:{type}`. System pages are reached only by
//! an explicit `pages:page`. A token with no page, tree or parent reaches nothing. The 404 log
//! and redirects are [`SiteAbility`], named one by one: `*` and `pages:write` grant none.

use crate::site::SiteError;
use crate::store::{ContentStore, PageRow};

macro_rules! cases {
    ($(#[$doc:meta])* $name:ident { $($case:ident => $value:literal),+ $(,)? }) => {
        $(#[$doc])*
        #[derive(Clone, Copy, Debug, PartialEq, Eq)]
        pub enum $name {
            $($case),+
        }

        impl $name {
            pub const ALL: &[Self] = &[$(Self::$case),+];

            pub fn as_str(self) -> &'static str {
                match self {
                    $(Self::$case => $value),+
                }
            }

            pub fn parse(value: &str) -> Option<Self> {
                Self::ALL.iter().copied().find(|case| case.as_str() == value)
            }
        }
    };
}

cases!(
    /// What a token may do. `pages:write` stands for every action but `Read`.
    TokenAction {
        Read => "read",
        Create => "create",
        Update => "update",
        Publish => "publish",
        Delete => "delete",
        Media => "media",
    }
);

cases!(
    /// A set of page fields a token may write; a token with none of them writes every field.
    FieldGroup {
        Seo => "seo",
        Heading => "heading",
        Text => "text",
        Url => "url",
        Type => "type",
        Media => "media",
    }
);

cases!(
    /// What a token may do with the 404 log and redirects; never implied by `*`.
    SiteAbility {
        NotFoundRead => "notfound:read",
        NotFoundWrite => "notfound:write",
        RedirectsRead => "redirects:read",
        RedirectsWrite => "redirects:write",
    }
);

/// The ability every write action also accepts.
pub const LEGACY_WRITE: &str = "pages:write";
const READ: &str = "pages:read";
const PAGE: &str = "pages:page:";
const PARENT: &str = "pages:parent:";
const TREE: &str = "pages:tree:";
const TYPE: &str = "pages:type:";

impl TokenAction {
    pub fn ability(self) -> String {
        match self {
            Self::Read => READ.into(),
            Self::Media => "media:upload".into(),
            other => format!("pages:{}", other.as_str()),
        }
    }

    pub fn is_write(self) -> bool {
        self != Self::Read
    }

    /// The abilities a route for this action accepts.
    pub fn accepted(self) -> Vec<String> {
        if self.is_write() { vec![self.ability(), LEGACY_WRITE.into()] } else { vec![self.ability()] }
    }
}

impl FieldGroup {
    pub fn ability(self) -> String {
        format!("fields:{}", self.as_str())
    }

    /// The group a translated text key belongs to; `None` for a key the API does not know.
    pub fn of_text_key(key: &str) -> Option<Self> {
        match key {
            "heading" => Some(Self::Heading),
            "name" | "summary" | "body" => Some(Self::Text),
            "slug" => Some(Self::Url),
            _ => None,
        }
    }
}

#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct TokenScope {
    pub parent_ids: Vec<i64>,
    pub child_types: Vec<String>,
    pub page_ids: Vec<i64>,
    pub tree_ids: Vec<i64>,
    pub actions: Vec<TokenAction>,
    /// Empty: every field.
    pub field_groups: Vec<FieldGroup>,
    pub site: Vec<SiteAbility>,
    /// The tree roots (never a system page) and every page below them; filled by
    /// [`load_trees`](Self::load_trees).
    pub(super) tree_members: Vec<i64>,
}

fn push_unique<T: PartialEq>(list: &mut Vec<T>, value: T) {
    if !list.contains(&value) {
        list.push(value);
    }
}

impl TokenScope {
    pub fn from_abilities(abilities: &[String]) -> Self {
        let mut scope = Self::default();
        for ability in abilities {
            let id = |prefix: &str| {
                ability.strip_prefix(prefix).filter(|id| !id.is_empty() && id.bytes().all(|b| b.is_ascii_digit()))
            };
            if let Some(id) = id(PAGE).and_then(|id| id.parse().ok()) {
                push_unique(&mut scope.page_ids, id);
            }
            if let Some(id) = id(PARENT).and_then(|id| id.parse().ok()) {
                push_unique(&mut scope.parent_ids, id);
            }
            if let Some(id) = id(TREE).and_then(|id| id.parse().ok()) {
                push_unique(&mut scope.tree_ids, id);
            }
            if let Some(kind) = ability.strip_prefix(TYPE).filter(|kind| !kind.is_empty()) {
                push_unique(&mut scope.child_types, kind.to_string());
            }
        }
        let every = abilities.iter().any(|a| a == "*");
        scope.actions = TokenAction::ALL
            .iter()
            .copied()
            .filter(|action| every || action.accepted().iter().any(|a| abilities.contains(a)))
            .collect();
        scope.field_groups =
            FieldGroup::ALL.iter().copied().filter(|group| abilities.contains(&group.ability())).collect();
        scope.site =
            SiteAbility::ALL.iter().copied().filter(|site| abilities.iter().any(|a| a == site.as_str())).collect();
        scope
    }

    /// The abilities to store. Every action granted is the legacy `pages:read` +
    /// `pages:write` pair, as tokens issued before actions were split.
    pub fn abilities(&self) -> Vec<String> {
        let every = TokenAction::ALL.iter().all(|a| self.actions.contains(a));
        let mut out: Vec<String> = if every {
            vec![READ.into(), LEGACY_WRITE.into()]
        } else {
            self.actions.iter().map(|a| a.ability()).collect()
        };
        out.extend(self.page_ids.iter().map(|id| format!("{PAGE}{id}")));
        out.extend(self.tree_ids.iter().map(|id| format!("{TREE}{id}")));
        out.extend(self.parent_ids.iter().map(|id| format!("{PARENT}{id}")));
        out.extend(self.child_types.iter().map(|t| format!("{TYPE}{t}")));
        out.extend(self.field_groups.iter().map(|g| g.ability()));
        out.extend(self.site.iter().map(|s| s.as_str().to_string()));
        out
    }

    /// Walks the trees once: their roots (never a system page) and every page below, any
    /// depth. The walk passes through a system page so its children stay in the tree.
    pub async fn load_trees(&mut self, store: &dyn ContentStore) -> Result<(), SiteError> {
        if self.tree_ids.is_empty() {
            return Ok(());
        }
        let roots = store.pages(&self.tree_ids).await?;
        let mut members: Vec<i64> = roots.iter().filter(|p| !p.is_system).map(|p| p.id).collect();
        let mut seen = members.clone();
        let mut frontier = members.clone();
        while !frontier.is_empty() {
            let mut next = Vec::new();
            for parent in frontier {
                for child in store.children(parent).await? {
                    if seen.contains(&child.id) {
                        continue;
                    }
                    seen.push(child.id);
                    next.push(child.id);
                    if !child.is_system {
                        members.push(child.id);
                    }
                }
            }
            frontier = next;
        }
        self.tree_members = members;
        Ok(())
    }

    pub fn tree_members(&self) -> &[i64] {
        &self.tree_members
    }

    /// Whether a page is in the token's reach (the query filter of `GET /pages`).
    pub fn lists(&self, page: &PageRow) -> bool {
        self.page_ids.contains(&page.id)
            || (!page.is_system
                && (self.parent_ids.contains(&page.id)
                    || self.tree_members.contains(&page.id)
                    || page.parent_id.is_some_and(|parent| {
                        self.parent_ids.contains(&parent) && self.child_types.contains(&page.page_type)
                    })))
    }

    pub fn reads(&self, page: &PageRow) -> bool {
        self.page_ids.contains(&page.id)
            || (!page.is_system
                && (self.parent_ids.contains(&page.id) || self.tree_members.contains(&page.id) || self.writes(page)))
    }

    pub fn writes(&self, page: &PageRow) -> bool {
        self.page_ids.contains(&page.id)
            || (!page.is_system && page.parent_id.is_some_and(|parent| self.allows_child(parent, &page.page_type)))
    }

    /// A page may be created under a category the token names as a parent or holds in a tree.
    pub fn allows_child(&self, parent_id: i64, page_type: &str) -> bool {
        self.reaches_parent(parent_id) && self.allows_type(page_type)
    }

    pub fn reaches_parent(&self, parent_id: i64) -> bool {
        self.parent_ids.contains(&parent_id) || self.tree_members.contains(&parent_id)
    }

    /// Whether the token names any page, tree or parent at all.
    pub fn reaches_anything(&self) -> bool {
        !self.page_ids.is_empty() || !self.tree_ids.is_empty() || !self.parent_ids.is_empty()
    }

    pub fn allows_type(&self, page_type: &str) -> bool {
        self.child_types.iter().any(|t| t == page_type)
    }

    pub fn can(&self, action: TokenAction) -> bool {
        self.actions.contains(&action)
    }

    pub fn can_site(&self, ability: SiteAbility) -> bool {
        self.site.contains(&ability)
    }

    pub fn allows_group(&self, group: FieldGroup) -> bool {
        self.field_groups.is_empty() || self.field_groups.contains(&group)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn scope(abilities: &[&str]) -> TokenScope {
        TokenScope::from_abilities(&abilities.iter().map(|a| a.to_string()).collect::<Vec<_>>())
    }

    #[test]
    fn reads_the_abilities_back_as_stored() {
        let legacy = scope(&["pages:read", "pages:write", "pages:parent:10", "pages:type:article"]);
        assert_eq!(legacy.actions, TokenAction::ALL);
        assert_eq!(
            (legacy.parent_ids.as_slice(), legacy.child_types.as_slice()),
            (&[10][..], &["article".to_string()][..])
        );
        assert_eq!(legacy.abilities(), ["pages:read", "pages:write", "pages:parent:10", "pages:type:article"]);

        let narrow = scope(&["pages:read", "pages:update", "pages:page:3", "fields:seo", "redirects:read", "*x"]);
        assert_eq!(narrow.actions, [TokenAction::Read, TokenAction::Update]);
        assert_eq!(narrow.abilities(), ["pages:read", "pages:update", "pages:page:3", "fields:seo", "redirects:read"]);
    }

    #[test]
    fn star_grants_every_action_but_no_site_ability() {
        let star = scope(&["*"]);
        assert_eq!(star.actions, TokenAction::ALL);
        assert!(star.site.is_empty() && !star.reaches_anything());
    }

    #[test]
    fn a_system_page_is_reached_only_by_name() {
        let home = PageRow { id: 1, is_system: true, page_type: "page".into(), ..PageRow::default() };
        let post = PageRow { id: 11, parent_id: Some(10), page_type: "article".into(), ..PageRow::default() };
        let parent = scope(&["pages:parent:1", "pages:parent:10", "pages:type:article"]);
        assert!(!parent.reads(&home) && parent.reads(&post) && parent.writes(&post));
        assert!(scope(&["pages:page:1"]).writes(&home));
        assert!(!scope(&["pages:parent:10"]).writes(&post), "no type, no write");
    }
}
