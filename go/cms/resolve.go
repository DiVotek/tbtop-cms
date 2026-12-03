package cms

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// ResolveContext is what a block, a field type or a layout can read while
// resolving: the request, the locale, the page and its type fields, and
// lookups (Page, PageURL, Media...) read once per request.
type ResolveContext struct {
	context.Context
	Locales Locales
	// Page is the page being rendered; nil for a layout.
	Page *PageRow
	// Fields are the page's resolved type fields, set before its blocks resolve.
	Fields map[string]any

	site *CMS
	now  time.Time
	memo *requestMemo
}

// requestMemo holds what one request has read, so each page, path or media
// row is read once however many blocks ask for it.
type requestMemo struct {
	pages  map[int64]*PageRow
	paths  map[string]map[int64]*string
	media  map[int64]*MediaRow
	shared map[int64]SharedBlockRow
	// collections resolved in this request, by key.
	collections map[string][]map[string]any
}

func (c *CMS) newResolveContext(ctx context.Context, locales Locales, at time.Time) *ResolveContext {
	return &ResolveContext{
		Context: ctx,
		Locales: locales,
		Fields:  map[string]any{},
		site:    c,
		now:     at,
		memo: &requestMemo{
			pages:       map[int64]*PageRow{},
			paths:       map[string]map[int64]*string{},
			media:       map[int64]*MediaRow{},
			collections: map[string][]map[string]any{},
		},
	}
}

// forPage is the same request (locale, lookups) for another page, or for
// none (a layout).
func (rc *ResolveContext) forPage(page *PageRow) *ResolveContext {
	out := *rc
	out.Page = page
	out.Fields = map[string]any{}

	return &out
}

// Locale is the locale being rendered.
func (rc *ResolveContext) Locale() string { return rc.Locales.Locale }

// Now is the time the request renders at (publish windows).
func (rc *ResolveContext) Now() time.Time { return rc.now }

// Field is one of the page's resolved type fields.
func (rc *ResolveContext) Field(name string) any { return rc.Fields[name] }

// ResolveFields is the default resolve of a form's nodes, for a block that
// resolves itself and adjusts the result (PHP parent::resolve).
func (rc *ResolveContext) ResolveFields(nodes []admin.Node, in Input) map[string]any {
	return resolveForm(rc, nodes, in)
}

// S is a fresh admin form builder for this request.
func (rc *ResolveContext) S() *admin.S { return admin.NewS(admin.NewCtx(rc)) }

// LivePage is a published page; nil when it is missing, a draft or outside
// its window.
func (rc *ResolveContext) LivePage(id int64) *PageRow {
	page := rc.anyPage(id)
	if page == nil || !page.IsLive(rc.now) {
		return nil
	}

	return page
}

func (rc *ResolveContext) anyPage(id int64) *PageRow {
	if page, ok := rc.memo.pages[id]; ok {
		return page
	}
	page, err := rc.site.store.page(rc, id)
	if err != nil {
		slog.WarnContext(rc, "cms.page_lookup_failed", "id", id, "error", err)
	}
	rc.memo.pages[id] = page

	return page
}

// prime reads the pages among ids that are not read yet, in one query.
func (rc *ResolveContext) prime(ids []int64) {
	var missing []int64
	for _, id := range ids {
		if _, ok := rc.memo.pages[id]; !ok && !slices.Contains(missing, id) {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return
	}
	rows, err := rc.site.store.pages(rc, missing)
	if err != nil {
		slog.WarnContext(rc, "cms.page_lookup_failed", "error", err)

		return
	}
	for _, id := range missing {
		rc.memo.pages[id] = nil
	}
	for i := range rows {
		rc.memo.pages[rows[i].ID] = &rows[i]
	}
}

// path is the page's path in locale; false without a slug there.
func (rc *ResolveContext) path(id int64, locale string) (string, bool) {
	byID := rc.memo.paths[locale]
	if byID == nil {
		byID = map[int64]*string{}
		rc.memo.paths[locale] = byID
	}
	if p, ok := byID[id]; ok {
		if p == nil {
			return "", false
		}

		return *p, true
	}
	found, err := rc.site.store.paths(rc, locale, []int64{id})
	if err != nil {
		slog.WarnContext(rc, "cms.page_path_lookup_failed", "id", id, "error", err)
	}
	if p, ok := found[id]; ok {
		byID[id] = &p

		return p, true
	}
	byID[id] = nil

	return "", false
}

// PageURL is the page's site URL (/uk/pro-nas) in this locale; false
// without a slug there.
func (rc *ResolveContext) PageURL(id int64) (string, bool) {
	path, ok := rc.path(id, rc.Locales.Locale)
	if !ok {
		return "", false
	}

	return rc.site.urlPath(path, rc.Locales.Locale, rc.Locales.Fallback), true
}

// SharedBlock is the shared block id; false when it does not exist. Every
// shared block is read once per request, on the first reference.
func (rc *ResolveContext) SharedBlock(id int64) (SharedBlockRow, bool) {
	if rc.memo.shared == nil {
		rc.memo.shared = map[int64]SharedBlockRow{}
		rows, err := rc.site.store.sharedBlocks(rc)
		if err != nil {
			slog.WarnContext(rc, "cms.shared_blocks_lookup_failed", "error", err)
		}
		for _, r := range rows {
			rc.memo.shared[r.ID] = r
		}
	}
	row, ok := rc.memo.shared[id]

	return row, ok
}

// resolvedBlock is one block ready for the site.
type resolvedBlock struct {
	ID    string
	Kind  string
	Props Props
}

func resolvedBlockList(blocks []resolvedBlock) []any {
	out := make([]any, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, map[string]any{"id": b.ID, "kind": b.Kind, "props": map[string]any(b.Props)})
	}

	return out
}

