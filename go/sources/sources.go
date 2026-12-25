// Package sources is where a site's visitors come from: each arrival from
// outside (a search, an ad, a chat's link, a newsletter's UTM tags), kept in
// the visitor's cookie and stored with what they make in the end, such as a
// form submission. Nothing is stored for a visitor who makes nothing.
//
// The cms installs Track in the web group and keeps the arrivals with every
// form submission; a package keeps them with its own records:
//
//	if err := sources.Keep(ctx, "booking", booking.ID); err != nil { … }
//	chains, err := sources.Of(ctx, "booking", ids...)
package sources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/cookie"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"
)

const (
	// Table holds the arrivals that led to each record.
	Table = "tbtop_sources"
	// Cookie is the visitor's cookie of arrivals, encrypted as the web
	// group's are.
	Cookie = "cms_sources"
	// Submission is the kind of a form submission's arrivals; its id is the
	// submission's.
	Submission = "submission"

	lifetime = 90 * 24 * time.Hour
	// maxText is a kept value's longest length, in characters; maxBytes the
	// cookie's before encryption, which browsers drop over 4 KB after it.
	maxText, maxBytes = 60, 1800
	// again is how soon the same source is a reload, not an arrival.
	again = 30 * time.Minute
)

// Arrival is one coming to the site from outside; with no referrer, tag or
// click id, a direct one.
type Arrival struct {
	// At is the arrival's Unix time.
	At int64 `json:"t"`
	// Referrer is the host the visitor came from, without www.
	Referrer string `json:"r,omitempty"`
	// Click is the ad network's click parameter's name (gclid).
	Click string `json:"c,omitempty"`
	// Source, Medium, Campaign, Term and Content are the utm_ tags.
	Source   string `json:"s,omitempty"`
	Medium   string `json:"m,omitempty"`
	Campaign string `json:"n,omitempty"`
	Term     string `json:"k,omitempty"`
	Content  string `json:"o,omitempty"`
	// Landing is the path they came to.
	Landing string `json:"l,omitempty"`
}

// clicks are the ad networks' click parameters. Facebook's fbclid is on every
// link from it, paid or not.
var clicks = []string{"gclid", "gbraid", "wbraid", "msclkid", "ttclid", "fbclid"}

// Track is the middleware that keeps the visitor's arrivals, except at the
// paths under skip (the admin), and gives them to the request's context.
// allowed says whether the visitor agreed to it: without, no arrival is
// kept, the context has none and a cookie already there is removed.
func Track(skip func() string, allowed func(*web.Request) bool) web.Middleware {
	return web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		raw := r.CookieValue(Cookie)
		var chain []Arrival
		_ = json.Unmarshal([]byte(raw), &chain)
		arrival, arrived := arrivalOf(r, skip(), chain)
		if (arrived || raw != "") && !allowed(r) {
			res := next(r)
			if res != nil && raw != "" {
				res.WithCookie(cookie.Forget(Cookie))
			}

			return res
		}
		if !arrived {
			return next(r.WithContext(context.WithValue(r.Context(), contextKey{}, chain)))
		}
		res := next(r)
		if packed := pack(append(chain, arrival)); res != nil && packed != "" {
			res.WithCookie(cookie.New(Cookie, packed, lifetime))
		}

		return res
	})
}

// Record keeps in res the arrival of a visitor who agreed to it only after the
// page they came to: landing is that page's URL and referrer its
// document.referrer, as the browser held them until then. The rules are
// Track's; nothing on a site without Track. The caller checks the consent.
func Record(r *web.Request, res *web.Response, skip, landing, referrer string) {
	chain, tracked := r.Context().Value(contextKey{}).([]Arrival)
	page, err := url.Parse(landing)
	if !tracked || err != nil {
		return
	}
	arrival, arrived := arrivalAt(r, page, referrer, skip, chain)
	if packed := pack(append(chain, arrival)); arrived && packed != "" {
		res.WithCookie(cookie.New(Cookie, packed, lifetime))
	}
}

type contextKey struct{}

// arrivalOf is the arrival the request is; false for any other request.
func arrivalOf(r *web.Request, skip string, chain []Arrival) (Arrival, bool) {
	h := r.Header
	if r.Method != http.MethodGet || r.IsPrefetch() || h.Get("X-Inertia") != "" || !strings.Contains(h.Get("Accept"), "text/html") {
		return Arrival{}, false
	}

	return arrivalAt(r, r.URL, h.Get("Referer"), skip, chain)
}

