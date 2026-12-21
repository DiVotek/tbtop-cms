package cms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
	"go.laravel.com/db"

	"github.com/DiVotek/tbtop-cms/go/cms/mdtext"
	"github.com/DiVotek/tbtop-cms/go/cms/richtext"
)

/* The text of a page written as code. The cms renders the page a second time,
without the Shell, for a reader that is not a browser: a component file may
export `markdown` (what it says there: text, JSX, or false for nothing) and
`schema` (its schema.org nodes), each called with the component's own props;
the HTML of every other component is turned into markdown. */

const tableSiteTexts = "tbtop_site_texts"

// siteTextJS runs with ssrPolyfill. __tbtopFile puts a file's markdown and
// schema in its component's place while __tbtopAgent is set.
const siteTextJS = `
globalThis.__tbtopFile = (mod, path) => {
  const { markdown, schema } = mod;
  const says = typeof markdown === "function" || markdown === false;
  if (!says && typeof schema !== "function") return mod;
  let names = Object.keys(mod).filter((k) => (k === "default" || (/^[A-Z]/.test(k) && typeof mod[k] === "function")));
  // false hides every component of the file; a function needs to know whose props it gets.
  if (markdown !== false || schema !== undefined) {
    if (names.includes("default")) names = ["default"];
    if (names.length !== 1) throw new Error(path + ": markdown and schema get one component's props, and the file exports " + names.length + ": export that one as default");
  }
  // esbuild's exports are fixed getters: they cannot be redefined in place.
  const fields = Object.getOwnPropertyDescriptors(mod);
  for (const name of names) {
    const Component = mod[name];
    const wrapped = (props) => {
      const agent = globalThis.__tbtopAgent;
      const h = globalThis.__tbtopSite.react.createElement;
      if (agent) {
        if (typeof schema === "function") agent.schema.push(...[schema(props)].flat().filter(Boolean));
        if (markdown === false) return null;
        if (says) {
          const out = markdown(props);
          return typeof out === "string" ? h("` + mdtext.Raw + `", { "data-md": out }) : out ?? null;
        }
      }
      return typeof Component === "function" ? Component(props) : h(Component, props);
    };
    fields[name] = { value: wrapped, enumerable: true };
  }
  return Object.defineProperties({}, fields);
};
globalThis.__tbtopText = (src, props) => {
  const agent = (globalThis.__tbtopAgent = { schema: [] });
  try { return JSON.stringify({ html: globalThis.__renderSite(src, props), schema: agent.schema }); }
  finally { globalThis.__tbtopAgent = null; }
};
`

// siteServerExport finds what a file exports for the server only.
var (
	siteServerExport = regexp.MustCompile(`(?m)^\s*export\s+(?:const|let|var|function|async\s+function)\s+(data|markdown|schema)\b`)
	siteSchemaExport = regexp.MustCompile(`(?m)^\s*export\s+(?:const|let|var|function)\s+schema\b`)
	mdTitle          = regexp.MustCompile(`(?m)^# `)
)

// browserOnly drops the server's exports, and what only they use, from a
// file's browser module.
func browserOnly(code string) (string, error) {
	build := func(source string, minify bool) (api.BuildResult, error) {
		result := api.Build(api.BuildOptions{
			Stdin: &api.StdinOptions{Contents: source, Sourcefile: "entry.js", Loader: api.LoaderJS}, Bundle: true, Metafile: true,
			Format: api.FormatESModule, Target: api.ES2020, LogLevel: api.LogLevelSilent,
			MinifySyntax: minify, MinifyWhitespace: minify, MinifyIdentifiers: minify,
			Plugins: []api.Plugin{{Name: "tbtop-browser", Setup: func(b api.PluginBuild) {
				b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
					if args.Path == "@@file" {
						return api.OnResolveResult{Path: args.Path, Namespace: "tbtop-file"}, nil
					}

					return api.OnResolveResult{Path: args.Path, External: true}, nil
				})
				b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "tbtop-file"}, func(api.OnLoadArgs) (api.OnLoadResult, error) {
					return api.OnLoadResult{Contents: &code, Loader: api.LoaderJS}, nil
				})
			}}},
		})
		if len(result.Errors) > 0 {
			return result, errors.New(result.Errors[0].Text)
		}

		return result, nil
	}
	whole, err := build(code, false)
	if err != nil {
		return "", err
	}
	var meta struct {
		Outputs map[string]struct {
			Exports []string `json:"exports"`
		} `json:"outputs"`
	}
	if err := json.Unmarshal([]byte(whole.Metafile), &meta); err != nil {
		return "", err
	}
	var names []string
	for _, o := range meta.Outputs {
		names = slices.DeleteFunc(o.Exports, func(n string) bool { return n == "data" || n == "markdown" || n == "schema" })
	}
	result, err := build("export { "+strings.Join(names, ", ")+` } from "@@file";`, true)
	if err != nil {
		return "", err
	}

	return string(result.OutputFiles[0].Contents), nil
}

