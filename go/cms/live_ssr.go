package cms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"sync"
	"time"

	"github.com/MoeForge/moejs"
)

/* The server render of live components (experimental, Config.LiveSSR). The
cms is the site's Inertia SSR server: Inertia posts the page to INERTIA_SSR_URL
and gets {head, body} back, as from its Node server, but the render runs in
moejs, a JavaScript engine written in Go, inside this process. It evaluates
the host's own server bundle (createInertiaApp + renderToString, built with
vite --ssr as one script), which sets globalThis.__inertiaRender, and then the
SSR build of each live component the page names, so LiveComponent renders it
in place instead of lazily. */

// ssrPolyfill is what React 19 and Inertia read that a bare engine lacks:
// timers and MessageChannel run when the render drains them, TextEncoder is
// UTF-8 only.
const ssrPolyfill = `
globalThis.__timers = [];
globalThis.setTimeout = (f, ms, ...a) => { __timers.push(() => f(...a)); return __timers.length; };
globalThis.clearTimeout = () => {};
globalThis.setImmediate = globalThis.setTimeout;
globalThis.queueMicrotask ??= (f) => Promise.resolve().then(f);
globalThis.__ssrLogs = [];
globalThis.console = { log() {}, info() {}, debug() {},
  warn: (...a) => __ssrLogs.push(a.map((x) => x && x.stack || String(x)).join(" ")),
  error: (...a) => __ssrLogs.push(a.map((x) => x && x.stack || String(x)).join(" ")) };
globalThis.MessageChannel ??= class { constructor() { const p1 = { onmessage: null }; this.port1 = p1; this.port2 = { postMessage: (data) => setTimeout(() => p1.onmessage && p1.onmessage({ data })) }; } };
if (typeof TextEncoder === "undefined") {
  globalThis.TextEncoder = class { encode(s) { const b = unescape(encodeURIComponent(s)); const u = new Uint8Array(b.length); for (let i = 0; i < b.length; i++) u[i] = b.charCodeAt(i); return u; } encodeInto(s, u) { const e = this.encode(s); u.set(e); return { read: s.length, written: e.length }; } };
  globalThis.TextDecoder = class { decode(u) { let s = ""; for (let i = 0; i < (u ? u.length : 0); i++) s += String.fromCharCode(u[i]); return decodeURIComponent(escape(s)); } };
}
`

// ssrCall starts a render of globalThis.__page; ssrDrain runs the timers it
// queued and answers the result once it settled, null before.
const (
	ssrCall = `globalThis.__ssrOut = null; globalThis.__ssrLogs = [];
Promise.resolve(globalThis.__inertiaRender(JSON.parse(globalThis.__page))).then(
  (r) => { globalThis.__ssrOut = JSON.stringify({ ...r, logs: __ssrLogs }); },
  (e) => { globalThis.__ssrOut = JSON.stringify({ error: String(e && e.stack || e) }); });`
	ssrDrain = `{ let n = 0; while (__timers.length && n++ < 10000) __timers.shift()(); } globalThis.__ssrOut`
)

// ssrTimeout bounds one render; past it Inertia renders in the browser.
const ssrTimeout = 2 * time.Second

// liveSSR renders pages with a pool of moejs runtimes.
type liveSSR struct {
	once sync.Once
	err  error
	// scripts are compiled once and run in every runtime.
	polyfill, bundle, call, drain, logs *moejs.Script
	pool                                chan *ssrRuntime
	// gen counts the publishes: a runtime of an older generation is
	// dropped, so a replaced component's code does not stay around.
	mu  sync.Mutex
	gen int
	// compiled are the live components' SSR scripts by URL.
	compiled map[string]*moejs.Script
}

type ssrRuntime struct {
	rt     *moejs.Runtime
	gen    int
	loaded map[string]bool
}

var liveSrcPattern = regexp.MustCompile(`/_cms/ui/[0-9a-f]{16}\.js`)

