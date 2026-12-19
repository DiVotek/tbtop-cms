package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/fastschema/qjs"
)

// The developer's data functions (live.Data in the proposal): a component
// asks for them with `export const data = { posts: latestPosts({ limit: 6 }) }`
// and the cms calls them before rendering.
type post struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Excerpt string `json:"excerpt"`
	Date    string `json:"date"`
	Author  string `json:"author"`
}

var dataFuncs = map[string]func(args map[string]any) (any, error){
	"latestPosts": func(args map[string]any) (any, error) {
		limit := 6
		if l, ok := args["limit"].(float64); ok && l > 0 && l <= 24 {
			limit = int(l)
		}
		titles := []string{"Shipping on Tuesdays", "The case for boring tech", "Notes on calm deploys", "Writing smaller PRs", "What we learned from 100 releases", "A tiny style guide", "Why we dropped microservices", "On saying no to features"}
		out := make([]post, 0, limit)
		for i := 0; i < limit; i++ {
			t := titles[i%len(titles)]
			out = append(out, post{Title: t, URL: "/blog/" + strings.ToLower(strings.ReplaceAll(t, " ", "-")), Excerpt: "A short look at " + strings.ToLower(t) + " and what it changed for our small team.", Date: fmt.Sprintf("2026-12-%02d", 18-i), Author: []string{"Ann", "Bohdan", "Chris"}[i%3]})
		}

		return out, nil
	},
}

// dataModuleJS is @site/data: each function returns a descriptor the cms resolves.
func dataModuleJS() string {
	names := make([]string, 0, len(dataFuncs))
	for n := range dataFuncs {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		fmt.Fprintf(&b, "export function %s(args) { return { fn: %q, args: args ?? {} }; }\n", n, n)
	}

	return b.String()
}

// page is pages/page.json: a layout and its blocks.
type node struct {
	Type  string         `json:"type"`
	Props map[string]any `json:"props"`
}
type page struct {
	Layout node   `json:"layout"`
	Blocks []node `json:"blocks"`
}

func readPage() (page, error) {
	var p page
	raw, err := os.ReadFile(envOr("LIVEFW_PAGE", "pages/page.json"))
	if err != nil {
		return p, err
	}

	return p, json.Unmarshal(raw, &p)
}

// site is one framework's compiled components.
type site struct {
	fw     framework
	builds map[string]*build
	root   *build
}

// svelteRoot composes the layout and its blocks; Preact composes them with h().
const svelteRoot = `<script>
  let { Layout, layoutProps, blocks } = $props();
</script>
<Layout {...layoutProps}>{#each blocks as b}<b.C {...b.props} />{/each}</Layout>`

func loadSite(fw framework, dir string, c *compiler) (*site, []string) {
	s := &site{fw: fw, builds: map[string]*build{}}
	files, _ := filepath.Glob(filepath.Join(dir, "*"+fw.ext))
	var errs []string
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			return nil, []string{err.Error()}
		}
		name := strings.TrimSuffix(filepath.Base(f), fw.ext)
		b, e := c.compile(name, string(src))
		if len(e) > 0 {
			errs = append(errs, e...)

			continue
		}
		s.builds[name] = b
	}
	if fw.name == "svelte" {
		b, e := c.compile("__Root", svelteRoot)
		if len(e) > 0 {
			errs = append(errs, e...)
		}
		s.root = b
	}

	return s, errs
}

// renderer is a QuickJS VM with the vendor script and the site's components loaded.
type renderer struct {
	rt   *qjs.Runtime
	vm   *qjs.Context
	site *site
}

const renderJS = `
globalThis.__dataOf = (type) => JSON.stringify(globalThis.__c[type]?.data ?? {});
globalThis.__render = (raw) => {
  const page = JSON.parse(raw);
  const C = (t) => { const m = globalThis.__c[t]; if (!m || !m.default) throw new Error("no component " + t); return m.default; };
  if (globalThis.__vendor["svelte/server"]) {
    const blocks = page.blocks.map((b) => ({ C: C(b.type), props: b.props }));
    return globalThis.__vendor["svelte/server"].render(C("__Root"), { props: { Layout: C(page.layout.type), layoutProps: page.layout.props, blocks } }).body;
  }
  const { h } = globalThis.__vendor.preact;
  return globalThis.__vendor["preact-render-to-string"].render(h(C(page.layout.type), page.layout.props, page.blocks.map((b, i) => h(C(b.type), { key: i, ...b.props }))));
};
globalThis.__renderOne = (type, raw) => {
  const props = JSON.parse(raw);
  if (globalThis.__vendor["svelte/server"]) return globalThis.__vendor["svelte/server"].render(globalThis.__c[type].default, { props }).body;
  return globalThis.__vendor["preact-render-to-string"].render(globalThis.__vendor.preact.h(globalThis.__c[type].default, props));
};
`

