package cms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/DiVotek/tbtop-cms/go/cms/sitetw"
	"github.com/DiVotek/tbtop-cms/go/cms/uisdk"
	"github.com/evanw/esbuild/pkg/api"
	"go.laravel.com/db"
	"go.laravel.com/schema"
	"go.laravel.com/web"
)

/* Site files (Config.SiteCode): the site's front as TSX files kept in the
database, which an agent writes through MCP. A page is its row (slug, status,
texts for lists and SEO) plus code at pages/{id}.tsx, or pages/{id}.{locale}.tsx
for one language; templates/{type}.tsx goes around the code of every page of a
type and layout/Shell.tsx around every page with code. Files import each other
as "@site/components/Faq".

The drafts are a working tree; a publish records every path with the hash of
its source as a release, and the site renders the newest release.

Each file compiles once, alone. Its imports of other site files stay
placeholders until linkFile writes the imported module's URL in them, and a
module's URL is the hash of its source and of the URLs it imports: a change in
Faq gives the pages that import it new URLs without compiling them again. */

const (
	tableSiteFiles    = "tbtop_site_files"
	tableSiteBlobs    = "tbtop_site_blobs"
	tableSiteReleases = "tbtop_site_releases"
	tableSiteModules  = "tbtop_site_modules"
)

// SiteFileRow is a draft file of the site's front.
type SiteFileRow struct {
	ID          int64      `db:"id"`
	Path        string     `db:"path"`
	Source      string     `db:"source"`
	LockVersion int64      `db:"lock_version"`
	UpdatedAt   *time.Time `db:"updated_at"`
}

// TableName is the model's table.
func (SiteFileRow) TableName() string { return tableSiteFiles }

// SiteReleaseRow is one publish: Manifest is the source hash of every path.
type SiteReleaseRow struct {
	ID        int64      `db:"id"`
	Note      string     `db:"note"`
	Manifest  string     `db:"manifest"`
	CreatedAt *time.Time `db:"created_at"`
}

// TableName is the model's table.
func (SiteReleaseRow) TableName() string { return tableSiteReleases }

type siteBlobRow struct {
	Hash   string `db:"hash"`
	Source string `db:"source"`
}

// siteModuleRow is a linked module of a published page: it outlives the
// process and the release, for a browser that holds an older page.
type siteModuleRow struct {
	Hash string `db:"hash"`
	JS   string `db:"js"`
	SSR  string `db:"ssr"`
	CSS  string `db:"css"`
}

func createSiteFiles(ctx context.Context) error {
	if err := createIfMissing(ctx, tableSiteFiles, func(t *schema.Blueprint) {
		t.ID()
		t.String("path").Length(191).Unique()
		t.LongText("source")
		t.Integer("lock_version").Unsigned().Default(0)
		t.Timestamp("updated_at").Nullable()
	}); err != nil {
		return err
	}
	if err := createIfMissing(ctx, tableSiteBlobs, func(t *schema.Blueprint) {
		t.String("hash").Length(64).Primary()
		t.LongText("source")
	}); err != nil {
		return err
	}
	if err := createIfMissing(ctx, tableSiteReleases, func(t *schema.Blueprint) {
		t.ID()
		t.String("note")
		t.LongText("manifest")
		t.Timestamp("created_at").Nullable()
	}); err != nil {
		return err
	}

	if err := createIfMissing(ctx, tableSiteModules, func(t *schema.Blueprint) {
		t.String("hash").Length(16).Primary()
		t.LongText("js")
		t.LongText("ssr")
		t.LongText("css")
	}); err != nil {
		return err
	}

	return createIfMissing(ctx, tableSiteTexts, func(t *schema.Blueprint) {
		t.ID()
		t.BigInteger("page_id")
		t.String("locale").Length(16)
		t.LongText("text")
		t.Unique("page_id", "locale")
	})
}

var (
	sitePath   = regexp.MustCompile(`^(theme\.css|(layout|components|ui|templates|pages|forms)(/[A-Za-z0-9_-]+)*/[A-Za-z0-9._-]+\.tsx)$`)
	siteImport = regexp.MustCompile(`^@site/((?:layout|components|ui|templates|pages|forms)/[A-Za-z0-9._/-]+)$`)
	siteSlot   = regexp.MustCompile(`@@site:([^@"]+)@@`)
	// siteRef finds the ids a file links to, which the cms resolves before
	// the render: they must be written as literals.
	siteRef = regexp.MustCompile(`\b(link|media)\(\s*["']?([A-Za-z0-9-]+)["']?\s*\)`)
)

func siteSlotOf(path string) string { return "@@site:" + path + "@@" }