// setup compiles the scripts every runtime runs.
func (s *liveSSR) setup(bundle []byte) error {
	s.once.Do(func() {
		scripts := []**moejs.Script{&s.polyfill, &s.bundle, &s.call, &s.drain, &s.logs}
		for i, src := range []string{ssrPolyfill, string(bundle), ssrCall, ssrDrain, "globalThis.__ssrLogs"} {
			if *scripts[i], s.err = moejs.CompileScript(fmt.Sprintf("ssr%d.js", i), src); s.err != nil {
				s.err = fmt.Errorf("compiling the server bundle: %w", s.err)

				return
			}
		}
		s.pool = make(chan *ssrRuntime, runtime.GOMAXPROCS(0))
		s.compiled = map[string]*moejs.Script{}
	})

	return s.err
}

// invalidate drops the idle runtimes, after a publish.
func (s *liveSSR) invalidate() {
	s.mu.Lock()
	s.gen++
	s.mu.Unlock()
}

func (s *liveSSR) take() (*ssrRuntime, error) {
	s.mu.Lock()
	gen := s.gen
	s.mu.Unlock()
	for {
		select {
		case r := <-s.pool:
			if r.gen == gen {
				return r, nil
			}
		default:
			r, err := s.fresh()
			if err != nil {
				return nil, err
			}
			r.gen = gen

			return r, nil
		}
	}
}

// fresh is a new runtime with the server bundle loaded.
func (s *liveSSR) fresh() (*ssrRuntime, error) {
	rt := moejs.NewRuntime(moejs.Options{MutableIntrinsics: true})
	for _, sc := range []*moejs.Script{s.polyfill, s.bundle} {
		if _, err := rt.RunScript(sc); err != nil {
			return nil, fmt.Errorf("running the server bundle: %w", err)
		}
	}

	return &ssrRuntime{rt: rt, loaded: map[string]bool{}}, nil
}

func (s *liveSSR) put(r *ssrRuntime) {
	select {
	case s.pool <- r:
	default:
	}
}

// ssrPage is Inertia's answer from its SSR server.
type ssrPage struct {
	Head  []string `json:"head"`
	Body  string   `json:"body"`
	Error string   `json:"error,omitempty"`
	// Logs are what the render wrote with console.error and warn: a
	// component that threw, React's warnings.
	Logs []string `json:"logs,omitempty"`
}

// render is the page's {head, body}; the live components it names are
// loaded first.
func (c *CMS) renderSSR(ctx context.Context, page []byte) (*ssrPage, error) {
	s := &c.live.ssr
	if err := s.setup(c.cfg.LiveSSR); err != nil {
		return nil, err
	}
	r, err := s.take()
	if err != nil {
		return nil, err
	}
	for _, src := range liveSrcPattern.FindAllString(string(page), -1) {
		if r.loaded[src] {
			continue
		}
		script, err := c.ssrScript(ctx, src)
		if err != nil {
			return nil, err
		}
		if script == nil {
			continue
		}
		if _, err := r.rt.RunScript(script); err != nil {
			err = fmt.Errorf("live component %s: %w", src, err)
			c.live.errors.add(page, err.Error())

			return nil, err
		}
		r.loaded[src] = true
	}
	stop := time.AfterFunc(ssrTimeout, func() { r.rt.Interrupt(errors.New("the render took too long")) })
	out, err := r.render(s, page)
	if !stop.Stop() || err != nil {
		// An interrupted or failed runtime may hold half a render.
		if err == nil {
			err = errors.New("the render took too long")
		}
		c.live.errors.add(page, err.Error())

		return nil, err
	}
	s.put(r)
	if out.Error != "" {
		c.live.errors.add(page, out.Error)

		return nil, errors.New(out.Error)
	}
	c.live.errors.add(page, out.Logs...)
	for _, line := range out.Logs {
		report(ctx, errors.New(line), "server-rendering a page")
	}
	out.Logs = nil

	return out, nil
}

