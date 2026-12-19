package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func importMap(fw string) map[string]string {
	m := map[string]string{"@site/actions": "/_vendor/actions.js", "@site/data": "/_site/data.js"}
	if fw == "svelte" {
		m["svelte"] = "/_vendor/svelte/svelte.js"
		m["svelte/internal/client"] = "/_vendor/svelte/internal-client.js"
		m["svelte/internal/disclose-version"] = "/_vendor/svelte/disclose-version.js"
		m["svelte/internal/init-operations"] = "/_vendor/svelte/init-operations.js"
		m["svelte/internal/flags/legacy"] = "/_vendor/svelte/flags-legacy.js"
		m["svelte/internal/flags/async"] = "/_vendor/svelte/flags-async.js"
		m["@site/ui"] = "/_vendor/svelte/ui.js"
	} else {
		m["preact"] = "/_vendor/preact/preact.js"
		m["preact/hooks"] = "/_vendor/preact/hooks.js"
		m["preact/jsx-runtime"] = "/_vendor/preact/jsx-runtime.js"
		m["@site/ui"] = "/_vendor/preact/ui.js"
		m["@site/ui-sdk"] = "/_vendor/preact/uisdk.js"
		m["preact/compat"] = "/_vendor/preact/compat.js"
	}

	return m
}

// hydrateJS imports the page's modules by hash and hydrates the server HTML.
func hydrateJS(s *site, p page) string {
	var b strings.Builder
	url := func(name string) string { return "/_cms/ui/" + s.builds[name].hash + ".js" }
	fmt.Fprintf(&b, "import * as L from %q;\n", url(p.Layout.Type))
	for i, bl := range p.Blocks {
		fmt.Fprintf(&b, "import * as B%d from %q;\n", i, url(bl.Type))
	}
	mods := make([]string, len(p.Blocks))
	for i := range p.Blocks {
		mods[i] = fmt.Sprintf("B%d", i)
	}
	fmt.Fprintf(&b, "const mods = [%s];\nconst page = JSON.parse(document.getElementById('page').textContent);\nconst app = document.getElementById('app');\n", strings.Join(mods, ", "))
	if s.fw.name == "svelte" {
		fmt.Fprintf(&b, "import { hydrate } from 'svelte';\nimport Root from %q;\n", "/_cms/ui/"+s.root.hash+".js")
		b.WriteString("hydrate(Root, { target: app, props: { Layout: L.default, layoutProps: page.layout.props, blocks: page.blocks.map((bl, i) => ({ C: mods[i].default, props: bl.props })) } });\n")
	} else {
		b.WriteString("import { hydrate, h } from 'preact';\n")
		mode := "hydrate"
		if os.Getenv("LIVEFW_RENDER") != "" {
			mode = "render"
			b.WriteString("app.textContent = '';\nimport { render } from 'preact';\n")
		}
		b.WriteString(mode + "(h(L.default, page.layout.props, page.blocks.map((bl, i) => h(mods[i].default, { key: i, ...bl.props }))), app);\n")
	}
	b.WriteString("document.documentElement.dataset.hydrated = '1';\n")

	return b.String()
}

