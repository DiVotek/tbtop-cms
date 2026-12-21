//go:build ignore

// gen bundles Tailwind's compiler for QuickJS from the repo's node_modules:
// `go run gen.go` in go/cms/sitetw after `bun install` (or a tailwindcss bump).
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/evanw/esbuild/pkg/api"
)

const entry = `import { compile } from "tailwindcss";
globalThis.__tw = async (css, files, candidates) => {
  const compiler = await compile(css, {
    base: "/",
    loadStylesheet: async (id) => {
      const content = files[id];
      if (content === undefined) throw new Error("@import " + JSON.stringify(id) + " is not available; only tailwindcss and its theme, preflight and utilities are");
      return { path: id, base: "/", content };
    },
    loadModule: async (id) => { throw new Error("@plugin and @config are not available (" + id + ")"); },
  });
  return compiler.build(candidates);
};`

func main() {
	root := "../../../node_modules/tailwindcss"
	result := api.Build(api.BuildOptions{
		Stdin:            &api.StdinOptions{Contents: entry, ResolveDir: ".", Loader: api.LoaderJS},
		Bundle:           true,
		Format:           api.FormatIIFE,
		Target:           api.ES2020,
		MinifySyntax:     true,
		MinifyWhitespace: true,
		NodePaths:        []string{"../../../node_modules"},
		Write:            false,
		LegalComments:    api.LegalCommentsEndOfFile,
	})
	if len(result.Errors) > 0 {
		fmt.Fprintln(os.Stderr, result.Errors)
		os.Exit(1)
	}
	must(os.WriteFile("tailwind.js", result.OutputFiles[0].Contents, 0o644))
	for _, name := range []string{"index.css", "theme.css", "preflight.css", "utilities.css"} {
		raw, err := os.ReadFile(filepath.Join(root, name))
		must(err)
		must(os.WriteFile(name, raw, 0o644))
	}
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
