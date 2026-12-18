package cms

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/web"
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
	// batch is the request's loads, shared with forPage copies.
	batch *batcher
	// task is the goroutine this context resolves on.
	task *task
	// formPage is the page a layout wraps, which its named forms post from.
	formPage *PageRow
	// collections resolved in this request, by key.
	collections *onceMap[[]map[string]any]
	// identity is the site identity, read once per request.
	identity *onceMap[Identity]
	// request is the site request being rendered; nil outside one.
	request *web.Request
	// paging is the rendered page and its own paged archive.
	paging *paging
	// source is the rendered page's source object (SourceBacked); nil off it.
	source any
}

// byID points at each of rows by its id.
func byID[T any](rows []T, id func(*T) int64) map[int64]*T {
	out := make(map[int64]*T, len(rows))
	for i := range rows {
		out[id(&rows[i])] = &rows[i]
	}

	return out
}

// The cms's own lookups, batched like a host's sources.
var (
	pageSource = NewSource(func(ctx context.Context, ids []int64) (map[int64]*PageRow, error) {
		rows, err := store{}.pages(ctx, ids)

		return byID(rows, func(r *PageRow) int64 { return r.ID }), err
	})
	// pathSource is a page's path in every locale, by locale: the
	// alternates, the breadcrumbs and a link read one query between them.
	pathSource = NewSource(func(ctx context.Context, ids []int64) (map[int64]map[string]string, error) {
		rows, err := store{}.slugs(ctx, ids)
		out := map[int64]map[string]string{}
		for _, r := range rows {
			if out[r.PageID] == nil {
				out[r.PageID] = map[string]string{}
			}
			out[r.PageID][r.Locale] = r.Path
		}

		return out, err
	})
	mediaSource = NewSource(func(ctx context.Context, ids []int64) (map[int64]*MediaRow, error) {
		rows, err := store{}.media(ctx, ids)

		return byID(rows, func(r *MediaRow) int64 { return r.ID }), err
	})
	// sharedSource reads every shared block on the first reference.
	sharedSource = NewSource(func(ctx context.Context, _ []int64) (map[int64]SharedBlockRow, error) {
		rows, err := store{}.sharedBlocks(ctx)
		out := make(map[int64]SharedBlockRow, len(rows))
		for _, r := range rows {
			out[r.ID] = r
		}

		return out, err
	})
)

func (c *CMS) newResolveContext(ctx context.Context, locales Locales, at time.Time) *ResolveContext {
	batch, root := newBatcher(ctx)

	return &ResolveContext{
		Context:     ctx,
		Locales:     locales,
		Fields:      map[string]any{},
		site:        c,
		now:         at,
		batch:       batch,
		task:        root,
		collections: &onceMap[[]map[string]any]{},
		identity:    &onceMap[Identity]{},
		request:     requestOf(ctx),
		paging:      &paging{},
	}
}

func requestOf(ctx context.Context) *web.Request {
	r, _ := ctx.(*web.Request)

	return r
}

// forPage is the same request (locale, lookups) for another page, or for
// none (a layout).
func (rc *ResolveContext) forPage(page *PageRow) *ResolveContext {
	out := *rc
	if rc.Page != nil {
		out.formPage = rc.Page
	}
	out.Page = page
	out.Fields = map[string]any{}
	// A layout resolves without the page's source.
	if page == nil {
		out.source = nil
	}

	return &out
}

// resolvingKey is the context key a ResolveContext answers with itself, so
// a context made from it (context.WithValue, a host's own wrapper) still
// leads back to the page being rendered.
type resolvingKey struct{}

// Value is the embedded context's value under key; the cms's own key leads
// back to rc.
func (rc *ResolveContext) Value(key any) any {
	if key == (resolvingKey{}) {
		return rc
	}

	return rc.Context.Value(key)
}

// resolvingFrom is the ResolveContext ctx was made from; nil outside a
// page or layout being resolved.
func resolvingFrom(ctx context.Context) *ResolveContext {
	rc, _ := ctx.Value(resolvingKey{}).(*ResolveContext)

	return rc
}

// LocalesOf are the locales of the page or layout ctx resolves (ctx a
// ResolveContext or made from one); false elsewhere, as in a JSON route,
// where the caller picks the language itself.
func LocalesOf(ctx context.Context) (Locales, bool) {
	if rc := resolvingFrom(ctx); rc != nil {
		return rc.Locales, true
	}

	return Locales{}, false
}

// Locale is the locale being rendered.
func (rc *ResolveContext) Locale() string { return rc.Locales.Locale }

// Now is the time the request renders at (publish windows).
func (rc *ResolveContext) Now() time.Time { return rc.now }

// Request is the site request being rendered; nil when the cms resolves
// outside one (the SEO report, the sitemap, llms.txt, the admin's SEO preview).
func (rc *ResolveContext) Request() *web.Request { return rc.request }

