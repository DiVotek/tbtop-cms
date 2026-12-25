package cms

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/str"
)

/* Starter blocks, A category keeps, per new-child type (article, category), a
starter: block elements {id, kind}, structure only. A new article or category
takes the nearest ancestor category's starter as empty, active blocks tagged
tpl_id; a new category with none copies its parent category's block kinds
instead. "Apply" syncs a starter onto the existing pages it shaped: a block
whose tpl_id the starter still has is left alone, one it dropped is removed, a
new element is inserted inactive after its nearest earlier sibling, and a block
added on the page itself is kept. */

// starterTypes are the new-child types a starter exists for, in tab order.
var starterTypes = []string{leafArticle, categoryType}

// envelopeRows are the object rows of a block list, in stored order.
func envelopeRows(v any) []map[string]any {
	var out []map[string]any
	for _, raw := range asList(v) {
		if row := asMap(raw); row != nil {
			out = append(out, row)
		}
	}

	return out
}

// starterOf is the page's starter for new pages of typ.
func (p *PageRow) starterOf(typ string) []map[string]any {
	return envelopeRows(asMap(p.json("starter_blocks"))[typ])
}

// newBlockID is a new block row's id: an upper-case ULID.
func newBlockID() string { return strings.ToUpper(str.ULID()) }

// starterContent is a new page's content from its ancestors' starters: nil
// for any type but article and category, or when nothing applies.
func (c *CMS) starterContent(ctx context.Context, typ string, parentID *int64) ([]any, error) {
	if !slices.Contains(starterTypes, typ) || parentID == nil {
		return nil, nil
	}
	chain, err := c.ancestorsOf(ctx, *parentID)
	if err != nil {
		return nil, err
	}
	for _, ancestor := range chain {
		if ancestor.Type != categoryType {
			continue
		}
		if starter := ancestor.starterOf(typ); len(starter) > 0 {
			out := make([]any, len(starter))
			for i, el := range starter {
				out[i] = map[string]any{
					"id": newBlockID(), "kind": asString(el["kind"]), "active": true, "sort": i,
					"data": map[string]any{}, "tpl_id": el["id"],
				}
			}

			return out, nil
		}
	}
	if typ != categoryType || len(chain) == 0 || chain[0].Type != categoryType {
		return nil, nil
	}
	rows := envelopeRows(chain[0].Content())
	out := make([]any, len(rows))
	for i, row := range rows {
		out[i] = map[string]any{"id": newBlockID(), "kind": asString(row["kind"]), "active": true, "sort": i, "data": map[string]any{}}
	}

	return out, nil
}

// ancestorsOf are the page id and its ancestors, nearest first.
func (c *CMS) ancestorsOf(ctx context.Context, id int64) ([]*PageRow, error) {
	var chain []*PageRow
	seen := map[int64]bool{}
	for next := &id; next != nil && !seen[*next]; {
		seen[*next] = true
		page, err := c.store.page(ctx, *next)
		if err != nil || page == nil {
			return chain, err
		}
		chain = append(chain, page)
		next = page.ParentID
	}

	return chain, nil
}

// starterScope are the pages category's starter for typ shaped: the pages of
// typ below it, not descending into a subcategory with its own starter for
// typ (that subcategory itself stays in).
func (c *CMS) starterScope(ctx context.Context, category *PageRow, typ string) ([]PageRow, error) {
	var out []PageRow
	frontier := []int64{category.ID}
	seen := map[int64]bool{category.ID: true}
	for len(frontier) > 0 {
		children, err := pagesQuery().WhereIn("parent_id", frontier).OrderBy("id").Get[PageRow](ctx)
		if err != nil {
			return nil, err
		}
		frontier = nil
		for i := range children {
			child := &children[i]
			if seen[child.ID] {
				continue
			}
			seen[child.ID] = true
			if child.Type == typ {
				out = append(out, *child)
			}
			if child.Type == categoryType && len(child.starterOf(typ)) == 0 {
				frontier = append(frontier, child.ID)
			}
		}
	}

	return out, nil
}

// applyStarter syncs category's starter for typ onto its scope, one
// recorded save per page; the count of pages.
func (c *CMS) applyStarter(ctx context.Context, category *PageRow, typ, userID string) (int, error) {
	starter := category.starterOf(typ)
	pages, err := c.starterScope(ctx, category, typ)
	if err != nil {
		return 0, err
	}
	auditContext := map[string]any{"category_id": category.ID, "starter_type": typ, "affected_pages": len(pages)}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		return auditBatch(ctx, func(ctx context.Context) error {
			return c.applyStarterTo(ctx, category, pages, starter, userID, auditContext)
		})
	})
	if err != nil {
		return 0, err
	}

	return len(pages), nil
}

