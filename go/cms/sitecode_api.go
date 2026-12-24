package cms

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strings"

	"go.laravel.com/web"
)

/* What a host gives site files (experimental): data functions, actions
and modules. The agent writes the UI; the developer writes these in Go.

	cms.Config{SiteCode: cms.SiteCodeConfig{
		Data: []cms.SiteFunc{
			cms.SiteData("latestPosts", "The newest posts.", func(rc *cms.ResolveContext, in struct{ Limit int `json:"limit"` }) ([]PostCard, error) { … }),
		},
		Actions: []cms.SiteFunc{
			cms.SiteAction("subscribe", "Signs an email up.", func(r *web.Request, in struct{ Email string `json:"email"` }) (struct{ OK bool `json:"ok"` }, error) { … }),
		},
		Modules: []cms.SiteModule{{Name: "@site/ui", Types: uiDTS}},
	}}

A component imports them: `import { latestPosts } from "@site/data"`,
`import { subscribe } from "@site/actions"`, `import { Button } from
"@site/ui"`. A data function called in the module's `data` export returns a
descriptor that the cms resolves in Go before the render; an action posts to
/_cms/actions/{name}; a module is the host bundle's own, registered in both
of its bundles with registerSiteModule. The d.ts of all three, generated from
the Go types, is in cms.site.describe. */

// SiteFunc is a data function or an action of site files.
type SiteFunc struct {
	name, doc string
	in, out   reflect.Type
	data      func(rc *ResolveContext, raw json.RawMessage) (any, error)
	action    func(r *web.Request, raw json.RawMessage) (any, error)
}

// SiteModule is a module of the host's bundles that site files may
// import, such as its UI kit: Types is its d.ts for the agent.
type SiteModule struct {
	Name  string
	Types string
}

// SiteData is a data function: `data` in a site file calls it as
// name(in), and the props get what fn answers, resolved on the server
// before the render. In and Out become TypeScript through their json tags.
func SiteData[In, Out any](name, doc string, fn func(rc *ResolveContext, in In) (Out, error)) SiteFunc {
	return SiteFunc{name: name, doc: doc, in: reflect.TypeFor[In](), out: reflect.TypeFor[Out](),
		data: func(rc *ResolveContext, raw json.RawMessage) (any, error) {
			var in In
			if err := decodeSiteArgs(raw, &in); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}

			return fn(rc, in)
		}}
}

// SiteAction is an action: a component calls it in the browser as
// await name(in), a POST to /_cms/actions/{name} with the session and
// XSRF token of the page; validate in fn, it is the boundary.
func SiteAction[In, Out any](name, doc string, fn func(r *web.Request, in In) (Out, error)) SiteFunc {
	return SiteFunc{name: name, doc: doc, in: reflect.TypeFor[In](), out: reflect.TypeFor[Out](),
		action: func(r *web.Request, raw json.RawMessage) (any, error) {
			var in In
			if err := decodeSiteArgs(raw, &in); err != nil {
				return nil, err
			}

			return fn(r, in)
		}}
}

func decodeSiteArgs(raw json.RawMessage, into any) error {
	if len(raw) == 0 || string(raw) == "null" {
		raw = json.RawMessage("{}")
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("bad arguments: %w", err)
	}

	return nil
}

// siteDataFunc is a host data function by name, the built-in ones first.
func (c *CMS) siteDataFunc(name string) (SiteFunc, bool) {
	for _, f := range c.siteDataFuncs() {
		if f.name == name {
			return f, true
		}
	}

	return SiteFunc{}, false
}

// siteDataFuncs are the cms's own data functions and the host's.
func (c *CMS) siteDataFuncs() []SiteFunc {
	return append(c.builtinSiteData(), c.cfg.SiteCode.Data...)
}

// siteDescriptor is what a data function returns in the module: the cms
// replaces it with the function's answer.
const siteDescriptor = "$tbtopData"

