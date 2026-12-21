//go:build ignore

// Packs @ui-sdk/react from the repo's node_modules into uisdk.zip: run
// `go generate ./cms/uisdk` in go/ after `bun install` (or a bump of it).
package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

const modules = "../../../node_modules/"

// shim reads React off the host bundle, so the page has one copy.
var shim = api.Plugin{Name: "shim", Setup: func(b api.PluginBuild) {
	b.OnResolve(api.OnResolveOptions{Filter: `^(react|react/jsx-runtime|react-dom)$`}, func(a api.OnResolveArgs) (api.OnResolveResult, error) {
		return api.OnResolveResult{Path: a.Path, Namespace: "shim"}, nil
	})
	b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "shim"}, func(a api.OnLoadArgs) (api.OnLoadResult, error) {
		s := fmt.Sprintf("module.exports = globalThis.__tbtopSite[%q];", a.Path)

		return api.OnLoadResult{Contents: &s, Loader: api.LoaderJS}, nil
	})
}}

func build(o api.BuildOptions) api.BuildResult {
	o.Bundle, o.Target, o.Platform, o.Plugins = true, api.ES2022, api.PlatformBrowser, []api.Plugin{shim}
	o.MinifySyntax, o.MinifyWhitespace, o.MinifyIdentifiers = true, true, true
	o.Define = map[string]string{"process.env.NODE_ENV": `"production"`}
	o.Conditions = []string{"production"}
	o.LegalComments = api.LegalCommentsNone
	r := api.Build(o)
	for _, e := range r.Errors {
		log.Println(e.Text, e.Location)
	}
	if len(r.Errors) > 0 {
		os.Exit(1)
	}

	return r
}

func main() {
	log.SetFlags(0)
	var pkg struct {
		Version string                     `json:"version"`
		Exports map[string]json.RawMessage `json:"exports"`
	}
	raw, err := os.ReadFile(modules + "@ui-sdk/react/package.json")
	check(err)
	check(json.Unmarshal(raw, &pkg))
	var names []string
	for k, v := range pkg.Exports {
		if name := strings.TrimPrefix(k, "./"); name != k && !strings.ContainsAny(name, "/*.") && strings.Contains(string(v), ".js") {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	files := map[string][]byte{}
	var all strings.Builder
	all.WriteString("const ui = globalThis.__tbtopSite.uiSDK = {};\n")
	for i, n := range names {
		fmt.Fprintf(&all, "import * as m%d from %q; ui[%q] = m%d;\n", i, "@ui-sdk/react/"+n, n, i)
	}
	here, err := filepath.Abs(".")
	check(err)
	dir := must(os.MkdirTemp("", "uisdk-"))
	defer os.RemoveAll(dir)
	cmd := exec.Command("bun", "browser.mjs", dir)
	cmd.Stderr = os.Stderr
	check(cmd.Run())
	for _, f := range must(os.ReadDir(dir)) {
		files["browser/"+f.Name()] = must(os.ReadFile(dir + "/" + f.Name()))
	}
	modulesJSON := json.RawMessage(files["browser/entries.json"])
	delete(files, "browser/entries.json")
	ssr := build(api.BuildOptions{Stdin: &api.StdinOptions{Contents: all.String(), ResolveDir: here}, Format: api.FormatIIFE})
	files["ssr.js"] = ssr.OutputFiles[0].Contents
	manifest, err := json.Marshal(map[string]any{"version": pkg.Version, "modules": modulesJSON})
	check(err)
	files["manifest.json"] = manifest

	files["layer.css"] = must(os.ReadFile(modules + "@ui-sdk/core/dist/layer.css"))
	for _, p := range []string{"react", "core"} {
		root := modules + "@ui-sdk/" + p
		files["types/"+p+"/package.json"] = must(os.ReadFile(root + "/package.json"))
		files["LICENSE."+p] = must(os.ReadFile(root + "/LICENSE"))
		check(filepath.WalkDir(root, func(full string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel := filepath.ToSlash(strings.TrimPrefix(full, filepath.Clean(root)+"/"))
			switch {
			case strings.HasPrefix(rel, "dist/") && strings.HasSuffix(rel, ".d.ts"):
				files["types/"+p+"/"+rel] = must(os.ReadFile(full))
			case p == "react" && strings.HasPrefix(rel, "docs/") && strings.HasSuffix(rel, ".md"):
				files[rel] = must(os.ReadFile(full))
			}

			return nil
		}))
	}
	// The library's resets must lose to every class, so its layer has to be the
	// first declared. The host's stylesheet loads before the site's and fixes
	// the order without it; inside Tailwind's theme, the first layer of both,
	// the place does not depend on the host.
	moved := 0
	for p, raw := range files {
		if strings.HasPrefix(p, "browser/") || p == "layer.css" {
			moved += strings.Count(string(raw), "@layer ui-sdk")
			files[p] = []byte(strings.ReplaceAll(string(raw), "@layer ui-sdk", "@layer theme.ui-sdk"))
		}
	}
	if moved < 5 {
		log.Fatal("the library no longer names its layer ui-sdk: check its stylesheets")
	}
	out := must(os.Create("uisdk.zip"))
	w := zip.NewWriter(out)
	var paths []string
	for p := range files {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, p := range paths {
		// No times: the same package packs to the same bytes.
		f := must(w.CreateHeader(&zip.FileHeader{Name: p, Method: zip.Deflate}))
		must(f.Write(files[p]))
	}
	check(w.Close())
	check(out.Close())
	log.Printf("%s: %d modules, ssr.js %d KB", pkg.Version, len(names), len(files["ssr.js"])>>10)
}

func must[T any](v T, err error) T { check(err); return v }

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
