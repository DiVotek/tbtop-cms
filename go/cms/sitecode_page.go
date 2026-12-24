package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop-cms/go/cms/uisdk"
	"github.com/MoeForge/moejs"
)

// siteView is the files this request renders: the drafts in a draft preview,
// else the newest release; nil when the site has none.
func (rc *ResolveContext) siteView() (*siteView, error) {
	if !rc.site.cfg.SiteCode.Enabled {
		return nil, nil
	}
	if rc.draftFiles != nil {
		return rc.draftFiles, nil
	}

	return rc.site.publishedSite(rc)
}

// pageFiles are the files a page renders with: the layout, its type's
// template and its own code; "" for one it has not.
type pageFiles struct{ shell, template, page string }

func (v *siteView) pageFiles(page *PageRow, locale string) (pageFiles, bool) {
	has := func(path string) string {
		if _, ok := v.files[path]; ok {
			return path
		}

		return ""
	}
	f := pageFiles{
		template: has("templates/" + page.Type + ".tsx"),
		page:     has(fmt.Sprintf("pages/%d.%s.tsx", page.ID, locale)),
	}
	if f.page == "" {
		f.page = has(fmt.Sprintf("pages/%d.tsx", page.ID))
	}
	if f.page == "" && f.template == "" {
		return f, false
	}
	f.shell = has("layout/Shell.tsx")

	return f, true
}

func (f pageFiles) list() []string {
	var out []string
	for _, p := range []string{f.shell, f.template, f.page} {
		if p != "" {
			out = append(out, p)
		}
	}

	return out
}

// entry is the module that nests the page's files in each other and sets
// what t, link and media of @tbtop/site read.
func (f pageFiles) entry() (path, source string) {
	return f.nest("p.children")
}

// shellEntry is the module of the Shell alone, around the children the
// client passes it: the Shell stays mounted across visits while only the
// page entry changes.
func (f pageFiles) shellEntry() (path, source string) {
	return pageFiles{shell: f.shell}.nest("p.children")
}

func (f pageFiles) nest(children string) (path, source string) {
	var imports strings.Builder
	body := children
	wrap := func(name, file, extra string) {
		if file == "" {
			return
		}
		fmt.Fprintf(&imports, "import %s from %q;\n", name, "@site/"+strings.TrimSuffix(file, ".tsx"))
		body = fmt.Sprintf("<%s {...p.data.%s}%s>{%s}</%s>", name, strings.ToLower(name), extra, body, name)
	}
	wrap("Page", f.page, "")
	wrap("Template", f.template, " record={p.record}")
	wrap("Shell", f.shell, "")

	return "entry/" + strings.Join(f.list(), "+"),
		imports.String() + "export default function Entry(p) { globalThis.__tbtopSite.ctx = p.ctx; return " + body + "; }"
}

// sitePageCode is the page rendered from files: the client's SiteCode
// props; nil for a page without code. split gives the Shell its own module
// under "shell", as a visitor's page has it; the save's check renders the
// two nested in one.
func (c *CMS) sitePageCode(rc *ResolveContext, page *PageRow, body string, split bool) (map[string]any, error) {
	v, err := rc.siteView()
	if err != nil || v == nil {
		return nil, err
	}
	files, ok := v.pageFiles(page, rc.Locales.Locale)
	if !ok {
		return nil, nil
	}

	return c.siteCode(rc, page, body, v, files, split)
}

