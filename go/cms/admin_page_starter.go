package cms

import (
	"slices"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
)

/* The category editor's "Starter blocks" section, PHP PageEditStarterBlocks:
a collapsed card with a tab per new-child type, each listing the starter's
elements with move and remove, a "+ kind" button per block kind, and "Apply
to existing …". Every change saves at once and reads no form, so neither an
invalid field elsewhere nor the open form's lock_version is touched. */

func (c *CMS) starterSection(s *admin.S, ctx *admin.Ctx, page *PageRow) admin.Node {
	if page.Type != categoryType {
		return nil
	}
	var tabs []*admin.TabSpec
	for _, typ := range starterTypes {
		tabs = append(tabs, c.starterTab(s, ctx, page, typ))
	}

	return s.Section(s.Tabs(tabs...)).Title(tr(ctx, "pages.starter_blocks.section_title")).
		Description(tr(ctx, "pages.starter_blocks.section_hint")).Collapsible().Collapsed()
}

func (c *CMS) starterTab(s *admin.S, ctx *admin.Ctx, page *PageRow, typ string) *admin.TabSpec {
	elements := page.starterOf(typ)
	var rows []admin.Node
	for i, el := range elements {
		id := asString(el["id"])
		row := []admin.Node{s.DisplayText(c.kindLabel(asString(el["kind"]))), s.Spacer()}
		if i > 0 {
			row = append(row, c.starterMove(s, ctx, page, typ, id, -1))
		}
		if i < len(elements)-1 {
			row = append(row, c.starterMove(s, ctx, page, typ, id, 1))
		}
		row = append(row, c.starterRemove(s, ctx, page, typ, id))
		rows = append(rows, s.Flex(row...).Align("center").Gap(2).Card())
	}
	if len(rows) == 0 {
		rows = []admin.Node{s.DisplayText(tr(ctx, "pages.starter_blocks.empty")).Variant("muted")}
	}
	var add []*admin.ActionBuilder
	for _, kind := range c.blockOrder {
		add = append(add, s.Action("pageStarterBlockAdd_"+typ+"_"+kind).Label(c.kindLabel(kind)).Icon("plus").
			Handle(c.starterHandler(page.ID, typ, tr(ctx, "pages.starter_blocks.added"), func(els []map[string]any) ([]map[string]any, bool) {
				return append(els, map[string]any{"id": newBlockID(), "kind": kind}), true
			})))
	}
	body := []admin.Node{s.Section(s.Stack(rows...)).Variant("card"), s.ActionsRow(add...)}
	if len(elements) > 0 {
		body = append(body, s.Flex(c.starterApply(s, ctx, page, typ), s.Spacer()))
	}

	return s.Tab(tr(ctx, "pages.starter_blocks.tabs."+typ)).Name("starter_" + typ).Children(s.Stack(body...))
}

func (c *CMS) starterMove(s *admin.S, ctx *admin.Ctx, page *PageRow, typ, id string, by int) *admin.ActionBuilder {
	name, label, icon := "pageStarterBlockMoveUp_", "pages.starter_blocks.move_up", "arrow-up"
	if by > 0 {
		name, label, icon = "pageStarterBlockMoveDown_", "pages.starter_blocks.move_down", "arrow-down"
	}

	return s.Action(name + typ + "_" + id).Label(tr(ctx, label)).Icon(icon).
		Handle(c.starterHandler(page.ID, typ, tr(ctx, "pages.starter_blocks.reordered"), func(els []map[string]any) ([]map[string]any, bool) {
			i := slices.IndexFunc(els, func(el map[string]any) bool { return asString(el["id"]) == id })
			if i < 0 || i+by < 0 || i+by >= len(els) {
				return nil, false
			}
			els[i], els[i+by] = els[i+by], els[i]

			return els, true
		}))
}

func (c *CMS) starterRemove(s *admin.S, ctx *admin.Ctx, page *PageRow, typ, id string) *admin.ActionBuilder {
	return s.Action("pageStarterBlockRemove_"+typ+"_"+id).Label(tr(ctx, "pages.blocks.remove")).
		Color(admin.ColorDanger).Icon("trash-2").
		Confirm(tr(ctx, "pages.blocks.remove_title"), tr(ctx, "pages.blocks.remove_confirm")).
		Handle(c.starterHandler(page.ID, typ, tr(ctx, "pages.blocks.removed"), func(els []map[string]any) ([]map[string]any, bool) {
			return slices.DeleteFunc(els, func(el map[string]any) bool { return asString(el["id"]) == id }), true
		}))
}

// starterHandler reloads the page, applies change to its starter for typ
// and saves it; a change that no longer fits (a stale move) answers the
// conflict message.
func (c *CMS) starterHandler(pageID int64, typ, done string, change func([]map[string]any) ([]map[string]any, bool)) admin.ActionHandler {
	return func(actx *admin.ActionCtx) (admin.Outcome, error) {
		page, err := c.store.page(actx, pageID)
		if err != nil || page == nil {
			return nil, err
		}
		elements, ok := change(page.starterOf(typ))
		if !ok {
			return admin.NewEffects().Notify(tr(actx.Ctx, "pages.conflict.message"), "error"), nil
		}
		if err := c.saveStarter(actx, page, typ, elements); err != nil {
			return nil, err
		}

		return admin.NewEffects().Notify(done).Redirect(actx.URL("cms.pages.edit", pageID)), nil
	}
}

func (c *CMS) starterApply(s *admin.S, ctx *admin.Ctx, page *PageRow, typ string) admin.Node {
	confirm := tr(ctx, "pages.starter_blocks.apply.confirm_zero")
	if scope, err := c.starterScope(ctx, page, typ); err == nil && len(scope) > 0 {
		confirm = choice(ctx, "pages.starter_blocks.apply.confirm", len(scope))
	}

	return s.Action("pageStarterBlocksApply_"+typ).Label(tr(ctx, "pages.starter_blocks.apply."+typ)).
		Confirm(tr(ctx, "pages.starter_blocks.apply.title"), confirm).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			current, err := c.store.page(actx, page.ID)
			if err != nil || current == nil {
				return nil, err
			}
			count, err := c.applyStarter(actx, current, typ, auth.ID(actx))
			if err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(choice(actx.Ctx, "pages.starter_blocks.apply.applied", count)).
				Redirect(actx.URL("cms.pages.edit", page.ID)), nil
		})
}