// resolveBlockList resolves a stored block list in order. A port of PHP
// BlockContentResolver: rows are ordered by sort (array index when missing,
// stable); inactive rows and rows of an unregistered kind are skipped; a
// block whose resolve fails is logged and left out, so the page still
// renders. A row "shared": id takes its data from that shared block; a
// missing one, or one of another kind, is skipped.
func (rc *ResolveContext) resolveBlockList(content []any) []resolvedBlock {
	type row struct {
		sort int64
		raw  map[string]any
	}
	var rows []row
	for i, raw := range content {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		sort := int64(i)
		if f, ok := m["sort"].(float64); ok && f == float64(int64(f)) {
			sort = int64(f)
		}
		rows = append(rows, row{sort, m})
	}
	slices.SortStableFunc(rows, func(a, b row) int { return int(a.sort - b.sort) })
	out := []resolvedBlock{}
	for _, r := range rows {
		if b, ok := rc.resolveOne(r.raw); ok {
			out = append(out, b)
		}
	}

	return out
}

// sharedRef is a block row's shared block id.
func sharedRef(raw map[string]any) (int64, bool) {
	v, ok := raw["shared"]
	if !ok || v == nil {
		return 0, false
	}

	return positiveID(v)
}

func (rc *ResolveContext) resolveOne(raw map[string]any) (resolvedBlock, bool) {
	kind, _ := raw["kind"].(string)
	id, _ := raw["id"].(string)
	if kind == "" || id == "" || raw["active"] == false {
		return resolvedBlock{}, false
	}
	entry, ok := rc.site.blocks[kind]
	if !ok {
		return resolvedBlock{}, false
	}
	data := asMap(raw["data"])
	if ref, ok := sharedRef(raw); ok {
		shared, found := rc.SharedBlock(ref)
		if !found || shared.Kind != kind {
			return resolvedBlock{}, false
		}
		data = shared.Data()
	}
	if data == nil {
		data = map[string]any{}
	}
	nodes := entry.fields(rc.S())
	input := Input(rc.Locales.Flatten(data, translatablePaths(nodes)))
	props, skip, err := rc.resolveBlock(entry, nodes, input)
	if skip {
		return resolvedBlock{}, false
	}
	if err != nil {
		slog.WarnContext(rc, "block.resolve_failed", "kind", kind, "id", id, "error", err)

		return resolvedBlock{}, false
	}

	return resolvedBlock{ID: id, Kind: kind, Props: props}, true
}

// resolveBlock is the block's props; skip true when its Resolve returned no
// data (nil or an empty list), which leaves the block out without a warning.
func (rc *ResolveContext) resolveBlock(entry *blockEntry, nodes []admin.Node, input Input) (props Props, skip bool, err error) {
	if entry.resolver == nil {
		return resolveForm(rc, nodes, input), false, nil
	}
	out, err := entry.resolver.call(rc, input)
	if err != nil {
		return nil, false, err
	}
	value, err := toJSONValue(out)
	if err != nil {
		return nil, false, err
	}
	switch v := value.(type) {
	case map[string]any:
		return maps.Clone(v), false, nil
	case nil:
		return nil, true, nil
	case []any:
		if len(v) == 0 {
			return nil, true, nil
		}
	}

	return Props{"value": value}, false, nil
}

// assembleSpec turns resolved blocks into the json-render spec
// <CmsRenderer> walks. A port of PageSpecAssembler.
func assembleSpec(blocks []resolvedBlock, rootKind string) map[string]any {
	const rootID = "$root"
	elements := map[string]any{}
	children := []any{}
	for _, b := range blocks {
		if _, dup := elements[b.ID]; b.ID == rootID || dup {
			slog.Warn("block.reserved_or_duplicate_id", "id", b.ID, "kind", b.Kind)

			continue
		}
		children = append(children, b.ID)
		props := b.Props
		if props == nil {
			props = Props{}
		}
		elements[b.ID] = map[string]any{"type": b.Kind, "props": map[string]any(props)}
	}
	elements[rootID] = map[string]any{"type": rootKind, "props": map[string]any{}, "children": children}

	return map[string]any{"root": rootID, "elements": elements}
}