// siteState is the site files of this process.
type siteState struct {
	mu sync.Mutex
	// compiled are the files compiled so far, by path, source and host API.
	compiled map[string]*siteCompiled
	css      map[string]string
	// published is the newest release's files.
	published *siteView
	stored    map[string]bool
	// texts are siteText's answers by module and props.
	texts map[string]*siteText
}

// siteCompiled is a file compiled for the three targets, its imports of
// other site files still placeholders.
type siteCompiled struct {
	browser, ssr, server string
	deps                 []string
	// ui are the @ui-sdk/react entries it imports.
	ui   []string
	errs []string
}

// siteView is one state of the files: a release, or the drafts.
type siteView struct {
	release int64
	files   map[string]string
	mu      sync.Mutex
	linked  map[string]*siteLinked
}

// siteLinked is a file with the URLs of its imports written in; closure is
// its modules in load order, itself last.
type siteLinked struct {
	path    string
	build   *siteBuild
	closure []*siteLinked
	ui      []string
}

type siteErrors []string

func (e siteErrors) Error() string { return strings.Join(e, "\n") }

func newSiteView(files map[string]string) *siteView {
	return &siteView{files: files, linked: map[string]*siteLinked{}}
}

func shortHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))

	return hex.EncodeToString(sum[:8])
}

// siteStub is a module data() runs without: the components around it.
const siteStub = "module.exports = new Proxy({}, { get: () => () => null });"

// uiSrc is the URL of a browser file of @ui-sdk/react. A page loads the
// entries it imports, so the library is in no site's bundle.
func uiSrc(file string) string { return "/_cms/ui-sdk/" + uisdk.Hash() + "/" + file }

// uiSSR is the library for the server render, as a module of its own.
var uiSSR = sync.OnceValue(func() *siteBuild {
	return &siteBuild{hash: shortHash("ui-sdk", uisdk.Hash()), ssr: uisdk.SSR()}
})

func (c *CMS) serveUI(r *web.Request) *web.Response {
	raw, ok := uisdk.Browser(r.PathValue("file"))
	if !ok {
		return web.Abort(404)
	}
	// A tab or a cached page from before a deploy asks for the version it was
	// rendered with: it gets this one, not a dead page, and does not keep it.
	cache := "no-store"
	if r.PathValue("hash") == uisdk.Hash() {
		cache = "public, max-age=31536000, immutable"
	}

	return web.Text(string(raw)).
		WithHeader("Content-Type", "text/javascript; charset=utf-8").
		WithHeader("Cache-Control", cache)
}

// sitePlugin leaves imports of site files as placeholders and hands the rest
// to the site files' plugin.
func sitePlugin(target siteTarget, deps, ui map[string]bool) api.Plugin {
	return api.Plugin{Name: "tbtop-site", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: `^@site/.+/`}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			m := siteImport.FindStringSubmatch(args.Path)
			if m == nil {
				return api.OnResolveResult{}, nil
			}
			path := strings.TrimSuffix(m[1], ".tsx") + ".tsx"
			deps[path] = true
			if target == forBrowser {
				return api.OnResolveResult{Path: siteSlotOf(path), External: true}, nil
			}

			return api.OnResolveResult{Path: path, Namespace: "tbtop-site"}, nil
		})
		b.OnResolve(api.OnResolveOptions{Filter: `^@ui-sdk/`}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			name := strings.TrimPrefix(args.Path, "@ui-sdk/react/")
			if !uisdk.Has(name) {
				return api.OnResolveResult{}, fmt.Errorf("import %q does not exist; @ui-sdk/react/ has %s", args.Path, strings.Join(uisdk.Names(), ", "))
			}
			ui[name] = true
			if target == forBrowser {
				return api.OnResolveResult{Path: uiSrc(name + ".js"), External: true}, nil
			}

			return api.OnResolveResult{Path: name, Namespace: "@ui-sdk/react"}, nil
		})
		b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "@ui-sdk/react"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			contents := siteStub
			if target == forSSR {
				// Named exports, so that esbuild refuses an import the library
				// has not, also where no page renders it.
				contents = fmt.Sprintf("const m = globalThis.__tbtopSite.uiSDK[%q];\n", args.Path)
				for _, name := range uisdk.Exports(args.Path) {
					contents += fmt.Sprintf("export const %s = m.%s;\n", name, name)
				}
			}

			return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS}, nil
		})
		b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "tbtop-site"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			contents := siteStub
			if target == forSSR {
				contents = fmt.Sprintf("module.exports = globalThis.__tbtopSite.files[%q];", siteSlotOf(args.Path))
			}

			return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS}, nil
		})
	}}
}