// siteText is what a page written as code says.
type siteText struct {
	Markdown string
	Schema   []map[string]any
}

// siteText renders the page's text; nil for a page without code. A release's
// text is kept until the page's files or its data change.
func (c *CMS) siteText(rc *ResolveContext, page *PageRow, body string, draft *siteRenderer) (*siteText, error) {
	v, err := rc.siteView()
	if err != nil || v == nil || len(c.cfg.SiteCode.SSR) == 0 {
		return nil, err
	}
	files, ok := v.pageFiles(page, rc.Locales.Locale)
	if !ok {
		return nil, nil
	}
	files.shell = ""
	code, err := c.siteCode(rc, page, body, v, files)
	if err != nil {
		return nil, err
	}
	props, err := json.Marshal(code["props"])
	if err != nil {
		return nil, err
	}
	key := shortHash(asString(code["src"]), string(props))
	c.files.mu.Lock()
	got := c.files.texts[key]
	c.files.mu.Unlock()
	if got != nil {
		return got, nil
	}
	renderer := draft
	if renderer == nil && v.release == 0 {
		if renderer, err = c.newSiteRenderer(); err != nil {
			return nil, err
		}
	}
	var out *siteText
	if renderer != nil {
		out, err = renderer.text(code)
	} else {
		if err := c.modules.ssr.setup(c.cfg.SiteCode.SSR); err != nil {
			return nil, err
		}
		r, takeErr := c.modules.ssr.take()
		if takeErr != nil {
			return nil, takeErr
		}
		if out, err = (&siteRenderer{c: c, r: r}).text(code); err == nil {
			c.modules.ssr.put(r)
		}
	}
	if err != nil {
		return nil, err
	}
	c.files.mu.Lock()
	// Enough for a crawler's round; the texts themselves are cheap to redo.
	if c.files.texts == nil || len(c.files.texts) >= 256 {
		c.files.texts = map[string]*siteText{}
	}
	c.files.texts[key] = out
	c.files.mu.Unlock()

	return out, nil
}