func serve() error {
	p, err := readPage()
	if err != nil {
		return err
	}
	modules := map[string]string{}
	renderers := map[string]*renderer{}
	sites := map[string]*site{}
	for _, name := range []string{"svelte", "preact"} {
		fw := frameworks[name]
		c, err := newCompiler(fw)
		if err != nil {
			return err
		}
		s, errs := loadSite(fw, envOr("LIVEFW_"+strings.ToUpper(name)+"_DIR", filepath.Join("pages", name)), c)
		if len(errs) > 0 {
			return fmt.Errorf("%s: %s", name, strings.Join(errs, "; "))
		}
		for _, b := range s.all() {
			modules[b.hash] = b.client
		}
		r, err := newRenderer(s)
		if err != nil {
			return err
		}
		renderers[name], sites[name] = r, s
	}
	css := tailwind()
	mux := http.NewServeMux()
	for _, name := range []string{"svelte", "preact"} {
		mux.HandleFunc("/"+name, func(w http.ResponseWriter, req *http.Request) {
			start := time.Now()
			r := renderers[name]
			resolved, err := r.resolve(p)
			if err != nil {
				http.Error(w, err.Error(), 500)

				return
			}
			body, err := r.render(resolved)
			if err != nil {
				http.Error(w, err.Error(), 500)

				return
			}
			took := time.Since(start)
			im, _ := json.Marshal(map[string]any{"imports": importMap(name)})
			data, _ := json.Marshal(resolved)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Server-Timing", fmt.Sprintf("ssr;dur=%.2f", float64(took.Microseconds())/1000))
			fmt.Fprintf(w, `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s</title><link rel="stylesheet" href="/site-%s.css">
<script type="importmap">%s</script></head><body><div id="app">%s</div>
<script type="application/json" id="page">%s</script>
<script type="module">%s</script></body></html>`, html.EscapeString(name), name, im, body, data, hydrateJS(sites[name], resolved))
		})
	}
	mux.HandleFunc("/_cms/ui/", func(w http.ResponseWriter, req *http.Request) {
		js, ok := modules[strings.TrimSuffix(filepath.Base(req.URL.Path), ".js")]
		if !ok {
			http.NotFound(w, req)

			return
		}
		w.Header().Set("Content-Type", "text/javascript")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		fmt.Fprint(w, js)
	})
	mux.HandleFunc("/_site/data.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		fmt.Fprint(w, dataModuleJS())
	})
	mux.Handle("/_vendor/", http.StripPrefix("/_vendor/", http.FileServer(http.Dir("dist/browser"))))
	mux.HandleFunc("/_actions/subscribe", func(w http.ResponseWriter, req *http.Request) {
		var in struct {
			Email string `json:"email"`
		}
		_ = json.NewDecoder(req.Body).Decode(&in)
		w.Header().Set("Content-Type", "application/json")
		if !strings.Contains(in.Email, "@") || strings.HasPrefix(in.Email, "@") {
			w.WriteHeader(422)
			fmt.Fprint(w, `{"errors":{"email":"Enter a valid email address."}}`)

			return
		}
		fmt.Fprint(w, `{"message":"You're subscribed. See you on Tuesday!"}`)
	})
	for name, c := range css {
		mux.HandleFunc("/site-"+name+".css", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/css")
			fmt.Fprint(w, c)
		})
	}
	addr := ":" + envOr("PORT", "8090")
	fmt.Println("serving http://localhost" + addr + "/svelte and /preact")

	return http.ListenAndServe(addr, mux)
}

// tailwind builds each framework's CSS with the Tailwind CLI over the
// components. In the cms this is the in-process compiler of the live spike.
func tailwind() map[string]string {
	out := map[string]string{}
	for _, name := range []string{"svelte", "preact"} {
		cwd, _ := os.Getwd()
		in := filepath.Join(cwd, ".tailwind-"+name+".css")
		_ = os.WriteFile(in, []byte(fmt.Sprintf("@import \"tailwindcss\" source(none);\n@source %q;\n@source %q;\n", filepath.Join(cwd, "pages", name), filepath.Join(cwd, "dev", "ui", name))), 0o644)
		cmd := exec.Command("node_modules/.bin/tailwindcss", "-i", in, "--minify")
		cmd.Stderr = os.Stderr
		css, err := cmd.Output()
		if err != nil {
			fmt.Fprintln(os.Stderr, "tailwind:", err)
		}
		out[name] = string(css)
	}

	return out
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}

	return def
}

func gzSize(s string) int {
	var b bytes.Buffer
	w, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	_, _ = w.Write([]byte(s))
	_ = w.Close()

	return b.Len()
}
