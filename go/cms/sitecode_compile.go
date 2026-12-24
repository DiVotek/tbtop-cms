package cms

import (
	"fmt"
	"strings"
	"sync"

	"github.com/MoeForge/moejs"

	"github.com/evanw/esbuild/pkg/api"
)

// siteEnv is what a host gives site files to import: the generated
// @site/data and @site/actions, and the names of its own modules.
type siteEnv struct {
	dataJS, actionsJS string
	modules           []string
}

func (c *CMS) siteEnv() siteEnv {
	return siteEnv{dataJS: c.siteDataJS(), actionsJS: c.siteActionsJS(), modules: c.siteModuleNames()}
}

// imports are the modules a site file may import.
func (e siteEnv) imports() []string {
	return append([]string{"react", "react/jsx-runtime", "@tbtop/site"}, e.modules...)
}

// siteRuntimeJS is the @tbtop/site module.
const siteRuntimeJS = `
const ctx = () => globalThis.__tbtopSite?.ctx ?? {};
export const t = (texts) => typeof texts === "string" ? texts : texts[ctx().locale] ?? texts[ctx().fallback] ?? Object.values(texts)[0] ?? "";
export const link = (id) => ctx().links?.[id] ?? "#";
export const media = (id) => ctx().media?.[id] ?? "";
// An Inertia visit where the host bundle has one (the browser, its server
// render), a plain anchor in a check render.
export const Link = (props) => {
  const site = globalThis.__tbtopSite;
  return site.react.createElement(site.Link ?? "a", props);
};
`

// siteBuild is one compiled source.
type siteBuild struct {
	hash    string
	browser string
	server  string
	// ssr is the component for the server render: a script that puts the
	// default export in globalThis.__tbtopSite.components under its URL,
	// with the host bundle's React.
	ssr string
	// dataScript is server compiled for moejs, on its first data call.
	dataOnce   sync.Once
	dataScript *moejs.Script
	dataErr    error
	// css is the Tailwind CSS of the class names in the source; "" when
	// it has none.
	css string
}

// siteTarget is what esbuildSite builds a module for.
type siteTarget int

const (
	// forBrowser is the ES module the browser imports.
	forBrowser siteTarget = iota
	// forData is the script whose data() the cms runs,
	// with React stubbed out.
	forData
	// forSSR is the script the server render runs, with the host
	// bundle's React.
	forSSR
)

func esbuildSite(env siteEnv, name, source string, target siteTarget, before ...api.Plugin) (string, []string) {
	server := target == forData
	opts := api.BuildOptions{
		Stdin:    &api.StdinOptions{Contents: source, Sourcefile: name + ".tsx", Loader: api.LoaderTSX},
		Bundle:   true,
		Write:    false,
		JSX:      api.JSXAutomatic,
		Target:   api.ES2020,
		Platform: api.PlatformBrowser,
		LogLevel: api.LogLevelSilent,
		Plugins:  append(before, hostPlugin(env, server)),
	}
	if target != forBrowser {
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

// hostPlugin resolves the allowed imports to built-in modules and refuses
// every other one.
func hostPlugin(env siteEnv, server bool) api.Plugin {
	return api.Plugin{Name: "tbtop-host", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			for _, allowed := range env.imports() {
				if args.Path == allowed {
					return api.OnResolveResult{Path: allowed, Namespace: "tbtop-host"}, nil
				}
			}

			return api.OnResolveResult{}, fmt.Errorf("import %q is not available; a site file may import %s", args.Path, strings.Join(env.imports(), ", "))
		})
		b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "tbtop-host"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			contents := siteRuntimeJS
			switch {
			case args.Path == "@tbtop/site":
			case args.Path == "@site/data":
				contents = env.dataJS
			case args.Path == "@site/actions":
				contents = env.actionsJS
			case server && args.Path != "react" && args.Path != "react/jsx-runtime":
				// A host module (its UI kit): only data() runs here.
				contents = "module.exports = new Proxy({}, { get: () => () => null });"
			case server && args.Path == "react/jsx-runtime":
				contents = "module.exports = { jsx() {}, jsxs() {}, Fragment: null };"
			case server:
				// Only data() runs here; a hook called at the top level
				// of a module is a bug anyway.
				contents = "module.exports = {};"
			default:
				contents = fmt.Sprintf("module.exports = globalThis.__tbtopSite[%q];", args.Path)
			}

			return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS}, nil
		})
	}}
}
