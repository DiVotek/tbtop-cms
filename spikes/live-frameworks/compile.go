package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/evanw/esbuild/pkg/api"
	"github.com/fastschema/qjs"
)

// framework is what differs between Svelte and Preact: how a source file
// becomes JS, and which imports a component may use.
type framework struct {
	name    string
	ext     string
	imports []string // allowed bare imports; a trailing /* allows a prefix
}

var frameworks = map[string]framework{
	"svelte": {name: "svelte", ext: ".svelte", imports: []string{"svelte", "svelte/internal/*", "@site/ui", "@site/data", "@site/actions"}},
	"preact": {name: "preact", ext: ".jsx", imports: []string{"preact", "preact/hooks", "preact/jsx-runtime", "@site/ui", "@site/ui-sdk", "@site/data", "@site/actions"}},
}

func (f framework) allowed(path string) bool {
	for _, p := range f.imports {
		if p == path || (strings.HasSuffix(p, "/*") && strings.HasPrefix(path, strings.TrimSuffix(p, "*"))) {
			return true
		}
	}

	return false
}

// build is one compiled component.
type build struct {
	name     string
	hash     string
	client   string // ES module for the browser, bare imports resolved by the import map
	server   string // script for QuickJS that sets globalThis.__c[name]
	warnings []string
	took     time.Duration
}

// compiler compiles components; for Svelte it keeps one QuickJS VM with the
// Svelte compiler loaded.
type compiler struct {
	fw   framework
	vm   *qjs.Context
	load time.Duration
}

func newCompiler(fw framework) (*compiler, error) {
	c := &compiler{fw: fw}
	if fw.name != "svelte" {
		return c, nil
	}
	start := time.Now()
	src, err := os.ReadFile("dist/server/svelte-compiler.js")
	if err != nil {
		return nil, fmt.Errorf("run `node dev/build.mjs` first: %w", err)
	}
	rt, err := qjs.New(qjs.Option{MemoryLimit: 256 << 20})
	if err != nil {
		return nil, err
	}
	c.vm = rt.Context()
	if _, err := c.vm.Eval("svelte-compiler.js", qjs.Code(string(src))); err != nil {
		return nil, err
	}
	c.load = time.Since(start)

	return c, nil
}

func (c *compiler) compile(name, source string) (*build, []string) {
	start := time.Now()
	b := &build{name: name, hash: hashOf(c.fw.name + name + source)}
	clientJS, serverJS := source, source
	loader := api.LoaderJSX
	if c.fw.name == "svelte" {
		loader = api.LoaderJS
		var errs []string
		if clientJS, b.warnings, errs = c.svelte(name, source, "client"); len(errs) > 0 {
			return nil, errs
		}
		if serverJS, _, errs = c.svelte(name, source, "server"); len(errs) > 0 {
			return nil, errs
		}
	}
	var errs []string
	if b.client, errs = c.esbuild(name, clientJS, loader, false); len(errs) > 0 {
		return nil, errs
	}
	if b.server, errs = c.esbuild(name, serverJS, loader, true); len(errs) > 0 {
		return nil, errs
	}
	b.server = fmt.Sprintf("%s;\nglobalThis.__c[%q] = __m;", b.server, name)
	b.took = time.Since(start)

	return b, nil
}

// svelte runs the Svelte compiler in QuickJS.
func (c *compiler) svelte(name, source, generate string) (string, []string, []string) {
	src, _ := json.Marshal(source)
	expr := fmt.Sprintf(`(() => { try {
  const r = __svelteCompiler.compile(%s, { filename: %q, generate: %q, runes: true });
  return JSON.stringify({ code: r.js.code, warnings: r.warnings.map((w) => (w.start ? w.start.line + ":" + w.start.column + " " : "") + w.message) });
} catch (e) { return JSON.stringify({ error: (e.start ? e.start.line + ":" + e.start.column + " " : "") + e.message }); } })()`, src, name+".svelte", generate)
	v, err := c.vm.Eval("compile.js", qjs.Code(expr))
	if err != nil {
		return "", nil, []string{err.Error()}
	}
	defer v.Free()
	var out struct {
		Code     string   `json:"code"`
		Warnings []string `json:"warnings"`
		Error    string   `json:"error"`
	}
	if err := json.Unmarshal([]byte(v.String()), &out); err != nil {
		return "", nil, []string{err.Error()}
	}
	if out.Error != "" {
		return "", nil, []string{name + ".svelte:" + out.Error}
	}

	return out.Code, out.Warnings, nil
}

func (c *compiler) esbuild(name, source string, loader api.Loader, server bool) (string, []string) {
	opts := api.BuildOptions{
		Stdin:           &api.StdinOptions{Contents: source, Sourcefile: name + c.fw.ext, Loader: loader},
		Bundle:          true,
		Write:           false,
		JSX:             api.JSXAutomatic,
		JSXImportSource: "preact",
		Target:          api.ES2020,
		Platform:        api.PlatformBrowser,
		Format:          api.FormatESModule,
		MinifySyntax:    true,
		MinifyWhitespace: true,
		LogLevel:        api.LogLevelSilent,
		Plugins:         []api.Plugin{c.imports(server)},
	}
	if server {
		opts.Format, opts.GlobalName = api.FormatIIFE, "__m"
	}
	r := api.Build(opts)
	if len(r.Errors) > 0 {
		errs := make([]string, len(r.Errors))
		for i, m := range r.Errors {
			errs[i] = m.Text
			if m.Location != nil {
				errs[i] = fmt.Sprintf("%s:%d:%d %s", m.Location.File, m.Location.Line, m.Location.Column, m.Text)
			}
		}

		return "", errs
	}

	return string(r.OutputFiles[0].Contents), nil
}

// imports keeps a component to the allowed modules: external in the browser
// (the import map resolves them), globalThis.__vendor in QuickJS.
func (c *compiler) imports(server bool) api.Plugin {
	return api.Plugin{Name: "imports", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(a api.OnResolveArgs) (api.OnResolveResult, error) {
			if a.Kind == api.ResolveEntryPoint {
				return api.OnResolveResult{}, nil
			}
			if !c.fw.allowed(a.Path) {
				return api.OnResolveResult{}, fmt.Errorf("import %q is not available; a component may import %s", a.Path, strings.Join(c.fw.imports, ", "))
			}
			if !server {
				return api.OnResolveResult{Path: a.Path, External: true}, nil
			}

			return api.OnResolveResult{Path: a.Path, Namespace: "vendor"}, nil
		})
		b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "vendor"}, func(a api.OnLoadArgs) (api.OnLoadResult, error) {
			js := fmt.Sprintf("module.exports = globalThis.__vendor[%q] ?? {};", a.Path)

			return api.OnLoadResult{Contents: &js, Loader: api.LoaderJS}, nil
		})
	}}
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))

	return hex.EncodeToString(sum[:6])
}