// resolveSiteData replaces each descriptor in v with its function's answer.
func (rc *ResolveContext) resolveSiteData(v any) (any, error) {
	switch v := v.(type) {
	case map[string]any:
		if name, ok := v[siteDescriptor].(string); ok && len(v) <= 2 {
			f, ok := rc.site.siteDataFunc(name)
			if !ok {
				return nil, fmt.Errorf("no data function %q in @site/data", name)
			}
			raw, err := json.Marshal(v["args"])
			if err != nil {
				return nil, err
			}
			got, err := f.data(rc, raw)
			if err != nil {
				return nil, err
			}
			// Through JSON, so the props hold what the browser gets.
			out, err := json.Marshal(got)
			if err != nil {
				return nil, err
			}
			var plain any
			err = json.Unmarshal(out, &plain)

			return plain, err
		}
		out := make(map[string]any, len(v))
		for k, item := range v {
			r, err := rc.resolveSiteData(item)
			if err != nil {
				return nil, err
			}
			out[k] = r
		}

		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			r, err := rc.resolveSiteData(item)
			if err != nil {
				return nil, err
			}
			out[i] = r
		}

		return out, nil
	}

	return v, nil
}

// siteModuleNames are the imports a site file may use besides react.
func (c *CMS) siteModuleNames() []string {
	names := []string{"@site/data", "@site/actions"}
	for _, m := range c.cfg.SiteCode.Modules {
		names = append(names, m.Name)
	}

	return names
}

// siteDataJS is the @site/data module: each function returns a descriptor.
func (c *CMS) siteDataJS() string {
	var b strings.Builder
	for _, f := range c.siteDataFuncs() {
		fmt.Fprintf(&b, "export const %s = (args) => ({ %q: %q, args });\n", f.name, siteDescriptor, f.name)
	}

	return b.String()
}

// siteActionsJS is the @site/actions module: each function posts to its
// route with the page's XSRF cookie and answers the JSON or throws.
func (c *CMS) siteActionsJS() string {
	var b strings.Builder
	b.WriteString(`async function call(name, input) {
  const m = typeof document === "undefined" ? null : document.cookie.match(/(?:^|; )XSRF-TOKEN=([^;]*)/);
  const res = await fetch("/_cms/actions/" + name, { method: "POST", credentials: "same-origin",
    headers: { "Content-Type": "application/json", Accept: "application/json", ...(m ? { "X-XSRF-TOKEN": decodeURIComponent(m[1]) } : {}) },
    body: JSON.stringify(input ?? {}) });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) { const e = new Error(body.message || res.statusText); e.status = res.status; e.errors = body.errors; throw e; }
  return body.data;
}
`)
	// submitForm takes the page, its language and whether it is a draft
	// preview from the page's ctx, and answers a refusal instead of throwing.
	b.WriteString(`export const submitForm = async (form, values) => {
  const ctx = globalThis.__tbtopSite?.ctx ?? {};
  return call("submitForm", { form, values, page: ctx.page, locale: ctx.locale, preview: ctx.preview === true });
};
`)
	for _, f := range c.cfg.SiteCode.Actions {
		fmt.Fprintf(&b, "export const %s = (input) => call(%q, input);\n", f.name, f.name)
	}

	return b.String()
}

// siteTypes is the d.ts of every module a site file may import.
func (c *CMS) siteTypes() map[string]string {
	out := map[string]string{"@tbtop/site": siteRuntimeTypes, "@site/data": siteFuncsDTS(c.siteDataFuncs(), false) + "/** pages()' answer under its first name, kept for files that import it. */\nexport type PageRef = SitePage;\n", "@site/actions": siteFormDTS + siteFuncsDTS(c.cfg.SiteCode.Actions, true)}
	for _, m := range c.cfg.SiteCode.Modules {
		out[m.Name] = m.Types
	}

	return out
}

func siteFuncsDTS(funcs []SiteFunc, async bool) string {
	g := &tsGen{named: map[reflect.Type]string{}}
	var fns strings.Builder
	for _, f := range funcs {
		ret := g.ts(f.out)
		if async {
			ret = "Promise<" + ret + ">"
		}
		if f.doc != "" {
			fmt.Fprintf(&fns, "/** %s */\n", f.doc)
		}
		input := "input"
		if isOptionalInput(f.in) {
			input += "?"
		}
		fmt.Fprintf(&fns, "export declare function %s(%s: %s): %s;\n", f.name, input, g.ts(f.in), ret)
	}

	return g.decls() + fns.String()
}

// tsGen writes Go types as TypeScript: a named struct becomes an
// interface, the rest inline.
type tsGen struct {
	named map[reflect.Type]string
	order []reflect.Type
	body  map[reflect.Type]string
}

