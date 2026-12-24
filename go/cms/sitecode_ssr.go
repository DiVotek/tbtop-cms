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
	"sync"
	"time"

	"github.com/MoeForge/moejs"
)

/* The server render of site files (experimental, Config.SiteCode.SSR). The
cms is the site's Inertia SSR server: Inertia posts the page to INERTIA_SSR_URL
and gets {head, body} back, as from its Node server, but the render runs in
moejs, a JavaScript engine written in Go, inside this process. It evaluates
the host's own server bundle (createInertiaApp + renderToString, built with
vite --ssr as one script), which sets globalThis.__inertiaRender, and then the
SSR build of each site files the page names, so SiteCode renders it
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
// Inertia's Link and useForm read a URL's parts; http(s) only.
globalThis.URLSearchParams ??= class {
  constructor(q = "") { this.list = String(q).replace(/^\?/, "").split("&").filter(Boolean).map((p) => p.split("=").map((x) => decodeURIComponent(x.replace(/\+/g, " ")))); }
  get(k) { const p = this.list.find((p) => p[0] === k); return p ? p[1] ?? "" : null; }
  has(k) { return this.get(k) !== null; }
  forEach(f) { this.list.forEach((p) => f(p[1] ?? "", p[0])); }
  [Symbol.iterator]() { return this.list[Symbol.iterator](); }
  toString() { return this.list.map((p) => p.map(encodeURIComponent).join("=")).join("&"); }
};
globalThis.URL ??= class {
  constructor(href, base) {
    let s = String(href);
    if (!/^[a-z][a-z0-9+.-]*:/i.test(s)) {
      if (base === undefined) throw new TypeError("Invalid URL: " + s);
      const b = new URL(String(base));
      s = s.startsWith("//") ? b.protocol + s : s.startsWith("/") ? b.origin + s
        : s.startsWith("?") ? b.origin + b.pathname + s : s.startsWith("#") || s === "" ? b.origin + b.pathname + b.search + s
        : b.origin + b.pathname.replace(/[^/]*$/, "") + s;
    }
    const m = s.match(/^([a-z][a-z0-9+.-]*:)(?:\/\/([^/?#]*))?([^?#]*)(\?[^#]*)?(#.*)?$/i);
    this.protocol = m[1].toLowerCase(); this.host = m[2] ?? ""; this.pathname = m[3] || (m[2] ? "/" : "");
    this.search = m[4] ?? ""; this.hash = m[5] ?? ""; [this.hostname, this.port = ""] = this.host.split(":");
  }
  get origin() { return this.host ? this.protocol + "//" + this.host : "null"; }
  get searchParams() { return new URLSearchParams(this.search); }
  get href() { return (this.host ? this.origin : this.protocol) + this.pathname + this.search + this.hash; }
  toString() { return this.href; }
};
// Inertia's useForm tests its values against these.
for (const name of ["Blob", "File", "FileList", "FormData"]) globalThis[name] ??= class {};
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

// siteSSR renders pages with a pool of moejs runtimes.
type siteSSR struct {
	once sync.Once
	err  error
	// scripts are compiled once and run in every runtime.
	polyfill, bundle, call, drain, logs *moejs.Script
	pool                                chan *ssrRuntime
	// gen counts the publishes: a runtime of an older generation is
	// dropped, so a replaced component's code does not stay around.
	mu  sync.Mutex
	gen int
	// compiled are the site files' SSR scripts by URL.
	compiled map[string]*moejs.Script
	// resting are the pages stopped at their limit, by the URL of their
	// module, until when.
	resting map[string]time.Time
}

type ssrRuntime struct {
	rt     *moejs.Runtime
	gen    int
	loaded map[string]bool
}

var siteSrcPattern = regexp.MustCompile(`/_cms/ui/[0-9a-f]{16}\.js`)

// siteEntryPattern finds the module of a page written as code in its props.
var siteEntryPattern = regexp.MustCompile(`"src":"(/_cms/ui/[0-9a-f]{16}\.js)"`)

// errPageRests is reported by Inertia's client, once per visit, as any failed
// server render is; the reason was reported when the page hit its limit.
var errPageRests = errors.New("the page hit a limit just now, it renders in the browser")

// setup compiles the scripts every runtime runs.
func (s *siteSSR) setup(bundle []byte) error {
	s.once.Do(func() {
		scripts := []**moejs.Script{&s.polyfill, &s.bundle, &s.call, &s.drain, &s.logs}
		for i, src := range []string{ssrPolyfill + siteTextJS, string(bundle), ssrCall, ssrDrain, "globalThis.__ssrLogs"} {
			if *scripts[i], s.err = moejs.CompileScript(fmt.Sprintf("ssr%d.js", i), src); s.err != nil {
				s.err = fmt.Errorf("compiling the server bundle: %w", s.err)

				return
			}
		}
		s.pool = make(chan *ssrRuntime, vmRuns)
		s.compiled = map[string]*moejs.Script{}
		s.resting = map[string]time.Time{}
	})

	return s.err
}

// invalidate drops the idle runtimes, after a publish.
func (s *siteSSR) invalidate() {
	s.mu.Lock()
	s.gen++
	clear(s.resting)
	s.mu.Unlock()
}

func (s *siteSSR) isResting(entry string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return time.Now().Before(s.resting[entry])
}

func (s *siteSSR) take() (*ssrRuntime, error) {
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
func (s *siteSSR) fresh() (*ssrRuntime, error) {
	rt := moejs.NewRuntime(moejs.Options{MutableIntrinsics: true, MemoryLimit: renderLimit.memory})
	for _, sc := range []*moejs.Script{s.polyfill, s.bundle} {
		if _, err := rt.RunScript(sc); err != nil {
			return nil, fmt.Errorf("running the server bundle: %w", err)
		}
	}

	return &ssrRuntime{rt: rt, loaded: map[string]bool{}}, nil
}

// put keeps r for the next render, unless what the files keep between renders
// (a list a module only adds to) has reached the memory limit.
func (s *siteSSR) put(r *ssrRuntime) {
	r.rt.ReleaseCallData()
	if r.rt.RebaseAllocation(nil) != nil {
		return
	}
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

// render is the page's {head, body}; the site files it names are
// loaded first.
func (c *CMS) renderSSR(ctx context.Context, page []byte) (*ssrPage, error) {
	s := &c.modules.ssr
	if err := s.setup(c.cfg.SiteCode.SSR); err != nil {
		return nil, err
	}
	entry := ""
	if m := siteEntryPattern.FindSubmatch(page); m != nil {
		entry = string(m[1])
	}
	if s.isResting(entry) {
		return nil, errPageRests
	}
	r, err := s.take()
	if err != nil {
		return nil, err
	}
	var out *ssrPage
	err = runVM(ctx, r.rt, renderLimit, func() error {
		// It may have hit the limit while this render waited for a slot.
		if s.isResting(entry) {
			return errPageRests
		}
		for _, src := range siteSrcPattern.FindAllString(string(page), -1) {
			if r.loaded[src] {
				continue
			}
			script, err := c.ssrScript(ctx, src)
			if err != nil {
				return err
			}
			if script == nil {
				continue
			}
			if _, err := r.rt.RunScript(script); err != nil {
				return fmt.Errorf("site files %s: %w", src, err)
			}
			r.loaded[src] = true
		}
		out, err = r.render(s, page)

		return err
	})
	if err != nil {
		if entry != "" && errors.Is(err, errVMLimit) {
			s.mu.Lock()
			s.resting[entry] = time.Now().Add(vmRest)
			s.mu.Unlock()
		}

		return nil, err
	}
	s.put(r)
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	for _, line := range out.Logs {
		report(ctx, errors.New(line), "server-rendering a page")
	}
	out.Logs = nil
	out.hoistSiteLinks()

	return out, nil
}

// siteLinkPattern is a stylesheet or module preload of the site files, as
// React's renderToString writes it where SiteCode renders it.
var siteLinkPattern = regexp.MustCompile(`<link rel="(?:stylesheet|modulepreload)" href="/_cms/ui(?:-sdk)?/[^"]+"(?: data-precedence="tbtop-site")?/>`)

// hoistSiteLinks moves the site's stylesheet and module preloads from the
// body to the head. renderToString leaves them in the body, where Chrome
// does not block the first paint on them: the page showed in the host's
// colours for a frame on every load. React's client finds a precedence
// stylesheet by its href anywhere in the document, so hydration is not
// affected.
func (p *ssrPage) hoistSiteLinks() {
	seen := map[string]bool{}
	p.Body = siteLinkPattern.ReplaceAllStringFunc(p.Body, func(link string) string {
		if !seen[link] {
			seen[link] = true
			p.Head = append(p.Head, link)
		}

		return ""
	})
}

func (r *ssrRuntime) render(s *siteSSR, page []byte) (*ssrPage, error) {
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

// ssrScript is the compiled SSR script of the module served at src;
// nil when no build has that URL.
func (c *CMS) ssrScript(ctx context.Context, src string) (*moejs.Script, error) {
	s := &c.modules.ssr
	s.mu.Lock()
	defer s.mu.Unlock()
	if sc, ok := s.compiled[src]; ok {
		return sc, nil
	}
	c.modules.mu.Lock()
	b, ok := c.modules.builds[src[len("/_cms/ui/"):len(src)-len(".js")]]
	c.modules.mu.Unlock()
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
// {head, body}. Config.SiteCode.SSR is the host's server bundle.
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
			if !errors.Is(err, errPageRests) {
				report(r.Context(), err, "server-rendering a page")
			}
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
	if !on || len(c.cfg.SiteCode.SSR) == 0 {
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

// siteDataCall runs the module's data export on globalThis.__in.
const siteDataCall = `(() => {
  const { data } = __mod;
  return JSON.stringify(data ? data(JSON.parse(globalThis.__in)) ?? {} : {});
})()`

var siteDataScript = sync.OnceValues(func() (*moejs.Script, error) { return moejs.CompileScript("data.js", siteDataCall) })

// runData runs the module's data export with in (props and locale, JSON)
// in a fresh moejs runtime, compiled once per build: its answer as JSON.
func (b *siteBuild) runData(ctx context.Context, in string) (string, error) {
	b.dataOnce.Do(func() { b.dataScript, b.dataErr = moejs.CompileScript(moduleSrc(b.hash)+".server.js", b.server) })
	if b.dataErr != nil {
		return "", b.dataErr
	}
	call, err := siteDataScript()
	if err != nil {
		return "", err
	}
	rt := moejs.NewRuntime(moejs.Options{MemoryLimit: dataLimit.memory})
	var answer string
	err = runVM(ctx, rt, dataLimit, func() error {
		if err := rt.SetGlobal("__in", in); err != nil {
			return err
		}
		if _, err := rt.RunScript(b.dataScript); err != nil {
			return err
		}
		v, err := rt.RunScript(call)
		if err != nil {
			return err
		}
		out, err := rt.ToGo(v)
		answer, _ = out.(string)

		return err
	})

	return answer, err
}
