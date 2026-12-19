package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// bench prints, per framework: compiling every component, rendering the
// page in a fresh and in a warm QuickJS VM, and the JS the browser loads.
func bench() error {
	p, err := readPage()
	if err != nil {
		return err
	}
	fmt.Println("| | svelte | preact |\n|---|---|---|")
	rows := map[string][2]string{}
	order := []string{"compiler VM start", "compile per component", "SSR page, new VM", "SSR page, warm VM", "HTML bytes", "browser JS, runtime gz", "browser JS, components gz", "browser JS, ui-sdk + compat gz"}
	for i, name := range []string{"svelte", "preact"} {
		fw := frameworks[name]
		c, err := newCompiler(fw)
		if err != nil {
			return err
		}
		start := time.Now()
		s, errs := loadSite(fw, filepath.Join("pages", name), c)
		if len(errs) > 0 {
			return fmt.Errorf("%s: %v", name, errs)
		}
		perComp := time.Since(start) / time.Duration(len(s.all()))
		cold, err := timeIt(5, func() error {
			r, err := newRenderer(s)
			if err != nil {
				return err
			}
			defer r.close()
			rp, err := r.resolve(p)
			if err != nil {
				return err
			}
			_, err = r.render(rp)

			return err
		})
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		r, err := newRenderer(s)
		if err != nil {
			return err
		}
		var body string
		warm, err := timeIt(200, func() error {
			rp, err := r.resolve(p)
			if err != nil {
				return err
			}
			body, err = r.render(rp)

			return err
		})
		r.close()
		if err != nil {
			return err
		}
		runtime := 0
		files, _ := filepath.Glob(filepath.Join("dist/browser", name, "*.js"))
		files = append(files, "dist/browser/actions.js")
		extra := 0
		for _, f := range files {
			b, _ := os.ReadFile(f)
			if base := filepath.Base(f); base == "uisdk.js" || base == "compat.js" {
				extra += gzSize(string(b))

				continue
			}
			runtime += gzSize(string(b))
		}
		comps := 0
		for _, b := range s.all() {
			comps += gzSize(b.client)
		}
		set := func(k, v string) { r := rows[k]; r[i] = v; rows[k] = r }
		set("compiler VM start", c.load.Round(time.Millisecond).String())
		set("compile per component", perComp.Round(100*time.Microsecond).String())
		set("SSR page, new VM", cold.Round(100*time.Microsecond).String())
		set("SSR page, warm VM", warm.Round(10*time.Microsecond).String())
		set("HTML bytes", fmt.Sprint(len(body)))
		set("browser JS, runtime gz", fmt.Sprintf("%.1f KB", float64(runtime)/1024))
		set("browser JS, ui-sdk + compat gz", fmt.Sprintf("%.1f KB", float64(extra)/1024))
		set("browser JS, components gz", fmt.Sprintf("%.1f KB", float64(comps)/1024))
	}
	for _, k := range order {
		fmt.Printf("| %s | %s | %s |\n", k, rows[k][0], rows[k][1])
	}

	return nil
}