func (c *CMS) siteCode(rc *ResolveContext, page *PageRow, body string, v *siteView, files pageFiles, split bool) (map[string]any, error) {
	nested := files
	if split {
		nested.shell = ""
	}
	path, source := nested.entry()
	entry, err := c.linkEntry(v, path, source)
	if err != nil {
		return nil, err
	}
	var shell *siteLinked
	if split && files.shell != "" {
		path, source := files.shellEntry()
		if shell, err = c.linkEntry(v, path, source); err != nil {
			return nil, err
		}
	}
	css, err := c.siteCSS(rc, v)
	if err != nil {
		return nil, err
	}
	record := rc.siteRecord(page, body)
	data := map[string]any{}
	for name, file := range map[string]string{"shell": files.shell, "template": files.template, "page": files.page} {
		if file == "" {
			continue
		}
		linked, err := c.linkFile(v, file)
		if err != nil {
			return nil, err
		}
		if data[name], err = rc.siteData(file, linked.build, record); err != nil {
			return nil, err
		}
	}
	modules := make([]any, len(entry.closure))
	builds := []*siteBuild{css}
	for i, m := range entry.closure {
		modules[i] = moduleSrc(m.build.hash)
		builds = append(builds, m.build)
	}
	ui := entry.ui
	// One ctx for both: a Shell that re-renders after a visit reads the ctx
	// the newest page entry set.
	refs := rc.siteRefs(v, entry, shell)
	// For submitForm: the page a form is sent from, and whether it is a draft preview.
	refs["page"], refs["preview"] = page.ID, rc.draftFiles != nil
	var shellCode map[string]any
	if shell != nil {
		shellModules := make([]any, len(shell.closure))
		for i, m := range shell.closure {
			shellModules[i] = moduleSrc(m.build.hash)
			builds = append(builds, m.build)
		}
		shellCode = map[string]any{"kind": "shell", "src": moduleSrc(shell.build.hash), "modules": shellModules,
			"props": map[string]any{"data": map[string]any{"shell": data["shell"]}, "ctx": refs}}
		delete(data, "shell")
		for _, name := range shell.ui {
			if !slices.Contains(ui, name) {
				ui = append(ui, name)
			}
		}
	}
	// A draft's modules stay in memory; only what visitors get is stored.
	if v.release > 0 {
		if err := c.storeModules(rc, builds); err != nil {
			return nil, err
		}
	}

	code := map[string]any{
		"kind": fmt.Sprintf("page:%d", page.ID), "src": moduleSrc(entry.build.hash), "css": moduleCSS(css), "modules": modules,
		"props": map[string]any{"data": data, "record": record, "ctx": refs},
	}
	if shellCode != nil {
		code["shell"] = shellCode
	}
	if len(ui) > 0 {
		// libs sorts before modules: the server render loads them in that order.
		preload := []string{}
		for _, name := range ui {
			for _, file := range uisdk.Needs(name) {
				if src := uiSrc(file); !slices.Contains(preload, src) {
					preload = append(preload, src)
				}
			}
		}
		code["libs"], code["preload"] = []any{moduleSrc(uiSSR().hash)}, preload
	}

	return code, nil
}

// siteRecord is the page's row as a template gets it.
func (rc *ResolveContext) siteRecord(page *PageRow, body string) map[string]any {
	text := func(column string) any {
		if s, ok := pageText(page, column, rc.Locales); ok {
			return s
		}

		return nil
	}
	record := map[string]any{"id": page.ID, "type": page.Type, "name": text("name"), "title": text("title"), "heading": text("heading"),
		"summary": text("summary"), "body": body, "fields": orEmptyMap(rc.Fields), "published_at": page.PublishedAt}
	if page.Image != nil {
		if url, ok := rc.MediaURL(*page.Image); ok {
			record["image"] = url
		}
	}
	if url, ok := rc.PageURL(page.ID); ok {
		record["url"] = url
	}
	record["alternates"] = rc.siteAlternates(page)

	return record
}

// siteAlternates are the page's paths in the site's other languages, by
// locale, for a language switcher: a locale it has no slug in is left out.
func (rc *ResolveContext) siteAlternates(page *PageRow) map[string]string {
	out := map[string]string{}
	languages, err := rc.site.store.languages(rc)
	if err != nil {
		report(rc, err, "reading the languages")

		return out
	}
	for _, l := range languages {
		if !l.IsFrontendActive || l.Locale == rc.Locales.Locale {
			continue
		}
		if path, ok := rc.path(page.ID, l.Locale); ok {
			out[l.Locale] = rc.site.urlPath(path, l.Locale, rc.Locales.Fallback)
		}
	}

	return out
}

// siteData is what the file's data export returns, its data functions run.
func (rc *ResolveContext) siteData(path string, b *siteBuild, record map[string]any) (any, error) {
	in, err := json.Marshal(map[string]any{"locale": rc.Locale(), "record": record})
	if err != nil {
		return nil, err
	}
	raw, err := b.runData(rc, string(in))
	if err != nil {
		return nil, siteErrors{fmt.Sprintf("%s: data: %v", path, err)}
	}
	var returned map[string]any
	if err := json.Unmarshal([]byte(raw), &returned); err != nil {
		return nil, siteErrors{path + ": data must return an object"}
	}
	out, err := rc.resolveSiteData(returned)
	if err != nil {
		return nil, siteErrors{fmt.Sprintf("%s: data: %v", path, err)}
	}

	return out, nil
}