func (c *CMS) compileSiteFile(path, source string) *siteCompiled {
	env := c.siteEnv()
	key := shortHash(path, source, env.dataJS, env.actionsJS)
	c.files.mu.Lock()
	defer c.files.mu.Unlock()
	if got, ok := c.files.compiled[key]; ok {
		return got
	}
	out := &siteCompiled{}
	deps, ui := map[string]bool{}, map[string]bool{}
	for target, into := range map[siteTarget]*string{forBrowser: &out.browser, forData: &out.server, forSSR: &out.ssr} {
		code, errs := esbuildSite(env, strings.TrimSuffix(path, ".tsx"), source, target, sitePlugin(target, deps, ui))
		if len(errs) > 0 {
			out.errs = errs

			break
		}
		if target == forBrowser && siteServerExport.MatchString(source) {
			var err error
			if code, err = browserOnly(code); err != nil {
				out.errs = []string{path + ": " + err.Error()}

				break
			}
		}
		*into = code
	}
	out.deps, out.ui = slices.Sorted(maps.Keys(deps)), slices.Sorted(maps.Keys(ui))
	if c.files.compiled == nil {
		c.files.compiled = map[string]*siteCompiled{}
	}
	c.files.compiled[key] = out

	return out
}

// linkFile is the file at path with its imports linked.
func (c *CMS) linkFile(v *siteView, path string) (*siteLinked, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	return c.linkLocked(v, path, v.files[path], nil)
}

// linkEntry links a module the cms writes itself, around files of v.
func (c *CMS) linkEntry(v *siteView, path, source string) (*siteLinked, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	return c.linkLocked(v, path, source, nil)
}

func (c *CMS) linkLocked(v *siteView, path, source string, from []string) (*siteLinked, error) {
	if got, ok := v.linked[path]; ok {
		return got, nil
	}
	if slices.Contains(from, path) {
		return nil, siteErrors{"import cycle: " + strings.Join(append(from, path), " -> ")}
	}
	compiled := c.compileSiteFile(path, source)
	if len(compiled.errs) > 0 {
		return nil, siteErrors(compiled.errs)
	}
	urls := map[string]string{}
	out := &siteLinked{path: path, ui: slices.Clone(compiled.ui)}
	parts := []string{path, compiled.browser}
	for _, dep := range compiled.deps {
		src, ok := v.files[dep]
		if !ok {
			return nil, siteErrors{fmt.Sprintf("%s: imports %s, which does not exist", path, dep)}
		}
		linked, err := c.linkLocked(v, dep, src, append(slices.Clone(from), path))
		if err != nil {
			return nil, err
		}
		urls[dep] = moduleSrc(linked.build.hash)
		parts = append(parts, urls[dep])
		out.ui = append(out.ui, linked.ui...)
		for _, m := range linked.closure {
			if !slices.Contains(out.closure, m) {
				out.closure = append(out.closure, m)
			}
		}
	}
	link := func(code string) string {
		return siteSlot.ReplaceAllStringFunc(code, func(slot string) string {
			return urls[siteSlot.FindStringSubmatch(slot)[1]]
		})
	}
	b := &siteBuild{hash: shortHash(parts...), server: compiled.server, browser: link(compiled.browser)}
	src := moduleSrc(b.hash)
	b.ssr = link(compiled.ssr) + fmt.Sprintf(";\n(globalThis.__tbtopSite.files ??= {})[%q] = globalThis.__tbtopFile(__mod, %q);\n(globalThis.__tbtopSite.components ??= {})[%q] = globalThis.__tbtopSite.files[%q].default;\n", src, path, src, src)
	out.build = b
	slices.Sort(out.ui)
	if out.ui = slices.Compact(out.ui); len(out.ui) > 0 {
		c.keepBuild(uiSSR())
	}
	out.closure = append(out.closure, out)
	v.linked[path] = out
	c.keepBuild(b)

	return out, nil
}

// keepBuild serves b at its URL from this process.
func (c *CMS) keepBuild(b *siteBuild) {
	c.modules.mu.Lock()
	defer c.modules.mu.Unlock()
	if c.modules.builds == nil {
		c.modules.builds = map[string]*siteBuild{}
	}
	if _, ok := c.modules.builds[b.hash]; !ok {
		c.modules.builds[b.hash] = b
	}
}

