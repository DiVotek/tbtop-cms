package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
)

// engines renders the same resolved page with QuickJS (fastschema/qjs,
// QuickJS in wasm on wazero) and moejs (a JavaScript engine in pure Go).
func engines() error {
	p, err := readPage()
	if err != nil {
		return err
	}
	fmt.Println("| | engine | load scripts (once) | new runtime + page | page, warm | same HTML |\n|---|---|---|---|---|---|")
	for _, name := range []string{"svelte", "preact"} {
		if only := os.Getenv("LIVEFW_ONLY"); only != "" && only != name {
			continue
		}
		fw := frameworks[name]
		c, err := newCompiler(fw)
		if err != nil {
			return err
		}
		s, errs := loadSite(fw, envOr("LIVEFW_"+map[string]string{"svelte": "SVELTE", "preact": "PREACT"}[name]+"_DIR", filepath.Join("pages", name)), c)
		if len(errs) > 0 {
			return fmt.Errorf("%v", errs)
		}
		q, err := newRenderer(s)
		if err != nil {
			return err
		}
		resolved, err := q.resolve(p)
		if err != nil {
			return err
		}
		want, _ := q.render(resolved)
		qCold, err := timeIt(5, func() error {
			r, err := newRenderer(s)
			if err != nil {
				return err
			}
			defer r.close()
			_, err = r.render(resolved)

			return err
		})
		if err != nil {
			return err
		}
		qWarm, _ := timeIt(200, func() error { _, err := q.render(resolved); return err })
		q.close()
		fmt.Printf("| %s | QuickJS (wasm) | | %s | %s | yes |\n", name, qCold.Round(100*time.Microsecond), qWarm.Round(10*time.Microsecond))

		// moejs: compile every script once; each runtime only runs them.
		start := time.Now()
		scripts, err := moeScripts(s)
		if err != nil {
			return fmt.Errorf("moejs compile: %w", err)
		}
		compile := time.Since(start)
		raw, _ := json.Marshal(resolved)
		var got string
		newRT := func() (*moejs.Runtime, moejs.Value, error) {
			rt := moejs.NewRuntime(moejs.Options{MutableIntrinsics: true})
			for _, sc := range scripts[:len(scripts)-1] {
				if _, err := rt.RunScript(sc); err != nil {
					return nil, moejs.Value{}, err
				}
			}
			fn, err := rt.RunScript(scripts[len(scripts)-1])

			return rt, fn, err
		}
		render := func(rt *moejs.Runtime, fn moejs.Value) error {
			v, err := rt.CallFunction(fn, moejs.Value{}, moejs.String(string(raw)))
			if err != nil {
				return err
			}
			out, err := rt.ToGo(v)
			got, _ = out.(string)

			return err
		}
		mCold, err := timeIt(5, func() error {
			rt, fn, err := newRT()
			if err != nil {
				return err
			}

			return render(rt, fn)
		})
		if err != nil {
			return fmt.Errorf("moejs: %w", err)
		}
		rt, fn, _ := newRT()
		mWarm, err := timeIt(200, func() error { return render(rt, fn) })
		if err != nil {
			return err
		}
		fmt.Printf("| %s | moejs (pure Go) | %s | %s | %s | %v |\n", name, compile.Round(time.Millisecond), mCold.Round(100*time.Microsecond), mWarm.Round(10*time.Microsecond), got == want)
		if got != want {
			_ = os.WriteFile("/tmp/moe-"+name+".html", []byte(got), 0o644)
			_ = os.WriteFile("/tmp/qjs-"+name+".html", []byte(want), 0o644)
		}
	}

	return nil
}

func moeScripts(s *site) ([]*moejs.Script, error) {
	vendor, err := os.ReadFile("dist/server/" + s.fw.name + "-server.js")
	if err != nil {
		return nil, err
	}
	data := strings.ReplaceAll(dataModuleJS(), "export function", "function")
	srcs := []string{string(vendor), "globalThis.__c = {};\n(() => {" + data + "globalThis.__vendor['@site/data'] = {" + strings.Join(sortedKeys(dataFuncs), ",") + "}; })();\n" + renderJS}
	for _, b := range s.all() {
		srcs = append(srcs, b.server)
	}
	srcs = append(srcs, "globalThis.__render")
	out := make([]*moejs.Script, len(srcs))
	for i, src := range srcs {
		if out[i], err = moejs.CompileScript(fmt.Sprintf("s%d.js", i), src); err != nil {
			return nil, err
		}
	}

	return out, nil
}