func (g *tsGen) ts(t reflect.Type) string {
	switch t.Kind() {
	case reflect.Pointer:
		return g.ts(t.Elem()) + " | null"
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8,
		reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice, reflect.Array:
		inner := g.ts(t.Elem())
		if strings.Contains(inner, " ") {
			inner = "(" + inner + ")"
		}

		return inner + "[]"
	case reflect.Map:
		return "Record<string, " + g.ts(t.Elem()) + ">"
	case reflect.Struct:
		if t.Name() == "" {
			return g.fields(t)
		}
		if name, ok := g.named[t]; ok {
			return name
		}
		g.named[t] = t.Name()
		g.order = append(g.order, t)
		if g.body == nil {
			g.body = map[reflect.Type]string{}
		}
		g.body[t] = g.fields(t)

		return t.Name()
	}

	return "unknown"
}

func (g *tsGen) fields(t reflect.Type) string {
	return "{ " + strings.Join(g.members(t), "; ") + " }"
}

func (g *tsGen) members(t reflect.Type) []string {
	var parts []string
	for i := range t.NumField() {
		f := t.Field(i)
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		// encoding/json writes an embedded struct's fields in its place.
		if f.Anonymous && name == "" {
			embedded := f.Type
			if embedded.Kind() == reflect.Pointer {
				embedded = embedded.Elem()
			}
			if embedded.Kind() == reflect.Struct {
				parts = append(parts, g.members(embedded)...)

				continue
			}
		}
		if !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		optional := ""
		if strings.Contains(opts, "omitempty") || strings.Contains(opts, "omitzero") {
			optional = "?"
		}
		parts = append(parts, name+optional+": "+g.ts(f.Type))
	}

	return parts
}

// isOptionalInput reports an input a call may leave out: every field is optional.
func isOptionalInput(t reflect.Type) bool {
	if t.Kind() != reflect.Struct {
		return false
	}
	for i := range t.NumField() {
		if _, opts, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); !strings.Contains(opts, "omit") {
			return false
		}
	}

	return true
}

func (g *tsGen) decls() string {
	var b strings.Builder
	sort.SliceStable(g.order, func(i, j int) bool { return g.order[i].Name() < g.order[j].Name() })
	for _, t := range g.order {
		fmt.Fprintf(&b, "export interface %s %s\n", t.Name(), g.body[t])
	}

	return b.String()
}

// serveAction answers POST /_cms/actions/{name}: {data} or {message}.
func (c *CMS) serveAction(r *web.Request) *web.Response {
	name := r.PathValue("name")
	actions := c.siteActions()
	i := slices.IndexFunc(actions, func(f SiteFunc) bool { return f.name == name })
	if i < 0 {
		return web.JSON(map[string]any{"message": "No action [" + name + "]."}).WithStatus(http.StatusNotFound)
	}
	var raw json.RawMessage
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&raw); err != nil && err.Error() != "EOF" {
			return web.JSON(map[string]any{"message": "The body is not JSON."}).WithStatus(http.StatusBadRequest)
		}
	}
	out, err := actions[i].action(r, raw)
	if err != nil {
		var refused SiteRefusal
		if asSiteRefusal(err, &refused) {
			return web.JSON(map[string]any{"message": refused.Message, "errors": refused.Errors}).WithStatus(http.StatusUnprocessableEntity)
		}

		return web.Fail(err)
	}

	return web.JSON(map[string]any{"data": out})
}

// siteActions are the cms's own actions and the host's.
func (c *CMS) siteActions() []SiteFunc {
	return append([]SiteFunc{SiteAction("submitForm", "", c.submitSiteForm)}, c.cfg.SiteCode.Actions...)
}

// siteFormDTS declares submitForm, which the cms writes by hand: it takes
// the page from the ctx, not from its caller.
const siteFormDTS = `/** Sends a form of forms/{name}.tsx: the cms checks values against its fields and keeps it in the inbox. In a draft preview it only checks. Never throws for invalid input: read ok and errors. */
export declare function submitForm(form: string, values: Record<string, string | number | boolean>): Promise<{ ok: boolean; preview?: boolean; message?: string; errors?: Record<string, string> }>;
`

// SiteRefusal is an action's answer to input it refuses: 422 with the
// message and the errors by field.
type SiteRefusal struct {
	Message string
	Errors  map[string]string
}

// Error is the message.
func (e SiteRefusal) Error() string { return e.Message }

func asSiteRefusal(err error, into *SiteRefusal) bool {
	r, ok := err.(SiteRefusal)
	if ok {
		*into = r
	}

	return ok
}