// siteCSS is the one stylesheet of v: the classes in every file against
// theme.css, the site's Tailwind entry.
func (c *CMS) siteCSS(ctx context.Context, v *siteView) (*siteBuild, error) {
	entry := sitetw.DefaultEntry
	var all strings.Builder
	for _, path := range slices.Sorted(maps.Keys(v.files)) {
		if path == "theme.css" {
			entry = v.files[path]

			continue
		}
		all.WriteString(v.files[path])
		all.WriteString("\n")
	}
	classes := sitetw.Candidates(all.String())
	key := shortHash(append([]string{"css", uisdk.Hash(), entry}, classes...)...)
	c.files.mu.Lock()
	defer c.files.mu.Unlock()
	css, ok := c.files.css[key]
	if !ok {
		out, err := sitetw.Compile(ctx, entry, classes)
		if err != nil {
			return nil, siteErrors{"theme.css: " + err.Error()}
		}
		css = "@layer properties, theme, base, components, utilities;\n" + out
		if strings.Contains(all.String(), "@ui-sdk/react/") {
			css += "\n" + uisdk.LayerCSS()
		}
		if c.files.css == nil {
			c.files.css = map[string]string{}
		}
		c.files.css[key] = css
	}
	b := &siteBuild{hash: key, css: css}
	c.keepBuild(b)

	return b, nil
}

// publishedSite is the newest release's files; nil before the first. The
// release id is cached under the content version, which a publish moves: each
// process on the same cache sees it at once.
func (c *CMS) publishedSite(ctx context.Context) (*siteView, error) {
	ids, err := rememberContent(ctx, c.store.content, "site-release", func(ctx context.Context) ([]int64, error) {
		return db.Table(tableSiteReleases).OrderByDesc("id").Limit(1).Pluck[int64](ctx, "id")
	})
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	c.files.mu.Lock()
	current := c.files.published
	c.files.mu.Unlock()
	if current != nil && current.release == ids[0] {
		return current, nil
	}
	row, err := firstRow[SiteReleaseRow](ctx, db.Table(tableSiteReleases).WhereEq("id", ids[0]))
	if err != nil || row == nil {
		return nil, err
	}
	files, err := siteReleaseFiles(ctx, row)
	if err != nil {
		return nil, err
	}
	v := newSiteView(files)
	v.release = row.ID
	c.files.mu.Lock()
	c.files.published = v
	c.files.mu.Unlock()

	return v, nil
}

func siteReleaseFiles(ctx context.Context, row *SiteReleaseRow) (map[string]string, error) {
	var manifest map[string]string
	if err := json.Unmarshal([]byte(row.Manifest), &manifest); err != nil {
		return nil, err
	}
	files := map[string]string{}
	if len(manifest) == 0 {
		return files, nil
	}
	rows, err := db.Table(tableSiteBlobs).WhereIn("hash", slices.Collect(maps.Values(manifest))).Get[siteBlobRow](ctx)
	if err != nil {
		return nil, err
	}
	sources := map[string]string{}
	for _, b := range rows {
		sources[b.Hash] = b.Source
	}
	for path, hash := range manifest {
		source, ok := sources[hash]
		if !ok {
			return nil, fmt.Errorf("site release %d: the source of %s is gone", row.ID, path)
		}
		files[path] = source
	}

	return files, nil
}

func siteDrafts(ctx context.Context) (map[string]SiteFileRow, error) {
	rows, err := db.Table(tableSiteFiles).OrderBy("path").Get[SiteFileRow](ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]SiteFileRow, len(rows))
	for _, r := range rows {
		out[r.Path] = r
	}

	return out, nil
}

func draftSources(rows map[string]SiteFileRow) map[string]string {
	out := make(map[string]string, len(rows))
	for path, r := range rows {
		out[path] = r.Source
	}

	return out
}

// storeModules keeps the modules of a published page for other processes and
// later releases.
func (c *CMS) storeModules(ctx context.Context, builds []*siteBuild) error {
	var rows []db.Values
	c.files.mu.Lock()
	for _, b := range builds {
		if !c.files.stored[b.hash] {
			rows = append(rows, db.Values{"hash": b.hash, "js": b.browser, "ssr": b.ssr, "css": b.css})
		}
	}
	c.files.mu.Unlock()
	if len(rows) == 0 {
		return nil
	}
	if _, err := db.Table(tableSiteModules).InsertOrIgnore(ctx, rows...); err != nil {
		return err
	}
	c.files.mu.Lock()
	defer c.files.mu.Unlock()
	if c.files.stored == nil {
		c.files.stored = map[string]bool{}
	}
	for _, r := range rows {
		c.files.stored[r["hash"].(string)] = true
	}

	return nil
}

// storedModule is a module another process or an older release built.
func (c *CMS) storedModule(ctx context.Context, hash string) (*siteBuild, error) {
	row, err := firstRow[siteModuleRow](ctx, db.Table(tableSiteModules).WhereEq("hash", hash))
	if err != nil || row == nil {
		return nil, err
	}
	b := &siteBuild{hash: row.Hash, browser: row.JS, ssr: row.SSR, css: row.CSS}
	c.keepBuild(b)

	return b, nil
}
