package cms

import (
	"context"
	"slices"
	"strconv"
	"strings"
)

/* What one API token may reach, kept in the token's own abilities. A port of
PHP TokenScope, TokenAction, FieldGroup and SiteAbility.

Three ways to name pages: pages:page:{id} (that page alone, any type, a system
page too), pages:parent:{id} (a category, read, and its direct children) and
pages:tree:{id} (the page and every descendant, read). Children and
descendants are written only when their type is in pages:type:{type}. System
pages are reached only by an explicit pages:page. A token with no page, tree
or parent reaches nothing. The 404 log and redirects are SiteAbility, named
one by one: "*" and pages:write grant none. */

// TokenAction is what a token may do with pages. pages:write stands for every
// action but read.
type TokenAction string

// The token actions on pages.
const (
	ActionRead    TokenAction = "read"
	ActionCreate  TokenAction = "create"
	ActionUpdate  TokenAction = "update"
	ActionPublish TokenAction = "publish"
	ActionDelete  TokenAction = "delete"
	ActionMedia   TokenAction = "media"
)

// TokenActions are every action, in order.
var TokenActions = []TokenAction{ActionRead, ActionCreate, ActionUpdate, ActionPublish, ActionDelete, ActionMedia}

// FieldGroup is a set of page fields a token may write; a token with none of
// them writes every field.
type FieldGroup string

// The page field groups a token may be limited to.
const (
	FieldsSeo     FieldGroup = "seo"
	FieldsHeading FieldGroup = "heading"
	FieldsText    FieldGroup = "text"
	FieldsURL     FieldGroup = "url"
	FieldsType    FieldGroup = "type"
	FieldsMedia   FieldGroup = "media"
)

// FieldGroups are every field group, in order.
var FieldGroups = []FieldGroup{FieldsSeo, FieldsHeading, FieldsText, FieldsURL, FieldsType, FieldsMedia}

// SiteAbility is what a token may do with the 404 log and redirects; never
// implied by "*".
type SiteAbility string

// The site abilities: reading and writing the 404 log and redirects.
const (
	NotFoundRead   SiteAbility = "notfound:read"
	NotFoundWrite  SiteAbility = "notfound:write"
	RedirectsRead  SiteAbility = "redirects:read"
	RedirectsWrite SiteAbility = "redirects:write"
)

// SiteAbilities are every site ability, in order.
var SiteAbilities = []SiteAbility{NotFoundRead, NotFoundWrite, RedirectsRead, RedirectsWrite}

const (
	// LegacyWrite is the ability every write action also accepts.
	LegacyWrite   = "pages:write"
	abilityRead   = "pages:read"
	abilityPage   = "pages:page:"
	abilityParent = "pages:parent:"
	abilityTree   = "pages:tree:"
	abilityType   = "pages:type:"
)

// Ability is the token ability that grants the action.
func (a TokenAction) Ability() string {
	switch a {
	case ActionRead:
		return abilityRead
	case ActionMedia:
		return "media:upload"
	}

	return "pages:" + string(a)
}

// accepted are the abilities a route for the action accepts.
func (a TokenAction) accepted() []string {
	if a == ActionRead {
		return []string{a.Ability()}
	}

	return []string{a.Ability(), LegacyWrite}
}

// Ability is the token ability that grants the group.
func (g FieldGroup) Ability() string { return "fields:" + string(g) }

// fieldGroupOfText is the group a translated text key belongs to; "" for a
// key the API does not know.
func fieldGroupOfText(key string) FieldGroup {
	switch key {
	case "heading":
		return FieldsHeading
	case "name", "summary", "body":
		return FieldsText
	case "slug":
		return FieldsURL
	}

	return ""
}

// TokenScope is what one token reaches: its pages, actions, field groups and
// site abilities.
type TokenScope struct {
	ParentIDs  []int64
	ChildTypes []string
	PageIDs    []int64
	TreeIDs    []int64
	Actions    []TokenAction
	// FieldGroups empty: every field.
	FieldGroups []FieldGroup
	Site        []SiteAbility

	// treeMembers are the tree roots (never a system page) and every page
	// below them; filled by loadTrees.
	treeMembers []int64
}

func appendUnique[T comparable](list []T, v T) []T {
	if slices.Contains(list, v) {
		return list
	}

	return append(list, v)
}

// ScopeOf reads a token's stored abilities back.
func ScopeOf(abilities []string) TokenScope {
	var s TokenScope
	id := func(ability, prefix string) (int64, bool) {
		rest, ok := strings.CutPrefix(ability, prefix)
		if !ok || rest == "" || strings.Trim(rest, "0123456789") != "" {
			return 0, false
		}
		n, err := strconv.ParseInt(rest, 10, 64)

		return n, err == nil
	}
	for _, a := range abilities {
		if n, ok := id(a, abilityPage); ok {
			s.PageIDs = appendUnique(s.PageIDs, n)
		}
		if n, ok := id(a, abilityParent); ok {
			s.ParentIDs = appendUnique(s.ParentIDs, n)
		}
		if n, ok := id(a, abilityTree); ok {
			s.TreeIDs = appendUnique(s.TreeIDs, n)
		}
		if kind, ok := strings.CutPrefix(a, abilityType); ok && kind != "" {
			s.ChildTypes = appendUnique(s.ChildTypes, kind)
		}
	}
	every := slices.Contains(abilities, "*")
	for _, action := range TokenActions {
		if every || slices.ContainsFunc(action.accepted(), func(a string) bool { return slices.Contains(abilities, a) }) {
			s.Actions = append(s.Actions, action)
		}
	}
	for _, g := range FieldGroups {
		if slices.Contains(abilities, g.Ability()) {
			s.FieldGroups = append(s.FieldGroups, g)
		}
	}
	for _, site := range SiteAbilities {
		if slices.Contains(abilities, string(site)) {
			s.Site = append(s.Site, site)
		}
	}

	return s
}