func (r *ssrRuntime) render(s *liveSSR, page []byte) (*ssrPage, error) {
	if err := r.rt.SetGlobal("__page", string(page)); err != nil {
		return nil, err
	}
	if _, err := r.rt.RunScript(s.call); err != nil {
		return nil, err
	}
	for range 100 {
		v, err := r.rt.RunScript(s.drain)
		if err != nil {
			return nil, err
		}
		got, err := r.rt.ToGo(v)
		if err != nil {
			return nil, err
		}
		if raw, ok := got.(string); ok {
			var out ssrPage
			if err := json.Unmarshal([]byte(raw), &out); err != nil {
				return nil, err
			}

			return &out, nil
		}
	}

	return nil, errors.New("the render never settled")
}

// ssrScript is the compiled SSR script of the live build served at src;
// nil when no build has that URL.
func (c *CMS) ssrScript(ctx context.Context, src string) (*moejs.Script, error) {
	if err := c.ensureLive(ctx); err != nil {
		return nil, err
	}
	s := &c.live.ssr
	s.mu.Lock()
	defer s.mu.Unlock()
	if sc, ok := s.compiled[src]; ok {
		return sc, nil
	}
	c.live.mu.Lock()
	b, ok := c.live.builds[src[len("/_cms/ui/"):len(src)-len(".js")]]
	c.live.mu.Unlock()
	if !ok {
		return nil, nil
	}
	sc, err := moejs.CompileScript(src, b.ssr)
	if err != nil {
		return nil, err
	}
	s.compiled[src] = sc

	return sc, nil
}

// SSRHandler is Inertia's SSR server: POST /render with the page answers
// {head, body}. Config.LiveSSR is the host's server bundle.
func (c *CMS) SSRHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /render", func(w http.ResponseWriter, r *http.Request) {
		page, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)

			return
		}
		out, err := c.renderSSR(r.Context(), page)
		if err != nil {
			report(r.Context(), err, "server-rendering a page")
			http.Error(w, err.Error(), http.StatusInternalServerError)

			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})

	return mux
}

// serveSSR listens on INERTIA_SSR_URL's address when INERTIA_SSR is on and
// the host gave its server bundle. A port someone else holds (a Node SSR
// server) is left to them.
func (c *CMS) serveSSR(ctx context.Context, on bool, ssrURL string) {
	if !on || len(c.cfg.LiveSSR) == 0 {
		return
	}
	u, err := url.Parse(ssrURL)
	if err != nil {
		report(ctx, err, "reading INERTIA_SSR_URL")

		return
	}
	ln, err := net.Listen("tcp", u.Host)
	if err != nil {
		report(ctx, err, "listening for server renders")

		return
	}
	go func() { _ = http.Serve(ln, c.SSRHandler()) }()
}

// liveSample is a value of each field as an editor might leave it, for
// the check of a module the agent saved.
func liveSample(fields []liveField) Props {
	out := Props{}
	for _, f := range fields {
		var v any
		switch f.Type {
		case "text", "textarea":
			v = "Sample " + f.Name
		case "number":
			v = 3
		case "boolean":
			v = true
		case "select":
			v = f.Options[0]
			if f.Multiple {
				v = f.Options[:1]
			}
		case "date":
			v = "2026-01-31"
		case "color":
			v = "#336699"
		case "media":
			v = "/sample.jpg"
			if f.Multiple {
				v = []any{"/sample.jpg", "/sample-2.jpg"}
			}
		case "richtext":
			v = "<p>Sample <strong>text</strong></p>"
		case "link":
			v = map[string]any{"href": "/", "type": "url", "label": "Sample link"}
		case "pages":
			v = []any{map[string]any{"id": "1", "name": "Sample page", "url": "/"}}
		case "repeater":
			v = []any{liveSample(f.Fields), liveSample(f.Fields)}
		}
		if f.Default != nil {
			v = f.Default
		}
		out[f.Name] = v
	}

	return out
}

