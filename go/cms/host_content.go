package cms

import (
	"context"
	"strconv"
)

/* Layout, settings and collection writes for host code (a seeder, an import):
the layouts, settings and collections API calls run in process with no token,
as site.Pages() runs the pages API's. A write checks the form's rules, bumps
the content cache and goes to the audit log, which a db.Table write skips. A
refusal is a *PageWriteError: Status 404 (no such layout, area, group or
entry) or 422 (Errors by input key, "values.phone", "data.name"). */

// HostLayouts writes layouts as the API does; see site.Layouts().
type HostLayouts struct{ c *CMS }

// Layouts writes layouts (Design → Layouts) from host code with the layouts
// API's rules: Update is PATCH /layouts/{layout}, SetBlocks PUT
// /layouts/{layout}/areas/{area}.
func (c *CMS) Layouts() HostLayouts { return HostLayouts{c} }

// Update writes only the layout's own fields in values (the keys of its form,
// translatable ones by locale) and answers the layout as GET /layouts/{layout}
// gives it.
func (l HostLayouts) Update(ctx context.Context, layout string, values map[string]any) (map[string]any, error) {
	return l.c.hostCall(ctx, map[string]string{"layout": layout}, map[string]any{"values": values}, (*apiCall).updateLayout)
}

// SetBlocks replaces the block list of the layout's area (a Blocks field of
// its form), as site.Pages().SetBlocks takes a page's.
func (l HostLayouts) SetBlocks(ctx context.Context, layout, area string, blocks []any) (map[string]any, error) {
	if blocks == nil {
		blocks = []any{}
	}

	return l.c.hostCall(ctx, map[string]string{"layout": layout, "area": area}, map[string]any{"blocks": blocks}, (*apiCall).putLayoutBlocks)
}

// SaveSettings writes only the keys of values into the settings group (Site,
// SEO, a host's own group), with the group's rules, as PATCH
// /settings/{group}; it answers the group's values.
func (c *CMS) SaveSettings(ctx context.Context, group string, values map[string]any) (map[string]any, error) {
	return c.hostCall(ctx, map[string]string{"group": group}, map[string]any{"values": values}, (*apiCall).saveSettings)
}

// HostEntries writes collection entries as the API does; see site.Entries().
type HostEntries struct{ c *CMS }

// Entries reads and writes a collection's entries from host code with the
// collections API's rules. An entry answers as the API gives it: id, status,
// lock_version, title, data, created_at, updated_at.
func (c *CMS) Entries() HostEntries { return HostEntries{c} }

// List is every entry of the collection, drafts too, in the editor's order:
// what a seeder reads to skip an entry it already wrote.
func (e HostEntries) List(ctx context.Context, collection string) ([]map[string]any, error) {
	list := []map[string]any{}
	// The API answers a page at a time: read them all.
	for page := 1; ; page++ {
		out, err := e.c.hostCall(ctx, map[string]string{"collection": collection}, map[string]any{"page": page, "per_page": 100}, (*apiCall).entries)
		if err != nil {
			return nil, err
		}
		for _, item := range anyList(out["data"]) {
			list = append(list, asMap(item))
		}
		last, _ := asInteger(asMap(out["meta"])["last_page"])
		if int64(page) >= last {
			return list, nil
		}
	}
}

// Create adds an entry from {data, status}: status published unless
// "draft" is given.
func (e HostEntries) Create(ctx context.Context, collection string, body map[string]any) (map[string]any, error) {
	return e.c.hostCall(ctx, map[string]string{"collection": collection}, body, (*apiCall).createEntry)
}

// Update writes only the keys of {data, status} sent.
func (e HostEntries) Update(ctx context.Context, collection string, id int64, body map[string]any) (map[string]any, error) {
	return e.c.hostCall(ctx, entryParams(collection, id), body, (*apiCall).updateEntry)
}

// Delete moves the entry to the trash: pages and blocks that picked it stop
// showing it, List leaves it out. An admin deletes it for good.
func (e HostEntries) Delete(ctx context.Context, collection string, id int64) error {
	_, err := e.c.hostCall(ctx, entryParams(collection, id), map[string]any{}, (*apiCall).deleteEntry)

	return err
}

// Restore brings a deleted entry back from the trash as it was, a published
// one on the site again; a 404 refusal when it is not there.
func (e HostEntries) Restore(ctx context.Context, collection string, id int64) (map[string]any, error) {
	return e.c.hostCall(ctx, entryParams(collection, id), map[string]any{}, (*apiCall).restoreEntry)
}

func entryParams(collection string, id int64) map[string]string {
	return map[string]string{"collection": collection, "entry": strconv.FormatInt(id, 10)}
}