// Abilities are what to store. Every action granted is the legacy
// pages:read + pages:write pair, as tokens issued before actions were split.
func (s TokenScope) Abilities() []string {
	var out []string
	if len(s.Actions) == len(TokenActions) && !slices.ContainsFunc(TokenActions, func(a TokenAction) bool { return !s.can(a) }) {
		out = []string{abilityRead, LegacyWrite}
	} else {
		for _, a := range s.Actions {
			out = append(out, a.Ability())
		}
	}
	for _, id := range s.PageIDs {
		out = append(out, abilityPage+strconv.FormatInt(id, 10))
	}
	for _, id := range s.TreeIDs {
		out = append(out, abilityTree+strconv.FormatInt(id, 10))
	}
	for _, id := range s.ParentIDs {
		out = append(out, abilityParent+strconv.FormatInt(id, 10))
	}
	for _, t := range s.ChildTypes {
		out = append(out, abilityType+t)
	}
	for _, g := range s.FieldGroups {
		out = append(out, g.Ability())
	}
	for _, site := range s.Site {
		out = append(out, string(site))
	}

	return out
}

// loadTrees walks the trees once: their roots (never a system page) and
// every page below, any depth. The walk passes through a system page so its
// children stay in the tree.
func (s *TokenScope) loadTrees(ctx context.Context, st store) error {
	if len(s.TreeIDs) == 0 {
		return nil
	}
	roots, err := st.pages(ctx, s.TreeIDs)
	if err != nil {
		return err
	}
	var members, frontier []int64
	seen := map[int64]bool{}
	for _, p := range roots {
		if !p.IsSystem {
			members = append(members, p.ID)
			frontier = append(frontier, p.ID)
			seen[p.ID] = true
		}
	}
	for len(frontier) > 0 {
		var next []int64
		for _, parent := range frontier {
			children, err := st.children(ctx, parent)
			if err != nil {
				return err
			}
			for _, child := range children {
				if seen[child.ID] {
					continue
				}
				seen[child.ID] = true
				next = append(next, child.ID)
				if !child.IsSystem {
					members = append(members, child.ID)
				}
			}
		}
		frontier = next
	}
	s.treeMembers = members

	return nil
}

// lists reports a page in the token's reach (the filter of GET /pages).
func (s TokenScope) lists(p *PageRow) bool {
	if slices.Contains(s.PageIDs, p.ID) {
		return true
	}
	if p.IsSystem {
		return false
	}

	return slices.Contains(s.ParentIDs, p.ID) || slices.Contains(s.treeMembers, p.ID) ||
		(p.ParentID != nil && slices.Contains(s.ParentIDs, *p.ParentID) && slices.Contains(s.ChildTypes, p.Type))
}

func (s TokenScope) reads(p *PageRow) bool {
	if slices.Contains(s.PageIDs, p.ID) {
		return true
	}

	return !p.IsSystem && (slices.Contains(s.ParentIDs, p.ID) || slices.Contains(s.treeMembers, p.ID) || s.writes(p))
}

func (s TokenScope) writes(p *PageRow) bool {
	if slices.Contains(s.PageIDs, p.ID) {
		return true
	}

	return !p.IsSystem && p.ParentID != nil && s.allowsChild(*p.ParentID, p.Type)
}

// allowsChild: a page may be created under a category the token names as a
// parent or holds in a tree.
func (s TokenScope) allowsChild(parentID int64, pageType string) bool {
	return s.reachesParent(parentID) && s.allowsType(pageType)
}

func (s TokenScope) reachesParent(id int64) bool {
	return slices.Contains(s.ParentIDs, id) || slices.Contains(s.treeMembers, id)
}

// reachesAnything reports whether the token names any page, tree or parent.
func (s TokenScope) reachesAnything() bool {
	return len(s.PageIDs) > 0 || len(s.TreeIDs) > 0 || len(s.ParentIDs) > 0
}

func (s TokenScope) allowsType(t string) bool { return slices.Contains(s.ChildTypes, t) }

func (s TokenScope) can(a TokenAction) bool { return slices.Contains(s.Actions, a) }

func (s TokenScope) canSite(a SiteAbility) bool { return slices.Contains(s.Site, a) }

func (s TokenScope) allowsGroup(g FieldGroup) bool {
	return len(s.FieldGroups) == 0 || slices.Contains(s.FieldGroups, g)
}