// liveCheck renders a build the way a page would, with sample values for
// its fields and its data resolved on the site as it is: the HTML, or what
// failed, for the agent. It needs the host's server bundle; without one it
// answers "", nil.
func (c *CMS) liveCheck(ctx context.Context, locale string, b *liveBuild) (string, []string, error) {
	if len(c.cfg.LiveSSR) == 0 {
		return "", nil, nil
	}
	rc := c.newResolveContext(ctx, Locales{Locale: locale}, now(ctx))
	props, err := rc.liveData(b, liveSample(b.fields))
	if err != nil {
		return "", nil, err
	}
	raw, err := json.Marshal(props)
	if err != nil {
		return "", nil, err
	}
	s := &c.live.ssr
	if err := s.setup(c.cfg.LiveSSR); err != nil {
		return "", nil, err
	}
	script, err := moejs.CompileScript(liveSrc(b.hash), b.ssr)
	if err != nil {
		return "", nil, err
	}
	// A fresh runtime: the draft must not stay in one the site renders with.
	r, err := s.fresh()
	if err != nil {
		return "", nil, err
	}
	if _, err := r.rt.RunScript(script); err != nil {
		return "", nil, fmt.Errorf("loading the component: %w", err)
	}
	stop := time.AfterFunc(ssrTimeout, func() { r.rt.Interrupt(errors.New("the render took too long")) })
	defer stop.Stop()
	if err := r.rt.SetGlobal("__liveProps", string(raw)); err != nil {
		return "", nil, err
	}
	check, err := moejs.CompileScript("check.js", fmt.Sprintf(`globalThis.__ssrLogs = []; globalThis.__renderLive(%q, globalThis.__liveProps)`, liveSrc(b.hash)))
	if err != nil {
		return "", nil, err
	}
	v, err := r.rt.RunScript(check)
	if err != nil {
		return "", nil, err
	}
	html, _ := r.rt.ToGo(v)
	logsV, _ := r.rt.RunScript(s.logs)
	logs, _ := r.rt.ToGo(logsV)
	var lines []string
	if list, ok := logs.([]any); ok {
		for _, l := range list {
			lines = append(lines, fmt.Sprint(l))
		}
	}
	out, _ := html.(string)

	return out, lines, nil
}

// liveDataCall runs the module's data export on globalThis.__in; cms.pages
// in an older module is the pages data function.
const liveDataCall = `(() => {
  const cms = { pages: (args) => ({ $tbtopData: "pages", args }) };
  return JSON.stringify((__mod.data ?? __mod.loader)({ ...JSON.parse(globalThis.__in), cms }) ?? {});
})()`

var liveDataScript = sync.OnceValues(func() (*moejs.Script, error) { return moejs.CompileScript("data.js", liveDataCall) })

// runData runs the module's data export with in (props and locale, JSON)
// in a fresh moejs runtime, compiled once per build: its answer as JSON.
func (b *liveBuild) runData(in string) (string, error) {
	b.dataOnce.Do(func() { b.dataScript, b.dataErr = moejs.CompileScript(liveSrc(b.hash)+".server.js", b.server) })
	if b.dataErr != nil {
		return "", b.dataErr
	}
	call, err := liveDataScript()
	if err != nil {
		return "", err
	}
	rt := moejs.NewRuntime(moejs.Options{MemoryLimit: int64(liveVMLimits.memory)})
	stop := time.AfterFunc(liveVMLimits.time, func() { rt.Interrupt(fmt.Errorf("took more than %s", liveVMLimits.time)) })
	defer stop.Stop()
	if err := rt.SetGlobal("__in", in); err != nil {
		return "", err
	}
	if _, err := rt.RunScript(b.dataScript); err != nil {
		return "", err
	}
	v, err := rt.RunScript(call)
	if err != nil {
		return "", err
	}
	out, err := rt.ToGo(v)
	if err != nil {
		return "", err
	}
	s, _ := out.(string)

	return s, nil
}