// siteRefs are the locale and the URLs of every link(id) and media(id) in
// the entry's files.
func (rc *ResolveContext) siteRefs(v *siteView, entries ...*siteLinked) map[string]any {
	links, media := map[string]any{}, map[string]any{}
	var closure []*siteLinked
	for _, e := range entries {
		if e != nil {
			closure = append(closure, e.closure...)
		}
	}
	for _, m := range closure {
		for _, ref := range siteRef.FindAllStringSubmatch(v.files[m.path], -1) {
			id := ref[2]
			if ref[1] == "media" {
				if url, ok := rc.MediaURL(id); ok {
					media[id] = url
				}

				continue
			}
			if n, ok := digitsID(id); ok {
				if url, ok := rc.PageURL(n); ok {
					links[id] = url
				}
			}
		}
	}

	return map[string]any{"locale": rc.Locales.Locale, "fallback": rc.Locales.Fallback, "links": links, "media": media}
}

func digitsID(s string) (int64, bool) {
	var n int64
	if _, err := fmt.Sscanf(s, "%d", &n); err != nil || fmt.Sprint(n) != s {
		return 0, false
	}

	return n, true
}

// siteRenderer renders drafts in a runtime of its own, so a draft never
// stays in one the site renders with. A failed run leaves r nil and the next
// one starts a new runtime.
type siteRenderer struct {
	c *CMS
	r *ssrRuntime
}

func (c *CMS) newSiteRenderer() (*siteRenderer, error) {
	if len(c.cfg.SiteCode.SSR) == 0 {
		return nil, nil
	}
	if err := c.modules.ssr.setup(c.cfg.SiteCode.SSR); err != nil {
		return nil, err
	}

	return &siteRenderer{c: c}, nil
}

// render is the HTML of sitePageCode's answer, with what React logged.
func (s *siteRenderer) render(ctx context.Context, code map[string]any) (string, []string, error) {
	return s.run(ctx, code, "__renderSite")
}

// run calls the engine's global fn with the page's module and props.
func (s *siteRenderer) run(ctx context.Context, code map[string]any, fn string) (html string, logs []string, err error) {
	if s.r == nil {
		if s.r, err = s.c.modules.ssr.fresh(); err != nil {
			return "", nil, err
		}
	}
	err = runVM(ctx, s.r.rt, renderLimit, func() error {
		html, logs, err = s.call(code, fn)

		return err
	})
	if err != nil {
		s.r = nil
	}

	return html, logs, err
}

func (s *siteRenderer) call(code map[string]any, fn string) (string, []string, error) {
	libs, _ := code["libs"].([]any)
	for _, m := range slices.Concat(libs, code["modules"].([]any)) {
		src := m.(string)
		if s.r.loaded[src] {
			continue
		}
		s.c.modules.mu.Lock()
		b := s.c.modules.builds[strings.TrimSuffix(strings.TrimPrefix(src, "/_cms/ui/"), ".js")]
		s.c.modules.mu.Unlock()
		script, err := moejs.CompileScript(src, b.ssr)
		if err != nil {
			return "", nil, err
		}
		if _, err := s.r.rt.RunScript(script); err != nil {
			return "", nil, err
		}
		s.r.loaded[src] = true
	}
	props, err := json.Marshal(code["props"])
	if err != nil {
		return "", nil, err
	}
	if err := s.r.rt.SetGlobal("__siteProps", string(props)); err != nil {
		return "", nil, err
	}
	call, err := moejs.CompileScript("check.js", fmt.Sprintf(`globalThis.__ssrLogs = []; globalThis.%s(%q, globalThis.__siteProps)`, fn, code["src"]))
	if err != nil {
		return "", nil, err
	}
	v, err := s.r.rt.RunScript(call)
	if err != nil {
		return "", nil, err
	}
	html, err := s.r.rt.ToGo(v)
	if err != nil {
		return "", nil, err
	}
	var logs []string
	if lv, err := s.r.rt.RunScript(s.c.modules.ssr.logs); err == nil {
		got, _ := s.r.rt.ToGo(lv)
		list, _ := got.([]any)
		for _, l := range list {
			logs = append(logs, fmt.Sprint(l))
		}
	}
	out, _ := html.(string)

	return out, logs, nil
}
