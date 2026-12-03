package cms

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* The pages list's tree order, PHP PageSortKey: every row sorts by the
(created_at, id) pairs of its ancestors, root first, then its own, so siblings
read oldest first at every level and a child comes right after its parent.
PHP walks four ancestors up; a deeper page sorts as if its tree began there. */

// sortKeyDepth is how many ancestors the key walks, PHP's DEPTH.
const sortKeyDepth = 4

// pageSortKeyColumn is the list's hidden default sort.
const pageSortKeyColumn = "sort_key"

type treeNode struct {
	id       int64
	parentID *int64
	created  string
}

// treeOrderedIDs are every page, trashed ones too, in tree order.
func treeOrderedIDs(ctx context.Context) ([]int64, error) {
	rows, err := db.Table(tablePages).Select("id", "parent_id", "created_at").Get[PageRow](ctx)
	if err != nil {
		return nil, err
	}
	nodes := make(map[int64]treeNode, len(rows))
	for _, r := range rows {
		created := ""
		if r.CreatedAt != nil {
			created = r.CreatedAt.UTC().Format(time.DateTime)
		}
		nodes[r.ID] = treeNode{id: r.ID, parentID: r.ParentID, created: created}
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

// sortKey is PHP's concatenated key: each level's created_at and zero-padded
// id, root to row; a missing level adds nothing.
func sortKey(n treeNode, nodes map[int64]treeNode) string {
	levels := []string{level(n)}
	at := n
	for range sortKeyDepth {
		if at.parentID == nil {
			break
		}
		parent, ok := nodes[*at.parentID]
		if !ok {
			break
		}
		levels = append(levels, level(parent))
		at = parent
	}
	slices.Reverse(levels)

	return strings.Join(levels, "")
}

func level(n treeNode) string { return n.created + fmt.Sprintf("%010d", n.id) }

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
