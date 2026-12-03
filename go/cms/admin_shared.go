package cms

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* Shared blocks as cards (name, kind, where they are placed, edit, delete
when unused) and a create modal; a shared block's page: its own form, saved
with optimistic locking, and the pages and layouts that place it. A port of
PHP SharedBlocksPage, SharedBlockEditPage and SharedBlockForm (cards without
the HTML preview, no audit). */

// sharedDataPrefix renames the block's fields on the edit form, clear of name.
const sharedDataPrefix = "data_"

func usageCounts(placements []sharedPlacement) map[int64]int {
	out := map[int64]int{}
	for _, p := range placements {
		out[p.Shared]++
	}

	return out
}

func (c *CMS) sharedBlocksPage() *admin.Page {
	return &admin.Page{
		Path: "cms/shared-blocks", Name: "cms.shared-blocks", Title: "Shared blocks", TitleFn: trFn("nav.items.shared_blocks"),
		Nav:  &admin.NavEntry{Label: "Shared blocks", LabelFn: navFn("nav.items.shared_blocks"), Group: "Design", Icon: "copy", Order: 45},
		View: c.sharedBlocksList,
	}
}

func (c *CMS) sharedBlocksList(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	blocks, err := c.store.sharedBlocks(ctx)
	if err != nil {
		return nil, err
	}
	header := s.Flex(s.Spacer(), c.createSharedAction(s, ctx)).Justify("end")
	if len(blocks) == 0 {
		empty := s.DisplayAlert(tr(ctx.Ctx, "shared-blocks.port.make_a_block_once_and")).Title(tr(ctx.Ctx, "shared-blocks.empty.title"))

		return s.Stack(header, empty), nil
	}
	placements, err := c.store.sharedPlacements(ctx)
	if err != nil {
		return nil, err
	}
	usage := usageCounts(placements)
	var cards []admin.Node
	for _, b := range blocks {
		cards = append(cards, c.sharedCard(s, ctx, b, usage[b.ID]))
	}

	return s.Stack(
		muted(s, tr(ctx.Ctx, "shared-blocks.port.blocks_placed_by_reference_edit")),
		header,
		s.Grid(admin.Cols(3), cards...).Gap(4),
	), nil
}

func (c *CMS) sharedCard(s *admin.S, ctx *admin.PageCtx, b SharedBlockRow, uses int) admin.Node {
	actions := []*admin.ActionBuilder{
		s.Action(fmt.Sprintf("sharedBlockEdit_%d", b.ID)).Label(tr(ctx.Ctx, "shared-blocks.actions.edit")).Icon("pencil").
			URL(ctx.URL("cms.shared-blocks.edit", b.ID)),
	}
	if uses == 0 {
		actions = append(actions, c.deleteSharedAction(s, ctx, b.ID))
	}

	return s.Section(muted(s, choice(ctx.Ctx, "shared-blocks.usage_count", uses)), s.ActionsRow(actions...)).
		Title(b.Name).Description(c.kindLabel(ctx.Ctx, b.Kind))
}