// arrivalAt is the arrival at page from referer, a URL; false when it is none:
// the admin, a reload, or a click on the site itself.
func arrivalAt(r *web.Request, page *url.URL, referer, skip string, chain []Arrival) (Arrival, bool) {
	path := page.Path
	if skip != "" && (path == skip || strings.HasPrefix(path, skip+"/")) {
		return Arrival{}, false
	}
	query := page.Query()
	host, inside := referrer(r, referer)
	tag := func(name string) string { return short(query.Get("utm_" + name)) }
	a := Arrival{
		At: date.Now(r).Unix(), Referrer: short(host), Landing: short(path),
		Source: tag("source"), Medium: tag("medium"), Campaign: tag("campaign"), Term: tag("term"), Content: tag("content"),
	}
	for _, name := range clicks {
		if query.Get(name) != "" {
			a.Click = name

			break
		}
	}
	if len(chain) == 0 {
		// Without the first page's arrival (no consent yet), a click on the site
		// says nothing about where the visitor came from.
		return a, !(a.direct() && inside)
	}
	last := chain[len(chain)-1]
	if a.direct() || a.same(last) && a.At-last.At < int64(again.Seconds()) {
		return Arrival{}, false
	}

	return a, true
}

// referrer is the host of referer, "" for none, and whether it is the site.
func referrer(r *web.Request, referer string) (host string, inside bool) {
	from, err := url.Parse(referer)
	if err != nil || from.Hostname() == "" {
		return "", false
	}
	own := (&url.URL{Host: r.Host}).Hostname()
	if app, err := url.Parse(config.From(r).App.URL); err == nil && bare(app.Hostname()) == bare(from.Hostname()) {
		return "", true
	}

	if bare(from.Hostname()) == bare(own) {
		return "", true
	}

	return bare(from.Hostname()), false
}

func bare(host string) string { return strings.TrimPrefix(strings.ToLower(host), "www.") }

func short(text string) string {
	runes := []rune(strings.ToValidUTF8(strings.TrimSpace(text), ""))

	return string(runes[:min(len(runes), maxText)])
}

func (a Arrival) direct() bool { return a.Referrer == "" && a.Click == "" && a.Source == "" }

func (a Arrival) same(b Arrival) bool {
	a.At, a.Landing, b.At, b.Landing = 0, "", 0, ""

	return a == b
}

// pack is the chain as the cookie keeps it: the first arrival and as many of
// the last as fit.
func pack(chain []Arrival) string {
	for {
		raw, err := json.Marshal(chain)
		if err != nil {
			return ""
		}
		if len(raw) <= maxBytes || len(chain) == 1 {
			return string(raw)
		}
		drop := 1
		if len(chain) == 2 {
			drop = 0
		}
		chain = append(chain[:drop:drop], chain[drop+1:]...)
	}
}

// Keep stores the arrivals of ctx's visitor with the record of kind and id
// they made; nothing when the visitor has none (or did not agree to it). A
// record keeps its first arrivals: a second Keep changes nothing. The
// caller reports an error and lets the record stand.
func Keep(ctx context.Context, kind, id string) error {
	chain, _ := ctx.Value(contextKey{}).([]Arrival)
	if len(chain) == 0 {
		return nil
	}
	raw, err := json.Marshal(chain)
	if err != nil {
		return err
	}
	_, err = db.Table(Table).InsertOrIgnore(ctx, db.Values{
		"kind": kind, "subject_id": id, "arrivals": string(raw), "created_at": date.Now(ctx).UTC().Truncate(time.Second),
	})

	return err
}

// Of are the arrivals that led to each of the records of kind, by id, the
// first one first.
func Of(ctx context.Context, kind string, ids ...string) (map[string][]Arrival, error) {
	out := map[string][]Arrival{}
	if len(ids) == 0 {
		return out, nil
	}
	type row struct {
		ID       string `db:"subject_id"`
		Arrivals string `db:"arrivals"`
	}
	rows, err := db.Table(Table).Select("subject_id", "arrivals").WhereEq("kind", kind).WhereIn("subject_id", ids).Get[row](ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		var chain []Arrival
		if json.Unmarshal([]byte(r.Arrivals), &chain) == nil {
			out[r.ID] = chain
		}
	}

	return out, nil
}