// text renders siteCode's answer for a reader of markdown.
func (s *siteRenderer) text(code map[string]any) (*siteText, error) {
	raw, _, err := s.run(code, "__tbtopText")
	if err != nil {
		return nil, err
	}
	var out struct {
		HTML   string           `json:"html"`
		Schema []map[string]any `json:"schema"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("schema must return schema.org objects: %w", err)
	}
	for _, node := range out.Schema {
		if asString(node["@type"]) == "" {
			return nil, errors.New(`schema returned a node without "@type"`)
		}
	}

	return &siteText{Markdown: mdtext.FromHTML(out.HTML, s.c.baseURL(), richtext.SafeURL), Schema: out.Schema}, nil
}

// hasSiteSchema reports whether a file the page is drawn with exports schema.
func (c *CMS) hasSiteSchema(rc *ResolveContext, page *PageRow) bool {
	v, err := rc.siteView()
	if err != nil || v == nil {
		return false
	}
	files, ok := v.pageFiles(page, rc.Locales.Locale)
	if !ok {
		return false
	}
	files.shell = ""
	for _, path := range files.list() {
		linked, err := c.linkFile(v, path)
		if err != nil {
			return false
		}
		if slices.ContainsFunc(linked.closure, func(m *siteLinked) bool { return siteSchemaExport.MatchString(v.files[m.path]) }) {
			return true
		}
	}

	return false
}

// addSiteSchema puts the schema of the page's components in its SEO. Only a
// page that has one pays for the second render.
func (c *CMS) addSiteSchema(resolved *resolvedPage, page *PageRow) error {
	if !c.hasSiteSchema(resolved.ctx, page) {
		return nil
	}
	text, err := c.siteText(resolved.ctx, page, resolved.body, nil)
	if err != nil || text == nil {
		return err
	}
	resolved.seo["jsonLd"] = withSiteSchema(resolved.seo["jsonLd"], asString(resolved.seo["canonical"]), text.Schema)

	return nil
}

// withSiteSchema is the page's JSON-LD with its components' nodes. A node
// takes the place of the page type's of the same @type, which describes the
// row and not the code; questions of several FAQPages go into one, as Google
// reads one a page.
func withSiteSchema(jsonLd any, url string, nodes []map[string]any) any {
	if len(nodes) == 0 {
		return jsonLd
	}
	var own []any
	types := map[string]bool{}
	var faq map[string]any
	for _, node := range nodes {
		node = maps.Clone(node)
		typ := asString(node["@type"])
		types[typ] = true
		node["@context"] = "https://schema.org"
		if typ == "FAQPage" {
			if faq != nil {
				faq["mainEntity"] = slices.Concat(ldList(faq["mainEntity"]), ldList(node["mainEntity"]))

				continue
			}
			faq = node
			if _, ok := node["mainEntityOfPage"]; !ok {
				node["mainEntityOfPage"] = url
			}
		}
		own = append(own, node)
	}
	out := []any{}
	for _, node := range orderedValues(jsonLd) {
		plain, err := toJSONValue(node)
		if err == nil && types[asString(asMap(plain)["@type"])] {
			continue
		}
		out = append(out, node)
	}

	return append(out, own...)
}

func ldList(v any) []any {
	if list, ok := v.([]any); ok {
		return list
	}
	if v == nil {
		return nil
	}

	return []any{v}
}

type siteTextRow struct {
	PageID int64  `db:"page_id"`
	Locale string `db:"locale"`
}

// storeSiteTexts keeps the text of every page drawn with one of paths, for
// [ResolveContext.TextOf] of a page that is not the one being rendered.
func (a *apiCall) storeSiteTexts(paths map[string]bool) error {
	v, err := a.c.publishedSite(a)
	if err != nil || v == nil {
		return err
	}
	pages, err := pagesQuery().OrderBy("id").Get[PageRow](a)
	if err != nil {
		return err
	}
	renderer, err := a.c.newSiteRenderer()
	if err != nil || renderer == nil {
		return err
	}
	rows, err := db.Table(tableSiteTexts).Get[siteTextRow](a)
	if err != nil {
		return err
	}
	stored := map[siteTextRow]bool{}
	for _, r := range rows {
		stored[r] = true
	}
	for i := range pages {
		for _, locale := range a.locales.active {
			files, ok := v.pageFiles(&pages[i], locale)
			files.shell = ""
			where := func() *db.Query {
				return db.Table(tableSiteTexts).WhereEq("page_id", pages[i].ID).WhereEq("locale", locale)
			}
			if !ok {
				if _, err := where().Delete(a); err != nil {
					return err
				}

				continue
			}
			if stored[siteTextRow{pages[i].ID, locale}] && !a.siteFilesUse(v, files, paths) {
				continue
			}
			text, err := a.siteTextOf(renderer, v, &pages[i], locale)
			if err != nil || text == nil {
				report(a, err, "reading the text of a page written as code", "cms.page.id", pages[i].ID)
				if renderer, err = a.c.newSiteRenderer(); err != nil {
					return err
				}

				continue
			}
			err = db.Transaction(a, func(ctx context.Context) error {
				if _, err := where().Delete(ctx); err != nil {
					return err
				}
				_, err := db.Table(tableSiteTexts).InsertGetID(ctx, db.Values{"page_id": pages[i].ID, "locale": locale, "text": text.Markdown})

				return err
			})
			if err != nil {
				return err
			}
		}
	}

	return nil
}

// TextOf is what a page says, for its reading time or a search index: for
// a page written as code the markdown of its code as last published, else its
// Body as HTML.
func (rc *ResolveContext) TextOf(page *PageRow) string {
	if page == nil {
		return ""
	}
	v, err := rc.siteView()
	if err != nil || v == nil {
		return pageBody(rc, page)
	}
	if _, ok := v.pageFiles(page, rc.Locales.Locale); !ok {
		return pageBody(rc, page)
	}
	key := fmt.Sprintf("site-text:%d:%s", page.ID, rc.Locales.Locale)
	text, err := rememberContent(rc, rc.site.store.content, key, func(ctx context.Context) ([]string, error) {
		return db.Table(tableSiteTexts).WhereEq("page_id", page.ID).WhereEq("locale", rc.Locales.Locale).Pluck[string](ctx, "text")
	})
	if err != nil {
		report(rc, err, "reading the text of a page written as code", "cms.page.id", page.ID)
	}
	if len(text) == 0 {
		return pageBody(rc, page)
	}

	return text[0]
}
