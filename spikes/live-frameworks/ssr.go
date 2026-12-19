package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/fastschema/qjs"
)

// ssrPolyfill is what React 19 and Inertia read at load that a bare engine
// lacks: timers run when __flush is called, TextEncoder is UTF-8.
const ssrPolyfill = `
globalThis.window = undefined;
globalThis.__timers = [];
globalThis.setTimeout = (f, ms, ...a) => { __timers.push(() => f(...a)); return __timers.length; };
globalThis.clearTimeout = () => {};
globalThis.setImmediate = globalThis.setTimeout;
globalThis.queueMicrotask ??= (f) => Promise.resolve().then(f);
globalThis.console ??= { log() {}, warn() {}, error() {}, info() {}, debug() {} };
globalThis.MessageChannel ??= class { constructor() { const p1 = { onmessage: null }; this.port1 = p1; this.port2 = { postMessage: (data) => setTimeout(() => p1.onmessage && p1.onmessage({ data })) }; } };
globalThis.__flush = () => { let n = 0; while (__timers.length && n++ < 1000) __timers.shift()(); };
if (typeof TextEncoder === "undefined") {
  globalThis.TextEncoder = class { encode(s) { const b = unescape(encodeURIComponent(s)); const u = new Uint8Array(b.length); for (let i = 0; i < b.length; i++) u[i] = b.charCodeAt(i); return u; } encodeInto(s, u) { const e = this.encode(s); u.set(e); return { read: s.length, written: e.length }; } };
  globalThis.TextDecoder = class { decode(u) { let s = ""; for (let i = 0; i < (u ? u.length : 0); i++) s += String.fromCharCode(u[i]); return decodeURIComponent(escape(s)); } };
}
`

const ssrCall = `globalThis.__ssrOut = null;
globalThis.__inertiaRender(JSON.parse(globalThis.__page)).then((r) => { globalThis.__ssrOut = JSON.stringify(r); }, (e) => { globalThis.__ssrOut = "ERROR " + (e && e.stack || e); });
`

// ssrBench renders a go-demo Inertia page with the host's own SSR bundle
// (vite --ssr, React 19 + @inertiajs/react) in QuickJS and moejs.
func ssrBench() error {
	bundle, err := os.ReadFile(envOr("LIVEFW_SSR", "../../go-demo/bootstrap/ssr/ssr.js"))
	if err != nil {
		return err
	}
	page, err := os.ReadFile(envOr("LIVEFW_SSR_PAGE", "/tmp/ssrx/post.json"))
	if err != nil {
		return err
	}
	fmt.Printf("bundle %d KB, page %d B\n", len(bundle)/1024, len(page))

	// moejs
	start := time.Now()
	scripts := make([]*moejs.Script, 0, 3)
	for i, src := range []string{ssrPolyfill, string(bundle), ssrCall} {
		s, err := moejs.CompileScript(fmt.Sprintf("ssr%d.js", i), src)
		if err != nil {
			return fmt.Errorf("moejs compile %d: %w", i, err)
		}
		scripts = append(scripts, s)
	}
	fmt.Println("moejs compile:", time.Since(start).Round(time.Millisecond))
	newMoe := func() (*moejs.Runtime, error) {
		rt := moejs.NewRuntime(moejs.Options{MutableIntrinsics: true})
		if err := rt.SetGlobal("__page", string(page)); err != nil {
			return nil, err
		}
		for _, s := range scripts[:2] {
			if _, err := rt.RunScript(s); err != nil {
				return nil, err
			}
		}

		return rt, nil
	}
	flush, _ := moejs.CompileScript("flush.js", "__flush(); globalThis.__ssrOut")
	renderMoe := func(rt *moejs.Runtime) (string, error) {
		if _, err := rt.RunScript(scripts[2]); err != nil {
			return "", err
		}
		for i := 0; i < 50; i++ {
			v, err := rt.RunScript(flush)
			if err != nil {
				return "", err
			}
			if out, _ := rt.ToGo(v); out != nil {
				return out.(string), nil
			}
		}

		return "", fmt.Errorf("render never settled")
	}
	t0 := time.Now()
	rt, err := newMoe()
	if err != nil {
		return fmt.Errorf("moejs load: %w", err)
	}
	load := time.Since(t0)
	t0 = time.Now()
	moeOut, err := renderMoe(rt)
	if err != nil {
		return fmt.Errorf("moejs render: %w", err)
	}
	first := time.Since(t0)
	warm, err := timeIt(50, func() error { _, err := renderMoe(rt); return err })
	if err != nil {
		return err
	}
	fmt.Printf("moejs: new runtime + load %s, first render %s, warm render %s\n", load.Round(100*time.Microsecond), first.Round(100*time.Microsecond), warm.Round(10*time.Microsecond))
	_ = os.WriteFile("/tmp/ssrx/moe.json", []byte(moeOut), 0o644)

	// QuickJS
	t0 = time.Now()
	q, err := qjs.New(qjs.Option{MemoryLimit: 256 << 20})
	if err != nil {
		return err
	}
	defer q.Close()
	vm := q.Context()
	vm.Global().SetPropertyStr("__page", vm.NewString(string(page)))
	for i, src := range []string{ssrPolyfill, string(bundle)} {
		if _, err := vm.Eval(fmt.Sprintf("ssr%d.js", i), qjs.Code(src)); err != nil {
			return fmt.Errorf("qjs load %d: %w", i, err)
		}
	}
	qload := time.Since(t0)
	renderQ := func() (string, error) {
		if _, err := vm.Eval("call.js", qjs.Code(ssrCall)); err != nil {
			return "", err
		}
		for i := 0; i < 50; i++ {
			v, err := vm.Eval("flush.js", qjs.Code("__flush(); globalThis.__ssrOut"))
			if err != nil {
				return "", err
			}
			if !v.IsNull() {
				return v.String(), nil
			}
		}

		return "", fmt.Errorf("render never settled")
	}
	t0 = time.Now()
	qOut, err := renderQ()
	if err != nil {
		return fmt.Errorf("qjs render: %w", err)
	}
	qfirst := time.Since(t0)
	qwarm, err := timeIt(20, func() error { _, err := renderQ(); return err })
	if err != nil {
		return err
	}
	fmt.Printf("QuickJS: new runtime + load %s, first render %s, warm render %s\n", qload.Round(100*time.Microsecond), qfirst.Round(100*time.Microsecond), qwarm.Round(10*time.Microsecond))
	fmt.Println("same output:", qOut == moeOut, "| body starts:", strings.SplitN(moeOut, "<main", 2)[0][:min(300, len(moeOut))])

	return nil
}
