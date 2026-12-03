package cms

import "fmt"

// PageTemplate gives a page type its default blocks (PHP template()): a page
// made in the admin or through the API starts with a copy, unless it inherits
// a category's starter blocks, and a page whose content is null renders them.
// Each block names its kind; id, active, sort and data may be left out. The
// page is the one being made or rendered (unsaved when new).
//
//	func (Landing) Template(*cms.PageRow) []map[string]any {
//		return []map[string]any{{"kind": "hero"}, {"kind": "faq", "data": map[string]any{"items": []any{}}}}
//	}
type PageTemplate interface {
	Template(page *PageRow) []map[string]any
}

// typeTemplate is the template of the page's base type; nil without one.
func (c *CMS) typeTemplate(page *PageRow) []map[string]any {
	e, ok := c.pageTypes[page.Type]
	if !ok {
		return nil
	}
	t, ok := e.pageType.(PageTemplate)
	if !ok {
		return nil
	}

	return t.Template(page)
}

// templateContent is a new page's copy of its type's template (PHP
// TypeTemplateContent): each block gets a fresh id, active, its position as
// sort and empty data unless the template sets them; nil without a template.
func (c *CMS) templateContent(page *PageRow) []any {
	return normalizeTemplate(c.typeTemplate(page), func(int) string { return newBlockID() })
}

// renderedContent is what the site renders: the stored content, or the
// type's template when the content is null (PHP PageController). Template
// blocks without an id get a stable one, so a render keys them the same way.
func (c *CMS) renderedContent(page *PageRow) []any {
	if page.RawContent != nil && *page.RawContent != "null" {
		return page.Content()
	}

	return normalizeTemplate(c.typeTemplate(page), func(i int) string { return fmt.Sprintf("template-%d", i) })
}

func normalizeTemplate(blocks []map[string]any, id func(int) string) []any {
	if len(blocks) == 0 {
		return nil
	}
	out := make([]any, len(blocks))
	for i, b := range blocks {
		row := map[string]any{"active": true, "sort": i, "data": map[string]any{}}
		for k, v := range b {
			row[k] = v
		}
		if _, ok := row["id"].(string); !ok || row["id"] == "" {
			row["id"] = id(i)
		}
		out[i] = row
	}

	return out
}