// applyStarterTo writes the merged starter onto each page, one recorded and
// audited save per page, then logs the apply on the category.
func (c *CMS) applyStarterTo(ctx context.Context, category *PageRow, pages []PageRow, starter []map[string]any, userID string, auditContext map[string]any) error {
	for i := range pages {
		before := &pages[i]
		merged := mergeStarter(envelopeRows(before.Content()), starter)
		values := db.Values{
			"content":    jsonColumn(merged),
			"updated_at": now(ctx), "lock_version": db.Raw("lock_version + 1"),
		}
		if userID != "" {
			values["updated_by"] = userKeyValue(userID)
		}
		err := c.store.bumped(ctx, audited(ctx, auditPage, before.ID, "starter_blocks_applied", auditContext, func() error {
			_, err := c.store.updatePageRow(ctx, before.ID, values)

			return err
		}))
		if err != nil {
			return err
		}
		if err := c.recordSave(ctx, before, userID); err != nil {
			return err
		}
		if err := c.applyStarterToDraft(ctx, before.ID, merged, starter); err != nil {
			return err
		}
	}
	label := auditPage.label(rowMap(category, "name"), category.ID, auditLocale(ctx))

	return auditEvent(ctx, auditPage.typ, category.ID, "starter_blocks_applied", label, nil, auditContext, false)
}

// applyStarterToDraft syncs the draft of page id, whose blocks are now live,
// with starter, or publishing it would undo the apply. A block new in both
// keeps one id.
func (c *CMS) applyStarterToDraft(ctx context.Context, id int64, live []any, starter []map[string]any) error {
	draft, err := c.draftOf(ctx, id)
	if err != nil || draft == nil {
		return err
	}
	payload, base := asMap(decodeJSON(draft.RawPayload)), asMap(decodeJSON(draft.RawBase))
	held, edited := payload["content"]
	if !edited {
		return nil
	}
	ids, had := map[string]any{}, map[string]bool{}
	for _, row := range blockRows(live) {
		ids[asString(row["tpl_id"])] = row["id"]
	}
	rows := envelopeRows(asList(held))
	for _, row := range rows {
		had[asString(row["tpl_id"])] = true
	}
	merged := mergeStarter(rows, starter)
	for _, row := range blockRows(merged) {
		tpl := asString(row["tpl_id"])
		if tpl != "" && !had[tpl] && ids[tpl] != nil {
			row["id"] = ids[tpl]
		}
	}
	payload["content"], base["content"] = merged, live
	_, err = db.Table(tablePageDrafts).WhereEq("id", draft.ID).
		Update(ctx, db.Values{"payload": jsonColumn(payload), "base": jsonColumn(base)})

	return err
}

// mergeStarter is the page's blocks after a structural sync with starter.
func mergeStarter(blocks, starter []map[string]any) []any {
	inStarter := map[string]bool{}
	for _, el := range starter {
		inStarter[asString(el["id"])] = true
	}
	seen := map[string]bool{}
	var merged []map[string]any
	for _, block := range blocks {
		tpl, tagged := block["tpl_id"]
		if !tagged || tpl == nil {
			merged = append(merged, block)

			continue
		}
		if !inStarter[asString(tpl)] {
			continue
		}
		seen[asString(tpl)] = true
		merged = append(merged, block)
	}
	after := ""
	for _, el := range starter {
		tpl := asString(el["id"])
		if seen[tpl] {
			after = tpl

			continue
		}
		at := 0
		if after != "" {
			// The first block of that element.
			at = len(merged) - 1
			for i, b := range merged {
				if asString(b["tpl_id"]) == after {
					at = i

					break
				}
			}
			at++
		}
		fresh := map[string]any{"id": newBlockID(), "kind": asString(el["kind"]), "active": false, "data": map[string]any{}, "tpl_id": tpl}
		merged = slices.Insert(merged, at, fresh)
		after = tpl
	}
	out := make([]any, len(merged))
	for i, b := range merged {
		b = cloneMap(b)
		b["sort"] = i
		out[i] = b
	}

	return out
}

// saveStarter writes the category's starter for typ, and only that column:
// no lock_version bump, so the open editor's next save is no conflict.
func (c *CMS) saveStarter(ctx context.Context, page *PageRow, typ string, elements []map[string]any) error {
	all := cloneMap(asMap(page.json("starter_blocks")))
	list := make([]any, len(elements))
	for i, el := range elements {
		list[i] = el
	}
	all[typ] = list
	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}
	_, err = c.store.updatePageRow(ctx, page.ID, db.Values{"starter_blocks": string(raw)})

	return err
}

// optionalString is s, nil when empty.
func optionalString(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}
