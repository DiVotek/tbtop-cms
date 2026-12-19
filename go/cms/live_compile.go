package cms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moejs"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/DiVotek/tbtop-cms/go/cms/livetw"
	"github.com/fastschema/qjs"
)

/* Live components (experimental, Config.Live): a block's React component,
its form and its server loader written as one TSX module that an agent saves
through MCP. The cms compiles it in-process with esbuild (written in Go, no
Node on the server) twice: an ES module for the browser, whose imports of
react and react/jsx-runtime read the host bundle's copies off
globalThis.__tbtopLive, and a script for QuickJS, where the cms reads
`fields` and runs `loader`. A module looks like

	import { f } from "@tbtop/live";
	import { useState } from "react";

	export const fields = { title: f.text().label("Title").translatable() };
	export function loader({ props, cms }) { return { posts: cms.pages({ type: "article", limit: 6 }) }; }
	export default function LatestPosts({ title, posts }) { … }
*/

// liveEnv is what a host gives live components to import: the generated
// @site/data and @site/actions, and the names of its own modules.
type liveEnv struct {
	dataJS, actionsJS string
	modules           []string
}

func (c *CMS) liveEnv() liveEnv {
	return liveEnv{dataJS: c.liveDataJS(), actionsJS: c.liveActionsJS(), modules: c.liveModuleNames()}
}

// imports are the modules a live component may import.
func (e liveEnv) imports() []string {
	return append([]string{"react", "react/jsx-runtime", "@tbtop/live"}, e.modules...)
}

// liveFieldsJS is the @tbtop/live module: the field builder `f`.
const liveFieldsJS = `
function field(type, extra) {
  const spec = { type, ...extra };
  const api = {
    label(v) { spec.label = v; return api; },
    translatable() { spec.translatable = true; return api; },
    required() { spec.required = true; return api; },
    default(v) { spec.default = v; return api; },
    help(v) { spec.help = v; return api; },
    multiple() { spec.multiple = true; return api; },
    min(n) { spec.min = n; return api; },
    max(n) { spec.max = n; return api; },
    toJSON() { return spec; },
  };
  return api;
}
function entries(fields) {
  return Object.entries(fields ?? {}).map(([name, f]) => ({ name, ...JSON.parse(JSON.stringify(f)) }));
}
export const f = {
  text: () => field("text"),
  textarea: () => field("textarea"),
  number: () => field("number"),
  boolean: () => field("boolean"),
  select: (options) => field("select", { options }),
  date: () => field("date"),
  color: () => field("color"),
  media: () => field("media"),
  richtext: () => field("richtext"),
  link: () => field("link"),
  pages: () => field("pages"),
  repeater: (fields) => field("repeater", { fields: entries(fields) }),
};
`

// liveBuild is one compiled source.
type liveBuild struct {
	hash    string
	browser string
	server  string
	// ssr is the component for the server render: a script that puts the
	// default export in globalThis.__tbtopLive.components under its URL,
	// with the host bundle's React.
	ssr string
	// dataScript is server compiled for moejs, on its first data call.
	dataOnce   sync.Once
	dataScript *moejs.Script
	dataErr    error
	// css is the Tailwind CSS of the class names in the source; "" when
	// it has none.
	css    string
	fields []liveField
	loader bool
}

// liveField is one entry of a module's `fields`.
type liveField struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Label        string   `json:"label,omitempty"`
	Help         string   `json:"help,omitempty"`
	Translatable bool     `json:"translatable,omitempty"`
	Required     bool     `json:"required,omitempty"`
	Default      any      `json:"default,omitempty"`
	Options      []string `json:"options,omitempty"`
	Multiple     bool     `json:"multiple,omitempty"`
	Min          int      `json:"min,omitempty"`
	Max          int      `json:"max,omitempty"`
	// Fields are a repeater's item fields.
	Fields []liveField `json:"fields,omitempty"`
}

// liveHash names a source compiled against a Tailwind entry: the browser
// module and its CSS are served under it.
func liveHash(source, cssEntry string) string {
	sum := sha256.Sum256([]byte(source + "\x00" + cssEntry))

	return hex.EncodeToString(sum[:8])
}