// Query is the request's query parameter name (?kind=news, ?page=2); "" when
// it is missing or there is no request.
func (rc *ResolveContext) Query(name string) string {
	if rc.request == nil {
		return ""
	}

	return rc.request.URL.Query().Get(name)
}

// Field is one of the page's resolved type fields.
func (rc *ResolveContext) Field(name string) any { return rc.Fields[name] }

// ResolveFields is the default resolve of a form's nodes, for a block that
// resolves itself and adjusts the result.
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
	page, _, err := rc.Load(pageSource, id)
	if err != nil {
		report(rc, err, "reading a page", "cms.page.id", id)
	}

	return page
}

// prime reads the pages among ids that are not read yet, in one wave.
func (rc *ResolveContext) prime(ids []int64) {
	if _, err := rc.LoadMany(pageSource, ids); err != nil {
		report(rc, err, "reading pages")
	}
}

// path is the page's path in locale; false without a slug there.
func (rc *ResolveContext) path(id int64, locale string) (string, bool) {
	paths, _, err := rc.Load(pathSource, id)
	if err != nil {
		report(rc, err, "reading a page path", "cms.page.id", id)
	}
	p, ok := paths[locale]

	return p, ok
}

// primePaths reads the paths of the pages among ids not read yet, in one wave.
func (rc *ResolveContext) primePaths(ids []int64) {
	if _, err := rc.LoadMany(pathSource, ids); err != nil {
		report(rc, err, "reading page paths")
	}
}

// primeSystemPages reads the rows behind keys in one wave.
func (rc *ResolveContext) primeSystemPages(keys ...string) {
	var ids []int64
	for _, key := range keys {
		if id, ok, err := rc.site.store.systemPageID(rc, key); err == nil && ok {
			ids = append(ids, id)
		}
	}
	rc.prime(ids)
}

// systemPage is the row behind a system page key, live or not; nil before
// it exists. The key's id is cached with the content, the row read with the
// request's other pages.
func (rc *ResolveContext) systemPage(key string) *PageRow {
	id, ok, err := rc.site.store.systemPageID(rc, key)
	if err != nil {
		report(rc, err, "reading a system page", "cms.system_page", key)
	}
	if !ok {
		return nil
	}

	return rc.anyPage(id)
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
	row, ok, err := rc.Load(sharedSource, id)
	if err != nil {
		report(rc, err, "reading shared blocks")
	}

	return row, ok
}

// resolvedBlock is one block ready for the site.
type resolvedBlock struct {
	ID    string
	Kind  string
	Props Props
	// Live is a live component's module URL; the client imports it.
	Live string
	// LiveCSS is its stylesheet's URL; "" for none.
	LiveCSS string
}

func resolvedBlockList(blocks []resolvedBlock) []any {
	out := make([]any, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, map[string]any{"id": b.ID, "kind": b.Kind, "props": map[string]any(b.Props)})
	}

	return out
}

// resolveBlockList resolves a stored block list in order. A row "shared": id
// takes its data from that shared block; a missing one, or one of another kind,
// is skipped.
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
	resolved := make([]resolvedBlock, len(rows))
	kept := make([]bool, len(rows))
	rc.parallel(len(rows), func(rc *ResolveContext, i int) {
		resolved[i], kept[i] = rc.resolveOne(rows[i].raw)
	})
	out := []resolvedBlock{}
	for i, b := range resolved {
		if kept[i] {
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
	entry, ok := rc.site.blockMap()[kind]
	if !ok {
		return resolvedBlock{}, false
	}
	rc, span := rc.traced("cms.block", "cms.block.kind", kind, "cms.block.id", id)
	defer span.End()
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
		report(rc, err, "resolving a block")

		return resolvedBlock{}, false
	}

	block := resolvedBlock{ID: id, Kind: kind, Props: props}
	if entry.live != nil {
		block.Live, block.LiveCSS = liveSrc(entry.live.hash), liveCSS(entry.live)
	}

	return block, true
}

// resolveBlock is the block's props; skip true when its Resolve returned no
// data (nil or an empty list), which leaves the block out without a warning.
func (rc *ResolveContext) resolveBlock(entry *blockEntry, nodes []admin.Node, input Input) (props Props, skip bool, err error) {
	if entry.live != nil {
		props, err := rc.resolveLive(entry.live, nodes, input)

		return props, false, err
	}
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
// <CmsRenderer> walks.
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
		if b.Live != "" {
			live := map[string]any{"kind": b.Kind, "src": b.Live, "props": map[string]any(props)}
			if b.LiveCSS != "" {
				live["css"] = b.LiveCSS
			}
			elements[b.ID] = map[string]any{"type": "LiveComponent", "props": live}

			continue
		}
		elements[b.ID] = map[string]any{"type": b.Kind, "props": map[string]any(props)}
	}
	elements[rootID] = map[string]any{"type": rootKind, "props": map[string]any{}, "children": children}

	return map[string]any{"root": rootID, "elements": elements}
}
