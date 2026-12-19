// Command livefw is the Svelte-vs-Preact spike for live components: the cms
// compiles components in-process (esbuild Go API; the Svelte compiler in
// QuickJS), renders the page in QuickJS and serves ES modules behind an
// import map for hydration.
//
//	go run . check svelte pages/svelte/Hero.svelte   # what an agent runs after each edit
//	go run . bench                                     # compile, SSR and bundle numbers
//	go run . serve                                     # http://localhost:8090/svelte and /preact
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("usage: livefw check <svelte|preact> <file> | bench | serve")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "check":
		if len(os.Args) != 4 {
			err = fmt.Errorf("usage: livefw check <svelte|preact> <file>")
		} else {
			err = check(os.Args[2], os.Args[3])
		}
	case "bench":
		err = bench()
	case "engines":
		err = engines()
	case "ssr":
		err = ssrBench()
	case "serve":
		err = serve()
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// check compiles one component and renders it on the server with the
// props pages/page.json gives it, as publish would. Every run is logged to
// agent-log/<framework>.jsonl.
func check(fwName, file string) error {
	fw, ok := frameworks[fwName]
	if !ok {
		return fmt.Errorf("framework must be svelte or preact")
	}
	name := strings.TrimSuffix(filepath.Base(file), fw.ext)
	errs, warnings, html := checkOne(fw, name, file)
	logRun(fwName, file, errs, warnings)
	for _, w := range warnings {
		fmt.Println("warning:", w)
	}
	if len(errs) > 0 {
		for _, e := range errs {
			fmt.Println("error:", e)
		}
		os.Exit(1)
	}
	fmt.Printf("ok: %s compiles and renders on the server (%d bytes of HTML)\n", name, len(html))

	return nil
}

func checkOne(fw framework, name, file string) (errs, warnings []string, html string) {
	src, err := os.ReadFile(file)
	if err != nil {
		return []string{err.Error()}, nil, ""
	}
	c, err := newCompiler(fw)
	if err != nil {
		return []string{err.Error()}, nil, ""
	}
	b, errs := c.compile(name, string(src))
	if len(errs) > 0 {
		return errs, nil, ""
	}
	r, err := newRenderer(&site{fw: fw, builds: map[string]*build{name: b}})
	if err != nil {
		return []string{"loading on the server: " + err.Error()}, b.warnings, ""
	}
	defer r.close()
	n := node{Type: name, Props: map[string]any{}}
	if p, err := readPage(); err == nil {
		if p.Layout.Type == name {
			n.Props = p.Layout.Props
		}
		for _, bl := range p.Blocks {
			if bl.Type == name {
				n.Props = bl.Props
			}
		}
	}
	if n, err = r.withData(n); err != nil {
		return []string{err.Error()}, b.warnings, ""
	}
	if html, err = r.renderOne(n); err != nil {
		return []string{"rendering on the server: " + err.Error()}, b.warnings, ""
	}

	return nil, b.warnings, html
}

func logRun(fw, file string, errs, warnings []string) {
	_ = os.MkdirAll("agent-log", 0o755)
	f, err := os.OpenFile(filepath.Join("agent-log", fw+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	line, _ := json.Marshal(map[string]any{"at": time.Now().UTC().Format(time.RFC3339), "file": filepath.Base(file), "ok": len(errs) == 0, "errors": errs, "warnings": warnings})
	_, _ = f.Write(append(line, '\n'))
}
