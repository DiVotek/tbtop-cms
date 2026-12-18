package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	"go.laravel.com/schema"
	"go.laravel.com/web"
)

const tableLiveComponents = "tbtop_live_components"

// LiveComponentRow is a live component: its draft source and the source the
// site runs (nil until the first publish).
type LiveComponentRow struct {
	ID              int64      `db:"id"`
	Name            string     `db:"name"`
	DraftSource     string     `db:"draft_source"`
	PublishedSource *string    `db:"published_source"`
	LockVersion     int64      `db:"lock_version"`
	PublishedAt     *time.Time `db:"published_at"`
	CreatedAt       *time.Time `db:"created_at"`
	UpdatedAt       *time.Time `db:"updated_at"`
}

// TableName is the model's table.
func (LiveComponentRow) TableName() string { return tableLiveComponents }

func createLiveComponents(ctx context.Context) error {
	return createIfMissing(ctx, tableLiveComponents, func(t *schema.Blueprint) {
		t.ID()
		t.String("name").Unique()
		t.LongText("draft_source")
		t.LongText("published_source").Nullable()
		t.Integer("lock_version").Unsigned().Default(0)
		t.Timestamp("published_at").Nullable()
		t.Timestamps()
	})
}

// liveState is the compiled live components of this process.
type liveState struct {
	mu     sync.Mutex
	loaded bool
	// builds are every source compiled so far, by hash: the published ones
	// and the drafts an agent saved.
	builds map[string]*liveBuild
}

