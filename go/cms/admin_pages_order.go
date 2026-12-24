package cms

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* The pages list's tree order: every row sorts by the (sort_order, id) pairs
of its ancestors, root first, then its own, so siblings read in the order the
site lists them (menus, child lists, archives: sort_order first) and a child
comes right after its parent, at any depth. */

// pageSortKeyColumn is the list's hidden default sort.
const pageSortKeyColumn = "sort_key"

type treeNode struct {
	id, sort int64
	parentID *int64
}

// treeOrderedIDs are every page, trashed ones too, in tree order.
func treeOrderedIDs(ctx context.Context) ([]int64, error) {
	rows, err := db.Table(tablePages).Select("id", "parent_id", "sort_order").Get[PageRow](ctx)
	if err != nil {
		return nil, err
	}
	nodes := make(map[int64]treeNode, len(rows))
	for _, r := range rows {
		nodes[r.ID] = treeNode{id: r.ID, sort: r.SortOrder, parentID: r.ParentID}
	}
	keys := make(map[int64]string, len(nodes))
	ids := make([]int64, 0, len(nodes))
	for id, n := range nodes {
		keys[id] = sortKey(n, nodes)
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b int64) int { return strings.Compare(keys[a], keys[b]) })

	return ids, nil
}

// sortKey is the concatenated key: each level's sort order and id, root to
// row; a missing parent ends the walk, and so does a cycle.
func sortKey(n treeNode, nodes map[int64]treeNode) string {
	levels := []string{level(n)}
	seen := map[int64]bool{n.id: true}
	for at := n; at.parentID != nil && !seen[*at.parentID]; {
		parent, ok := nodes[*at.parentID]
		if !ok {
			break
		}
		seen[parent.id] = true
		levels = append(levels, level(parent))
		at = parent
	}
	slices.Reverse(levels)

	return strings.Join(levels, "")
}

// level is a fixed-width key of one level: the sort order shifted to be
// unsigned (a negative one sorts first), then the id.
func level(n treeNode) string {
	return fmt.Sprintf("%020d%020d", uint64(n.sort)^(1<<63), n.id)
}

// treeSort orders the list query by the tree, ids inlined (they are ints).
func treeSort(ctx *admin.Ctx, query any, _ string) (any, error) {
	q := query.(*db.Query)
	ids, err := treeOrderedIDs(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return q.OrderBy("id"), nil
	}
	var b strings.Builder
	b.WriteString("CASE id")
	for i, id := range ids {
		fmt.Fprintf(&b, " WHEN %d THEN %d", id, i)
	}
	fmt.Fprintf(&b, " ELSE %d END", len(ids))

	return q.OrderByRaw(b.String()).OrderBy("id"), nil
}