func (c *CMS) createSharedAction(s *admin.S, ctx *admin.PageCtx) *admin.ActionBuilder {
	create := s.Action("sharedBlockCreateSave").Label(tr(ctx.Ctx, "shared-blocks.actions.create")).Color(admin.ColorPrimary).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			name := strings.TrimSpace(asString(actx.Form["name"]))
			kind := asString(actx.Form["kind"])
			if name == "" || utf8.RuneCountInString(name) > 255 {
				return admin.NewEffects().HaltModal(tr(actx.Ctx, "shared-blocks.port.name_too_long")), nil
			}
			if _, ok := c.blocks[kind]; !ok {
				return admin.NewEffects().HaltModal(tr(actx.Ctx, "shared-blocks.port.pick_a_block_type")), nil
			}
			id, err := c.store.insertSharedBlock(actx, name, kind, nil)
			if err != nil {
				return nil, err
			}

			return admin.NewEffects().CloseModal().Redirect(actx.URL("cms.shared-blocks.edit", id)), nil
		}, admin.NeedForm)
	cancel := s.Action("sharedBlockCreateCancel").Label(tr(ctx.Ctx, "common.actions.cancel")).
		Handle(func(*admin.ActionCtx) (admin.Outcome, error) { return admin.NewEffects().CloseModal(), nil })
	var kinds []admin.Choice
	for _, kind := range c.blockOrder {
		kinds = append(kinds, admin.Opt(kind, c.kindLabel(ctx.Ctx, kind)))
	}
	slices.SortStableFunc(kinds, func(a, b admin.Choice) int { return cmp.Compare(a.Label, b.Label) })
	body := s.Form("sharedBlockCreate",
		s.Text("name").Label(tr(ctx.Ctx, "shared-blocks.fields.name")).Required().Rules("max:255"),
		s.Select("kind").Label(tr(ctx.Ctx, "shared-blocks.fields.kind")).Required().Options(kinds...),
		s.Flex(s.Spacer(), cancel, create).Justify("end").Gap(2),
	)

	return s.Action("sharedBlockCreate").Label(tr(ctx.Ctx, "shared-blocks.actions.new")).Icon("plus").Color(admin.ColorPrimary).
		Modal(tr(ctx.Ctx, "shared-blocks.actions.new"), body)
}

func (c *CMS) deleteSharedAction(s *admin.S, ctx *admin.PageCtx, id int64) *admin.ActionBuilder {
	list := ctx.URL("cms.shared-blocks")

	return s.Action(fmt.Sprintf("sharedBlockDelete_%d", id)).Label(tr(ctx.Ctx, "shared-blocks.actions.delete")).
		Icon("trash").Color(admin.ColorDanger).
		Confirm(tr(ctx.Ctx, "shared-blocks.port.delete_this_shared_block"), tr(ctx.Ctx, "shared-blocks.port.it_is_not_placed_anywhere")).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			placements, err := c.store.sharedPlacements(actx)
			if err != nil {
				return nil, err
			}
			if uses := usageCounts(placements)[id]; uses > 0 {
				return admin.NewEffects().Notify(choice(actx.Ctx, "shared-blocks.actions.delete_in_use", uses), "error"), nil
			}
			if err := c.store.deleteSharedBlock(actx, id); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "common.port.deleted")).Redirect(list), nil
		})
}

func (c *CMS) sharedBlockEditPage() *admin.Page {
	return &admin.Page{
		Path: "cms/shared-blocks/{shared}/edit", Name: "cms.shared-blocks.edit", Title: "Edit shared block",
		Breadcrumbs: func(ctx *admin.PageCtx) []admin.Crumb {
			return []admin.Crumb{{Label: tr(ctx.Ctx, "nav.items.shared_blocks"), URL: ctx.URL("cms.shared-blocks")}, {Label: "#" + ctx.Params["shared"]}}
		},
		View: c.sharedBlockEditor,
	}
}