// compileLive builds source for both targets and reads its exports. The
// errors are what the agent fixes: esbuild's with line and column, then
// the module's own (no default export, a bad field).
func compileLive(ctx context.Context, env liveEnv, name, source, cssEntry string) (*liveBuild, []string) {
	browser, errs := esbuildLive(env, name, source, liveBrowser)
	if len(errs) > 0 {
		return nil, errs
	}
	server, errs := esbuildLive(env, name, source, liveServer)
	if len(errs) > 0 {
		return nil, errs
	}
	ssr, errs := esbuildLive(env, name, source, liveSSRTarget)
	if len(errs) > 0 {
		return nil, errs
	}
	b := &liveBuild{hash: liveHash(source, cssEntry), browser: browser, server: server}
	b.ssr = ssr + fmt.Sprintf(";\n(globalThis.__tbtopLive.components ??= {})[%q] = __mod.default;\n", liveSrc(b.hash))
	if errs := b.inspect(ctx); len(errs) > 0 {
		return nil, errs
	}
	css, err := livetw.Compile(ctx, cssEntry, livetw.Candidates(source))
	if err != nil {
		return nil, []string{"tailwind: " + err.Error()}
	}
	// The page may load this stylesheet before the host's: name Tailwind's
	// layers in Tailwind's order first, or base (the host's preflight)
	// would come after utilities and reset their padding and sizes.
	b.css = "@layer properties, theme, base, components, utilities;\n" + css

	return b, nil
}

// liveTarget is what esbuildLive builds a module for.
type liveTarget int

const (
	// liveBrowser is the ES module the browser imports.
	liveBrowser liveTarget = iota
	// liveServer is the script whose fields and loader run in QuickJS,
	// with React stubbed out.
	liveServer
	// liveSSRTarget is the script the server render runs, with the host
	// bundle's React.
	liveSSRTarget
)

func esbuildLive(env liveEnv, name, source string, target liveTarget) (string, []string) {
	server := target == liveServer
	opts := api.BuildOptions{
		Stdin:    &api.StdinOptions{Contents: source, Sourcefile: name + ".tsx", Loader: api.LoaderTSX},
		Bundle:   true,
		Write:    false,
		JSX:      api.JSXAutomatic,
		Target:   api.ES2020,
		Platform: api.PlatformBrowser,
		LogLevel: api.LogLevelSilent,
		Plugins:  []api.Plugin{livePlugin(env, server)},
	}
	if target != liveBrowser {
		opts.Format, opts.GlobalName = api.FormatIIFE, "__mod"
	} else {
		opts.Format = api.FormatESModule
		opts.MinifySyntax, opts.MinifyWhitespace, opts.MinifyIdentifiers = true, true, true
	}
	result := api.Build(opts)
	if len(result.Errors) > 0 {
		var errs []string
		for _, m := range result.Errors {
			if m.Location != nil {
				errs = append(errs, fmt.Sprintf("%s:%d:%d: %s", name, m.Location.Line, m.Location.Column, m.Text))
			} else {
				errs = append(errs, m.Text)
			}
		}

		return "", errs
	}

	return string(result.OutputFiles[0].Contents), nil
}

// livePlugin resolves the allowed imports to built-in modules and refuses
// every other one.
func livePlugin(env liveEnv, server bool) api.Plugin {
	return api.Plugin{Name: "tbtop-live", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			for _, allowed := range env.imports() {
				if args.Path == allowed {
					return api.OnResolveResult{Path: allowed, Namespace: "tbtop-live"}, nil
				}
			}

			return api.OnResolveResult{}, fmt.Errorf("import %q is not available; a live component may import %s", args.Path, strings.Join(env.imports(), ", "))
		})
		b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "tbtop-live"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			contents := liveFieldsJS
			switch {
			case args.Path == "@tbtop/live":
			case args.Path == "@site/data":
				contents = env.dataJS
			case args.Path == "@site/actions":
				contents = env.actionsJS
			case server && args.Path != "react" && args.Path != "react/jsx-runtime":
				// A host module (its UI kit): the server reads fields
				// and runs data only.
				contents = "module.exports = new Proxy({}, { get: () => () => null });"
			case server && args.Path == "react/jsx-runtime":
				contents = "module.exports = { jsx() {}, jsxs() {}, Fragment: null };"
			case server:
				// The server only reads fields and runs loader; a hook
				// called at the top level of the module is a bug anyway.
				contents = "module.exports = {};"
			default:
				contents = fmt.Sprintf("module.exports = globalThis.__tbtopLive[%q];", args.Path)
			}

			return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS}, nil
		})
	}}
}

