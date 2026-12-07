package cms

import (
	"context"
	"slices"
	"strconv"

	"go.laravel.com/db"
)

/* Where a page may sit in the tree: a port of PHP PageHierarchy, checked on
every admin write (create, save, restore). A type says it with the optional
[Nesting] interface; without it a page takes no children, needs no parent
and is not depth-checked, as PHP's BasePageType. */

// Nesting is a page type's place in the tree. Optional on a [PageType].
type Nesting interface {
	// AllowedChildren are the type keys a page of this type may contain.
	AllowedChildren() []string
	// RequiresParent: a page of this type must sit under another.
	RequiresParent() bool
	// MaxDepth is how deep pages of this type may nest under each other
	// (1: at the top only); only checked for a type that has children.
	MaxDepth() int
}

// AllowedChildren implements [Nesting].
func (CategoryType) AllowedChildren() []string { return []string{categoryType, articleType} }

// RequiresParent implements [Nesting].
func (CategoryType) RequiresParent() bool { return false }

// MaxDepth implements [Nesting].
func (CategoryType) MaxDepth() int { return 3 }

// AllowedChildren implements [Nesting].
func (ArticleType) AllowedChildren() []string { return nil }

// RequiresParent implements [Nesting].
func (ArticleType) RequiresParent() bool { return true }

// MaxDepth implements [Nesting].
func (ArticleType) MaxDepth() int { return 1 }

// nesting is the type's Nesting, the PHP base type's defaults without one.
func (c *CMS) nesting(typ string) (allowed []string, requiresParent bool, maxDepth int) {
	if e, ok := c.pageTypes[typ]; ok {
		if n, ok := e.pageType.(Nesting); ok {
			return n.AllowedChildren(), n.RequiresParent(), n.MaxDepth()
		}
	}

	return nil, false, 1
}

// placement is a page about to be written: its id (0 when new), type and
// parent, and whether the type changes.
type placement struct {
	id          int64
	typ         string
	parentID    *int64
	typeChanged bool
	// parentChanged: an existing page moves, so its subtree is checked too.
	parentChanged bool
}

// checkPlacement is PHP PageHierarchy::assert: the message (in the panel's
// locale) of the first rule the placement breaks, "" when it is fine.
func (c *CMS) checkPlacement(ctx context.Context, t func(key string, pairs ...string) string, p placement) (string, error) {
	if _, ok := c.pageTypes[p.typ]; !ok {
		return t("pages.validation.type_unregistered", "type", p.typ), nil
	}
	allowed, requiresParent, _ := c.nesting(p.typ)
	if p.id != 0 && p.typeChanged {
		childTypes, err := db.Table(tablePages).WhereEq("parent_id", p.id).WhereNull("deleted_at").Distinct().Pluck[string](ctx, "type")
		if err != nil {
			return "", err
		}
		for _, child := range childTypes {
			if !slices.Contains(allowed, child) {
				return t("pages.validation.children_disallowed", "type", p.typ, "child", child), nil
			}
		}
	}
	if p.parentID == nil {
		if requiresParent {
			return t("pages.validation.parent_required", "type", p.typ), nil
		}

		return "", nil
	}
	parentID := *p.parentID
	if parentID == p.id {
		return t("pages.validation.parent_cycle"), nil
	}
	parent, err := c.store.page(ctx, parentID)
	if err != nil {
		return "", err
	}
	if parent == nil {
		return t("pages.validation.parent_missing", "id", strconv.FormatInt(parentID, 10)), nil
	}
	if _, ok := c.pageTypes[parent.Type]; !ok {
		return t("pages.validation.type_unregistered", "type", parent.Type), nil
	}
	if parentAllows, _, _ := c.nesting(parent.Type); !slices.Contains(parentAllows, p.typ) {
		return t("pages.validation.parent_disallows_child", "parent", parent.Type, "type", p.typ), nil
	}
	chain, err := c.store.ancestors(ctx, parent)
	if err != nil {
		return "", err
	}
	if p.id != 0 && slices.ContainsFunc(chain, func(a PageRow) bool { return a.ID == p.id }) {
		return t("pages.validation.parent_cycle"), nil
	}

	return c.checkDepth(ctx, t, p, chain)
}

// checkDepth is PHP assertNestingDepth: the page sits one below its whole
// ancestor chain; when it moves, its subtree moves down with it.
func (c *CMS) checkDepth(ctx context.Context, t func(key string, pairs ...string) string, p placement, chain []PageRow) (string, error) {
	depth := len(chain) + 1
	if msg := c.depthProblem(t, p.typ, depth); msg != "" || p.id == 0 || !p.parentChanged {
		return msg, nil
	}
	frontier := []int64{p.id}
	for len(frontier) > 0 {
		depth++
		rows, err := pagesQuery().WhereIn("parent_id", frontier).Get[PageRow](ctx)
		if err != nil {
			return "", err
		}
		frontier = nil
		for _, r := range rows {
			if msg := c.depthProblem(t, r.Type, depth); msg != "" {
				return msg, nil
			}
			frontier = append(frontier, r.ID)
		}
	}

	return "", nil
}

// depthProblem: a type that takes no children (or is not registered) is
// never depth-checked.
func (c *CMS) depthProblem(t func(key string, pairs ...string) string, typ string, depth int) string {
	if _, ok := c.pageTypes[typ]; !ok {
		return ""
	}
	allowed, _, maxDepth := c.nesting(typ)
	if len(allowed) == 0 || depth <= maxDepth {
		return ""
	}

	return t("pages.validation.depth_exceeded", "depth", strconv.Itoa(depth), "max", strconv.Itoa(maxDepth), "type", typ)
}

// ancestors are page's parent chain, nearest first, page included; it stops
// at a missing parent or a loop.
func (s store) ancestors(ctx context.Context, page *PageRow) ([]PageRow, error) {
	chain := []PageRow{*page}
	seen := map[int64]bool{page.ID: true}
	for next := page.ParentID; next != nil && !seen[*next]; {
		parent, err := s.page(ctx, *next)
		if err != nil || parent == nil {
			return chain, err
		}
		seen[parent.ID] = true
		chain = append(chain, *parent)
		next = parent.ParentID
	}

	return chain, nil
}

// descendantIDs are every live page under id, at any depth.
func (store) descendantIDs(ctx context.Context, id int64) ([]int64, error) {
	var out []int64
	frontier := []int64{id}
	for len(frontier) > 0 {
		ids, err := db.Table(tablePages).WhereIn("parent_id", frontier).WhereNull("deleted_at").Pluck[int64](ctx, "id")
		if err != nil {
			return nil, err
		}
		frontier = slices.DeleteFunc(ids, func(x int64) bool { return slices.Contains(out, x) || x == id })
		out = append(out, frontier...)
	}

	return out, nil
}