func (c *CMS) sharedBlockEditor(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	id, ok := idParam(ctx, "shared")
	if !ok {
		return nil, notFoundError(tr(ctx.Ctx, "shared-blocks.port.no_shared_block"))
	}
	block, err := c.store.sharedBlock(ctx, id)
	if err != nil {
		return nil, err
	}
	if block == nil {
		return nil, notFoundError(tr(ctx.Ctx, "shared-blocks.port.no_shared_block"))
	}
	ec, err := c.editorContext(ctx.Ctx)
	if err != nil {
		return nil, err
	}
	var fields []admin.Node
	entry, registered := c.blocks[block.Kind]
	if registered {
		fields = c.renamedForm(entry.fields(s), func(name string) string { return sharedDataPrefix + name }, ec)
	}
	placements, err := c.store.sharedPlacements(ctx)
	if err != nil {
		return nil, err
	}
	reload := ctx.URL("cms.shared-blocks.edit", id)
	save := s.Action("save").Label(tr(ctx.Ctx, "shared-blocks.actions.save")).Color(admin.ColorPrimary).Submit()
	back := s.Action("back").Label(tr(ctx.Ctx, "common.port.back")).URL(ctx.URL("cms.shared-blocks"))
	form := s.Form("sharedBlockEditor",
		s.Number("lock_version").SetMeta("hidden", true),
		s.Text("name").Label(tr(ctx.Ctx, "shared-blocks.fields.name")).Required().Rules("max:255"),
		s.Stack(fields...),
		s.ActionsRow(back, save),
	).Record(c.sharedRecord(block)).OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
		name := strings.TrimSpace(asString(in["name"]))
		if name == "" {
			return admin.NewEffects().Notify(tr(actx.Ctx, "shared-blocks.port.give_the_block_a_name"), "error"), nil
		}
		data := block.Data()
		if registered {
			data = map[string]any{}
			for _, field := range entry.fieldNames() {
				if v, ok := in[sharedDataPrefix+field]; ok {
					data[field] = v
				}
			}
		}
		lock, ok := intValue(in["lock_version"])
		if !ok {
			lock = block.LockVersion
		}
		saved, err := c.store.updateSharedBlock(actx, id, lock, truncateRunes(name, 255), data)
		if err != nil {
			return nil, err
		}
		if !saved {
			return admin.NewEffects().Notify(tr(actx.Ctx, "shared-blocks.port.someone_else_saved_this_block"), "error"), nil
		}

		return admin.NewEffects().Notify(tr(actx.Ctx, "common.port.saved")).Redirect(reload), nil
	})

	return s.Stack(heading(s, block.Name+" · "+c.kindLabel(ctx.Ctx, block.Kind)), form, c.sharedUsage(s, ctx, placements, id)), nil
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}

	return s
}

// sharedRecord is the form's starting values: the name, the lock and the
// block's fields renamed.
func (c *CMS) sharedRecord(b *SharedBlockRow) map[string]any {
	record := map[string]any{"name": b.Name, "lock_version": b.LockVersion}
	entry, ok := c.blocks[b.Kind]
	if !ok {
		return record
	}
	data := b.Data()
	for _, name := range entry.fieldNames() {
		if v, ok := data[name]; ok {
			record[sharedDataPrefix+name] = v
		}
	}

	return record
}

// placementPageName is a page name in any locale.
func placementPageName(names map[string]any, id int64) string {
	for _, k := range sortedKeys(names) {
		if s := strings.TrimSpace(asString(names[k])); s != "" {
			return s
		}
	}

	return fmt.Sprintf("Page #%d", id)
}

// sharedUsage is where the block is placed: pages and areas link to their editor.
func (c *CMS) sharedUsage(s *admin.S, ctx *admin.PageCtx, placements []sharedPlacement, id int64) admin.Node {
	var items []admin.Node
	for _, p := range placements {
		if p.Shared != id {
			continue
		}
		if p.Slot == "" {
			link := s.Action(fmt.Sprintf("usagePage_%d", p.PageID)).Label(placementPageName(p.PageName, p.PageID)).Link().
				URL(ctx.URL("cms.pages.edit", p.PageID))
			items = append(items, s.ActionsRow(link))

			continue
		}
		key, area, ok := strings.Cut(p.Slot, ".")
		if !ok {
			items = append(items, s.DisplayText(tr(ctx.Ctx, "shared-blocks.containers.layout")+": "+p.Slot))

			continue
		}
		name := key
		if l, ok := c.layouts[key]; ok {
			name = ctx.Text(l.Label())
		}
		label := fmt.Sprintf("%s %s · %s", tr(ctx.Ctx, "shared-blocks.containers.layout"), name, area)
		items = append(items, s.ActionsRow(s.Action("usageLayout_"+key+"_"+area).Label(label).Link().
			URL(ctx.URL("cms.layouts.area", key, area))))
	}
	section := s.Section().Title(tr(ctx.Ctx, "shared-blocks.port.placed_on"))
	if len(items) == 0 {
		return section.Description(tr(ctx.Ctx, "shared-blocks.port.nowhere_yet"))
	}

	return s.Section(s.Stack(items...)).Title(tr(ctx.Ctx, "shared-blocks.port.placed_on"))
}
