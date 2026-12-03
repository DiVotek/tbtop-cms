package cms

import "github.com/DiVotek/tbtop/packages/go/admin"

/* The "+ Add block" body shared by the page, layout and starter-block
editors, PHP BlockPicker: one card per block (its label, its description and
an Add button) grouped by category. */

// blockPicker is a card per registered block, grouped by category in
// registration order, uncategorized last; a lone group gets no heading.
func (c *CMS) blockPicker(s *admin.S, ctx *admin.Ctx, add func(kind string) *admin.ActionBuilder) admin.Node {
	var order []string
	groups := map[string][]admin.Node{}
	for _, kind := range c.blockOrder {
		// grouped by the key, so every locale groups alike; only the title is translated.
		category := ""
		if b, ok := c.blocks[kind].block.(Categorized); ok {
			category = b.Category()
		}
		if _, seen := groups[category]; !seen && category != "" {
			order = append(order, category)
		}
		groups[category] = append(groups[category], c.pickerCard(s, ctx, kind, add(kind)))
	}
	if len(groups[""]) > 0 {
		order = append(order, "")
	}
	sections := make([]admin.Node, 0, len(order))
	for _, category := range order {
		grid := s.Grid(admin.Breakpoints{MD: 2, XL: 3}, groups[category]...).Gap(3)
		if len(order) == 1 {
			sections = append(sections, grid)

			continue
		}
		title := ctx.Text(category)
		if title == "" {
			title = tr(ctx, "blocks_showcase.uncategorized")
		}
		sections = append(sections, s.Section(grid).Title(title).Variant("plain"))
	}

	return s.Stack(sections...)
}

func (c *CMS) pickerCard(s *admin.S, ctx *admin.Ctx, kind string, action *admin.ActionBuilder) admin.Node {
	rows := []admin.Node{
		s.Flex(s.DisplayText(c.kindLabel(ctx, kind)).Variant("subheading"), s.Spacer(), action.Label(tr(ctx, "pages.blocks.add"))).Align("center").Gap(2),
	}
	if d, ok := c.blocks[kind].block.(Described); ok && d.Description() != "" {
		rows = append(rows, muted(s, ctx.Text(d.Description())))
	}

	return s.Flex(rows...).Direction("col").Gap(2).Card()
}