var liveName = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{1,63}$`)

// liveBlock is the Block of a published live component.
type liveBlock struct {
	name  string
	build *liveBuild
}

func (b liveBlock) Kind() string        { return b.name }
func (b liveBlock) Label() string       { return b.name }
func (b liveBlock) Category() string    { return "live" }
func (b liveBlock) Description() string { return "Live component, written by an agent." }

// Form is the module's `fields` as admin fields.
func (b liveBlock) Form(s *admin.S) []admin.Node {
	nodes := make([]admin.Node, 0, len(b.build.fields))
	for _, f := range b.build.fields {
		switch f.Type {
		case "text":
			nodes = append(nodes, liveOpts(s.Text(f.Name), f))
		case "textarea":
			nodes = append(nodes, liveOpts(s.Textarea(f.Name), f))
		case "number":
			nodes = append(nodes, liveOpts(s.Number(f.Name), f))
		case "boolean":
			nodes = append(nodes, liveOpts(s.Boolean(f.Name), f))
		case "select":
			choices := make([]admin.Choice, len(f.Options))
			for i, o := range f.Options {
				choices[i] = admin.Choice{Value: o, Label: o}
			}
			nodes = append(nodes, liveOpts(s.Select(f.Name).Options(choices...), f))
		}
	}

	return nodes
}

type liveFieldBuilder[F any] interface {
	admin.Node
	Label(string) F
	HelperText(string) F
	Translatable(...bool) F
	Required() F
	Default(any) F
}

func liveOpts[F liveFieldBuilder[F]](field F, f liveField) admin.Node {
	if f.Label != "" {
		field = field.Label(f.Label)
	}
	if f.Help != "" {
		field = field.HelperText(f.Help)
	}
	if f.Translatable {
		field = field.Translatable()
	}
	if f.Required {
		field = field.Required()
	}
	if f.Default != nil {
		field = field.Default(f.Default)
	}

	return field
}

// liveSrc is the URL the browser imports a build from.
func liveSrc(hash string) string { return "/_cms/ui/" + hash + ".js" }

// ensureLive compiles and registers the published live components once per
// process; a failure is retried on the next request.
func (c *CMS) ensureLive(ctx context.Context) error {
	if !c.cfg.Live {
		return nil
	}
	c.live.mu.Lock()
	defer c.live.mu.Unlock()
	if c.live.loaded {
		return nil
	}
	rows, err := db.Table(tableLiveComponents).WhereNotNull("published_source").OrderBy("name").Get[LiveComponentRow](ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		build, errs := c.compileLiveLocked(ctx, row.Name, *row.PublishedSource)
		if len(errs) > 0 {
			report(ctx, fmt.Errorf("%s", strings.Join(errs, "; ")), "compiling a live component", "cms.live.name", row.Name)

			continue
		}
		if err := c.registerLive(row.Name, build); err != nil {
			report(ctx, err, "registering a live component", "cms.live.name", row.Name)
		}
	}
	c.live.loaded = true

	return nil
}

// compileLiveLocked compiles source, or takes the build of the same source
// from before; c.live.mu is held.
func (c *CMS) compileLiveLocked(ctx context.Context, name, source string) (*liveBuild, []string) {
	if b, ok := c.live.builds[liveHash(source)]; ok {
		return b, nil
	}
	b, errs := compileLive(ctx, name, source)
	if len(errs) > 0 {
		return nil, errs
	}
	if c.live.builds == nil {
		c.live.builds = map[string]*liveBuild{}
	}
	c.live.builds[b.hash] = b

	return b, nil
}

// registerLive puts the build in the block registry under name.
func (c *CMS) registerLive(name string, build *liveBuild) error {
	entry, err := newBlockEntry(liveBlock{name: name, build: build})
	if err != nil {
		return err
	}
	entry.live = build
	if !c.swapBlock(entry) {
		return fmt.Errorf("block [%s] is the host's, not a live component", name)
	}

	return nil
}

// liveMiddleware loads the live components before the first site or admin
// request reads the block kinds.
func (c *CMS) liveMiddleware() web.Middleware {
	return web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		if err := c.ensureLive(r.Context()); err != nil {
			report(r.Context(), err, "loading live components")
		}

		return next(r)
	})
}

// serveLive answers /_cms/ui/{file}: a compiled browser module by hash.
// The hash is of the source, so the answer never changes.
func (c *CMS) serveLive(r *web.Request) *web.Response {
	hash := strings.TrimSuffix(r.PathValue("file"), ".js")
	c.live.mu.Lock()
	b, ok := c.live.builds[hash]
	c.live.mu.Unlock()
	if !ok {
		return web.Abort(404)
	}

	return web.Text(b.browser).
		WithHeader("Content-Type", "text/javascript; charset=utf-8").
		WithHeader("Cache-Control", "public, max-age=31536000, immutable")
}

// resolveLive is a live block's props: its fields resolved by kind, then
// what its loader returns on top.
func (rc *ResolveContext) resolveLive(b *liveBuild, nodes []admin.Node, input Input) (Props, error) {
	props := resolveForm(rc, nodes, input)
	if !b.loader {
		return props, nil
	}
	in, err := json.Marshal(map[string]any{"props": map[string]any(props), "locale": rc.Locale()})
	if err != nil {
		return nil, err
	}
	expr := fmt.Sprintf(`const __in = %s;
const cms = { pages: (a) => JSON.parse(__pages(JSON.stringify(a ?? {}))) };
JSON.stringify(__mod.loader({ ...__in, cms }) ?? {})`, in)
	raw, err := runLiveVM(rc, b.server, expr, map[string]func(string) (any, error){"__pages": rc.livePages})
	if err != nil {
		return nil, fmt.Errorf("live component loader: %w", err)
	}
	var loaded map[string]any
	if err := json.Unmarshal([]byte(raw), &loaded); err != nil {
		return nil, fmt.Errorf("live component loader must return an object: %w", err)
	}
	out := maps.Clone(props)
	if out == nil {
		out = Props{}
	}
	maps.Copy(out, loaded)

	return out, nil
}

// livePages is cms.pages({type, limit}) in a loader: links to the live
// pages of a type.
func (rc *ResolveContext) livePages(raw string) (any, error) {
	var args struct {
		Type  string `json:"type"`
		Limit int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return nil, err
	}
	pages, err := rc.PagesOf(args.Type)
	if err != nil {
		return nil, err
	}
	if args.Limit > 0 && len(pages) > args.Limit {
		pages = pages[:args.Limit]
	}

	return rc.pageLinks(pages)
}