func newRenderer(s *site) (*renderer, error) {
	vendor, err := os.ReadFile("dist/server/" + s.fw.name + "-server.js")
	if err != nil {
		return nil, err
	}
	rt, err := qjs.New(qjs.Option{MemoryLimit: 128 << 20})
	if err != nil {
		return nil, err
	}
	r := &renderer{rt: rt, vm: rt.Context(), site: s}
	data := strings.ReplaceAll(dataModuleJS(), "export function", "function")
	code := string(vendor) + ";\nglobalThis.__c = {};\n(() => {" + data + "globalThis.__vendor['@site/data'] = {" + strings.Join(sortedKeys(dataFuncs), ",") + "}; })();\n" + renderJS
	if _, err := r.vm.Eval("vendor.js", qjs.Code(code)); err != nil {
		rt.Close()

		return nil, err
	}
	for _, b := range s.all() {
		if _, err := r.vm.Eval(b.name+".js", qjs.Code(b.server)); err != nil {
			rt.Close()

			return nil, fmt.Errorf("%s: %w", b.name, err)
		}
	}

	return r, nil
}

func (s *site) all() []*build {
	out := make([]*build, 0, len(s.builds)+1)
	for _, k := range sortedKeys(s.builds) {
		out = append(out, s.builds[k])
	}
	if s.root != nil {
		out = append(out, s.root)
	}

	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	return keys
}

// withData resolves a component's data descriptors into its props.
func (r *renderer) withData(n node) (node, error) {
	v, err := r.vm.Eval("data.js", qjs.Code(fmt.Sprintf("__dataOf(%q)", n.Type)))
	if err != nil {
		return n, err
	}
	defer v.Free()
	var wants map[string]struct {
		Fn   string         `json:"fn"`
		Args map[string]any `json:"args"`
	}
	if err := json.Unmarshal([]byte(v.String()), &wants); err != nil {
		return n, fmt.Errorf("%s: data must be { key: dataFunction(args) }: %w", n.Type, err)
	}
	props := map[string]any{}
	for k, p := range n.Props {
		props[k] = p
	}
	for key, w := range wants {
		fn, ok := dataFuncs[w.Fn]
		if !ok {
			return n, fmt.Errorf("%s: data %q asks for unknown function %q", n.Type, key, w.Fn)
		}
		val, err := fn(w.Args)
		if err != nil {
			return n, err
		}
		props[key] = val
	}
	n.Props = props

	return n, nil
}

// resolve returns the page with every component's data in its props.
func (r *renderer) resolve(p page) (page, error) {
	var err error
	if p.Layout, err = r.withData(p.Layout); err != nil {
		return p, err
	}
	blocks := make([]node, len(p.Blocks))
	for i, b := range p.Blocks {
		if blocks[i], err = r.withData(b); err != nil {
			return p, err
		}
	}
	p.Blocks = blocks

	return p, nil
}

func (r *renderer) render(p page) (string, error) {
	raw, _ := json.Marshal(p)
	src, _ := json.Marshal(string(raw))
	v, err := r.vm.Eval("render.js", qjs.Code("__render("+string(src)+")"))
	if err != nil {
		return "", err
	}
	defer v.Free()

	return v.String(), nil
}

func (r *renderer) renderOne(n node) (string, error) {
	raw, _ := json.Marshal(n.Props)
	src, _ := json.Marshal(string(raw))
	v, err := r.vm.Eval("render.js", qjs.Code(fmt.Sprintf("__renderOne(%q, %s)", n.Type, src)))
	if err != nil {
		return "", err
	}
	defer v.Free()

	return v.String(), nil
}

func (r *renderer) close() { r.rt.Close() }

// timeIt runs f n times and returns the mean.
func timeIt(n int, f func() error) (time.Duration, error) {
	start := time.Now()
	for i := 0; i < n; i++ {
		if err := f(); err != nil {
			return 0, err
		}
	}

	return time.Since(start) / time.Duration(n), nil
}