// liveVMLimits bound one QuickJS run of a live module.
var liveVMLimits = struct {
	memory int
	time   time.Duration
	calls  int
}{memory: 32 << 20, time: 2 * time.Second, calls: 50}

// inspect reads the module's exports in QuickJS.
func (b *liveBuild) inspect(ctx context.Context) []string {
	var out struct {
		Fields    []liveField `json:"fields"`
		Loader    bool        `json:"loader"`
		Component bool        `json:"component"`
	}
	raw, err := runLiveVM(ctx, b.server, `JSON.stringify({
  fields: Object.entries(__mod.fields ?? {}).map(([name, f]) => ({ name, ...JSON.parse(JSON.stringify(f)) })),
  loader: typeof (__mod.data ?? __mod.loader) === "function",
  component: typeof __mod.default === "function",
})`, nil)
	if err != nil {
		return []string{"evaluating the module: " + err.Error()}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []string{"reading the module's exports: " + err.Error()}
	}
	var errs []string
	if !out.Component {
		errs = append(errs, "the module has no default export: export default the React component")
	}
	errs = append(errs, checkLiveFields(out.Fields, "")...)
	b.fields, b.loader = out.Fields, out.Loader

	return errs
}

// liveFieldTypes are the field types of f in @tbtop/live.
var liveFieldTypes = []string{"text", "textarea", "number", "boolean", "select", "date", "color", "media", "richtext", "link", "pages", "repeater"}

func checkLiveFields(fields []liveField, prefix string) []string {
	var errs []string
	for _, f := range fields {
		switch {
		case !slices.Contains(liveFieldTypes, f.Type):
			errs = append(errs, fmt.Sprintf("field %q: type %q is not one of %s (build fields with f from @tbtop/live)", prefix+f.Name, f.Type, strings.Join(liveFieldTypes, ", ")))
		case f.Type == "repeater" && len(f.Fields) == 0:
			errs = append(errs, fmt.Sprintf("field %q: a repeater needs its item fields: f.repeater({ ... })", prefix+f.Name))
		case f.Type == "repeater":
			errs = append(errs, checkLiveFields(f.Fields, prefix+f.Name+".")...)
		case f.Type == "select" && len(f.Options) == 0:
			errs = append(errs, fmt.Sprintf("field %q: a select needs its options: f.select([\"a\", \"b\"])", prefix+f.Name))
		}
	}

	return errs
}

// runLiveVM evaluates the server bundle, then expr, in a fresh QuickJS VM;
// funcs are Go functions the expression may call, each taking and
// answering JSON text.
func runLiveVM(ctx context.Context, bundle, expr string, funcs map[string]func(string) (any, error)) (out string, err error) {
	deadline, cancel := context.WithTimeout(ctx, liveVMLimits.time)
	defer cancel()
	rt, err := qjs.New(qjs.Option{MemoryLimit: liveVMLimits.memory, Context: deadline, CloseOnContextDone: true})
	if err != nil {
		return "", err
	}
	defer func() {
		defer func() { _ = recover() }()
		rt.Close()
	}()
	defer func() {
		if p := recover(); p != nil {
			out, err = "", fmt.Errorf("stopped: %v", p)
		}
	}()
	vm := rt.Context()
	calls := 0
	for name, fn := range funcs {
		vm.SetFunc(name, func(this *qjs.This) (*qjs.Value, error) {
			if calls++; calls > liveVMLimits.calls {
				return nil, fmt.Errorf("more than %d cms calls", liveVMLimits.calls)
			}
			arg := ""
			if args := this.Args(); len(args) > 0 {
				arg = args[0].String()
			}
			v, err := fn(arg)
			if err != nil {
				return nil, err
			}
			raw, err := json.Marshal(v)
			if err != nil {
				return nil, err
			}

			return this.Context().NewString(string(raw)), nil
		})
	}
	result, err := vm.Eval("live.js", qjs.Code(bundle+";\n"+expr))
	if deadline.Err() != nil {
		return "", fmt.Errorf("took more than %s", liveVMLimits.time)
	}
	if err != nil {
		return "", err
	}
	defer result.Free()

	return result.String(), nil
}
