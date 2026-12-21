package cms

/* Pages written as code (Config.SiteCode). The site's front is TSX files kept in
the database: an agent writes them through MCP, the cms compiles them in this
process with esbuild and serves each as a module the browser imports, its react
read off the host bundle's (globalThis.__tbtopSite), so a page has one React.

  - sitecode_files.go    the files, their releases and links to each other
  - sitecode_compile.go  one file for the browser, the server render and data()
  - sitecode_page.go     a page's files, its data and its props
  - sitecode_ssr.go      the server render, in moejs
  - sitecode_text.go     the page as markdown and schema.org
  - sitecode_api.go      what the host gives the files: data, actions, modules
  - sitecode_types.go    the type check of a save
  - sitecode_tools.go    the MCP tools; sitecode_admin.go the admin's editor
  - sitecode_check.go    cms:site-code:check, a new build against the live site */

import (
	"net/http"
	"strings"
	"sync"

	"go.laravel.com/config"
	"go.laravel.com/web"
)

// SiteCodeConfig turns on pages written as code and gives them what the host's
// developer writes.
type SiteCodeConfig struct {
	// Enabled adds the MCP tools, the admin's Site code page and the tables. A
	// page without code keeps its blocks and layout.
	Enabled bool
	// SSR is the host's server bundle, which sets
	// globalThis.__inertiaRender(page) to createInertiaApp with
	// renderToString (vite --ssr, built as one script). With it and
	// INERTIA_SSR on, the cms is the Inertia SSR server on INERTIA_SSR_URL,
	// inside this process, for every page of the site; a save renders the
	// pages it changes, and a page has its markdown.
	SSR []byte
	// TypeScript is the path of TypeScript 7's native compiler (lib/tsc of
	// npm @typescript/typescript-<os>-<arch>, its lib.*.d.ts beside it). With
	// it a save refuses new type errors, misspelled props among them, and an
	// agent sees the props of every component. "" checks no types.
	TypeScript string
	// Data are the functions files call through @site/data (SiteData).
	Data []SiteFunc
	// Actions are the functions files call through @site/actions
	// (SiteAction), at /_cms/actions/{name}.
	Actions []SiteFunc
	// Modules are the modules of the host's bundles files may import, such as
	// "@site/ui"; both bundles register them with registerSiteModule.
	Modules []SiteModule
}

// siteModules are the compiled modules of this process.
type siteModules struct {
	mu sync.Mutex
	// builds are every module compiled so far, by hash: the published ones
	// and the drafts an agent saved.
	builds map[string]*siteBuild
	// ssr is the server render, served from the first request on.
	ssr      siteSSR
	ssrServe sync.Once
}

func siteRefused(status int, message string, errs ...string) apiAnswer {
	body := map[string]any{"message": message}
	if len(errs) > 0 {
		body["errors"] = errs
	}

	return apiJSON(status, body)
}

// moduleSrc is the URL the browser imports a build from.
func moduleSrc(hash string) string { return "/_cms/ui/" + hash + ".js" }

// moduleCSS is the URL of a build's stylesheet; "" when it has none.
func moduleCSS(b *siteBuild) string {
	if b.css == "" {
		return ""
	}

	return "/_cms/ui/" + b.hash + ".css"
}

// siteSSRMiddleware starts the server render with the first request: the
// listener needs the application's config.
func (c *CMS) siteSSRMiddleware() web.Middleware {
	return web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		c.modules.ssrServe.Do(func() {
			cfg := config.From(r).Inertia
			c.serveSSR(r.Context(), cfg.SSR, cfg.SSRURL)
		})

		return next(r)
	})
}

// serveModule answers /_cms/ui/{file}: a compiled browser module by hash.
// The hash is of the source, so the answer never changes.
func (c *CMS) serveModule(r *web.Request) *web.Response {
	file := r.PathValue("file")
	hash, ext, _ := strings.Cut(file, ".")
	c.modules.mu.Lock()
	b, ok := c.modules.builds[hash]
	c.modules.mu.Unlock()
	if !ok {
		stored, err := c.storedModule(r, hash)
		if err != nil {
			return web.Fail(err)
		}
		b, ok = stored, stored != nil
	}
	if !ok || (ext != "js" && ext != "css") || (ext == "css" && b.css == "") {
		return web.Abort(http.StatusNotFound)
	}
	body, mime := b.browser, "text/javascript; charset=utf-8"
	if ext == "css" {
		body, mime = b.css, "text/css; charset=utf-8"
	}

	return web.Text(body).
		WithHeader("Content-Type", mime).
		WithHeader("Cache-Control", "public, max-age=31536000, immutable")
}
