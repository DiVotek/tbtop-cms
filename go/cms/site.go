package cms

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/rate"
	"go.laravel.com/routing"
	"go.laravel.com/tracing"
	"go.laravel.com/web"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

// siteRequest is the parts of a request the site reads.
type siteRequest struct {
	// uri is the path and query, as routed (/blog?page=2).
	uri string
	// sent is the request target as sent: the kernel routes /blog/ as /blog,
	// the canonical redirect needs the slash.
	sent      string
	accept    string
	inertia   bool
	referer   string
	userAgent string
	// preview is a cms admin or a valid signed link: a page that is not live
	// answers too.
	preview bool
}

func (r siteRequest) path() string {
	path, _, _ := strings.Cut(r.uri, "?")

	return path
}

func (r siteRequest) query() string {
	_, q, _ := strings.Cut(r.uri, "?")

	return q
}

type answerKind int

const (
	answerPage answerKind = iota
	answerRedirect
	answerText
)

// answer is what the site route answers: an Inertia page, a redirect or a text file.
type answer struct {
	kind        answerKind
	component   string
	url         string
	shared      map[string]any
	props       map[string]any
	status      int
	headers     [][2]string
	location    string
	contentType string
	body        string
	// miss is a path no page or redirect answers: what the 404 log records.
	miss *notFoundHit
}

func textAnswer(contentType, body string, headers ...[2]string) *answer {
	return &answer{kind: answerText, contentType: contentType, body: body, status: 200, headers: headers}
}

// notFoundHit is a missed path, for the 404 log.
type notFoundHit struct {
	locale, path, referer, userAgent string
}

func (c *CMS) routes(route *routing.Router) {
	route.Middleware(web.MiddlewareFunc(c.localizeForm), middleware.Throttle{Limit: rate.PerMinute(10), Bucket: "tbtop-cms.forms"}).
		Post("/_cms/forms/{locale}/{page}/{block}", c.Submit).Name("tbtop-cms.forms.submit").
		Limits(c.cfg.Forms.Limits)
	route.Middleware(middleware.Throttle{Limit: rate.PerMinute(10), Bucket: "tbtop-cms.sources"}).
		Post("/_cms/sources", c.recordArrival).Name("tbtop-cms.sources")
	route.Post(c.cfg.AdminPath+"/entry-search", c.entrySearch).Name("tbtop-cms.entry-search")
	route.Post(c.cfg.AdminPath+linkPageSearchPath, c.linkPageSearch).Name("tbtop-cms.link.page-search")
	route.Fallback(c.Show).Name("tbtop-cms.page")
}

// Show answers a site path: the page through the host's Inertia middleware, a
// redirect, or one of the site's files. Every answer carries the security
// headers.
func (c *CMS) Show(r *web.Request) *web.Response {
	res := c.show(r)
	for _, h := range c.securityHeaders() {
		res = res.WithHeader(h[0], h[1])
	}

	return res
}

func (c *CMS) show(r *web.Request) *web.Response {
	req := siteRequest{
		uri:       r.URL.RequestURI(),
		sent:      sentURI(r),
		accept:    r.Header.Get("Accept"),
		inertia:   r.Header.Get("X-Inertia") != "",
		referer:   r.Header.Get("Referer"),
		userAgent: r.Header.Get("User-Agent"),
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		return web.Abort(405)
	}
	preview, err := c.hasPreviewAccess(r)
	if err != nil {
		return web.Fail(err)
	}
	req.preview = preview
	a, err := c.answer(r, req, now(r))
	if err != nil {
		return web.Fail(err)
	}
	switch a.kind {
	case answerRedirect:
		return web.Redirect(a.location).WithStatus(a.status).WithHeader("Content-Type", "text/html; charset=utf-8")
	case answerText:
		res := web.Text(a.body).WithHeader("Content-Type", a.contentType)
		for _, h := range a.headers {
			res = res.WithHeader(h[0], h[1])
		}

		return res
	}
	if a.miss != nil {
		c.recordMiss(r, *a.miss)
	}
	for key, value := range a.shared {
		inertia.Share(r, key, value)
	}
	if seo, ok := a.props["seo"].(map[string]any); ok {
		mergeHead(r, seo)
	}
	res := inertia.Render(a.component, inertia.Props(a.props)).WithStatus(a.status)
	for _, h := range a.headers {
		res = res.WithHeader(h[0], h[1])
	}

	return res
}

// answer is GET uri at now, for a visitor or, with req.preview, an editor.
func (c *CMS) answer(ctx context.Context, req siteRequest, at time.Time) (*answer, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, err
	}
	if redirect, err := c.redirectByQuery(ctx, req.sent, languages, at); redirect != nil || err != nil {
		return redirect, err
	}
	if location, ok := canonicalURI(req.sent); ok {
		return &answer{kind: answerRedirect, location: location, status: 301}, nil
	}
	def := defaultLocale(languages)
	if location, ok := withoutDefaultLocale(req.path(), req.query(), def); ok {
		return &answer{kind: answerRedirect, location: c.absolute(location), status: 301}, nil
	}
	locale, path := splitLocale(req.path(), languages, def)
	locales := Locales{Locale: locale, Fallback: def, All: localeList(languages)}
	settings, err := c.frontendSettings(ctx)
	if err != nil {
		return nil, err
	}
	disc := newDiscovery(settings)
	if file, err := c.siteFile(ctx, req.path(), locales, languages, disc, at); file != nil || err != nil {
		return file, err
	}
	rc := c.newResolveContext(ctx, locales, at)

	suffix, isTwin := "", false
	if disc.markdown {
		suffix, isTwin = markdownSuffixPath(path)
	}
	wantsMarkdown := isTwin || (disc.markdown && acceptsMarkdown(req.accept, req.inertia))
	if isTwin {
		path = suffix
	}
	// Markdown is for agents: never a draft or a preview.
	page, err := c.sitePage(ctx, locale, path, at, req.preview && !wantsMarkdown)
	if err != nil {
		return nil, err
	}
	isDraft := false
	if page != nil && req.preview && !wantsMarkdown && req.asksDraft() {
		draft, err := c.draftOf(ctx, page.ID)
		if err != nil {
			return nil, err
		}
		if page, err = draft.over(page); err != nil {
			return nil, err
		}
		isDraft = draft != nil
		rc.draft = isDraft
	}
	if page != nil {
		// A source-backed page whose object is gone renders nothing: the same
		// answer as an unpublished page, for the gap until host code retires it.
		source, ok, err := c.pageSource(rc, page)
		if err != nil {
			return nil, err
		}
		if !ok {
			page = nil
		}
		rc.source = source
	}
	if page != nil {
		var span tracing.Span
		rc, span = rc.traced("cms.page", "cms.page.id", page.ID, "cms.page.type", page.Type, "cms.locale", locale)
		defer span.End()
	}
	if page == nil {
		if redirect, err := c.redirect(ctx, path, req.query(), locales, languages, at); redirect != nil || err != nil {
			return redirect, err
		}
		a, err := c.notFound(rc, req, languages)
		if err != nil {
			return nil, err
		}
		a.miss = &notFoundHit{locale: locale, path: redirectPath(path), referer: req.referer, userAgent: req.userAgent}

		return a, nil
	}
	if wantsMarkdown {
		a, err := c.markdownAnswer(rc, page, languages, disc, settings, isTwin)
		if errors.Is(err, errPastLastPage) {
			return c.notFound(c.newResolveContext(ctx, locales, at), req, languages)
		}

		return a, err
	}
	shared, err := c.shared(rc, languages, page)
	if err != nil {
		return nil, err
	}
	props, err := c.pageProps(rc, page, path, languages)
	if errors.Is(err, errPastLastPage) {
		// A paged archive past its last page.
		return c.notFound(c.newResolveContext(ctx, locales, at), req, languages)
	}
	if err != nil {
		return nil, err
	}
	headers := c.advertise(props, path, locales, disc)
	if isDraft || !page.IsLive(at) {
		// A draft, or a page that is not live, is reached with preview access
		// only.
		props["isPreview"] = true
		asMap(props["seo"])["noindex"] = true
		headers = previewHeaders(disc)
	}
	if isDraft && page.Status == "published" {
		cms := cloneMap(asMap(shared["cms"]))
		cms["strings"] = map[string]any{"previewBanner": lang.T(ctx, locale, "pages.preview.edits_banner")}
		shared = cloneMap(shared)
		shared["cms"] = cms
	}

	return &answer{
		kind:      answerPage,
		component: c.cfg.Component,
		url:       req.uri,
		shared:    shared,
		props:     props,
		status:    200,
		headers:   headers,
	}, nil
}

// previewHeaders: noindex, and no Link to a twin or llms.txt for a preview.
func previewHeaders(disc discovery) [][2]string {
	headers := [][2]string{{"X-Robots-Tag", "noindex"}}
	if disc.markdown {
		headers = append(headers, [2]string{"Vary", "Accept"})
	}

	return headers
}

func defaultLocale(languages []LanguageRow) string {
	for _, l := range languages {
		if l.IsDefault {
			return l.Locale
		}
	}

	return ""
}

func localeList(languages []LanguageRow) []string {
	out := make([]string, len(languages))
	for i, l := range languages {
		out[i] = l.Locale
	}

	return out
}

// sitePage is the page at path in locale: live only, unless withDrafts.
func (c *CMS) sitePage(ctx context.Context, locale, path string, at time.Time, withDrafts bool) (*PageRow, error) {
	page, err := c.store.pageByPath(ctx, locale, path)
	if err != nil || page == nil || (!withDrafts && !page.IsLive(at)) {
		return nil, err
	}

	return page, nil
}

// advertise is X-Robots-Tag from the page's own noindex verdict, and Link to
// its markdown twin and its locale's llms.txt.
func (c *CMS) advertise(props map[string]any, path string, locales Locales, disc discovery) [][2]string {
	var headers [][2]string
	if seo := asMap(props["seo"]); seo["noindex"] == true {
		headers = append(headers, [2]string{"X-Robots-Tag", "noindex"})
	}
	var links []string
	if disc.markdown {
		headers = append(headers, [2]string{"Vary", "Accept"})
		twin := c.markdownURL(path, locales.Locale, locales.Fallback)
		links = append(links, "<"+twin+`>; rel="alternate"; type="text/markdown"`)
	}
	if disc.llms {
		llms := c.absolute(c.urlPath("llms.txt", locales.Locale, locales.Fallback))
		links = append(links, "<"+llms+`>; rel="describedby"; type="text/plain"`)
	}
	if len(links) > 0 {
		headers = append(headers, [2]string{"Link", strings.Join(links, ", ")})
	}

	return headers
}

// urlPath is /uk/path off the default locale, /path on it.
func (c *CMS) urlPath(path, locale, def string) string {
	path = strings.Trim(path, "/")
	if locale != "" && locale != def {
		if path == "" {
			return "/" + locale
		}

		return "/" + locale + "/" + path
	}

	return "/" + path
}

func (c *CMS) absolute(urlPath string) string {
	if urlPath == "/" {
		return c.baseURL()
	}

	return c.baseURL() + urlPath
}

func (c *CMS) markdownURL(path, locale, def string) string {
	if path == "" {
		path = "index"
	}

	return c.absolute(c.urlPath(path, locale, def) + ".md")
}

// sentURI is the origin-form request target as the client sent it.
func sentURI(r *web.Request) string {
	if strings.HasPrefix(r.RequestURI, "/") {
		return r.RequestURI
	}

	return r.URL.RequestURI()
}

// canonicalURI is the 301 target of a duplicate spelling of a site URL:
// /index.php/about and /about/ both mean /about. Root-relative, one leading
// slash only (//host or /\host in a Location is another site to a browser).
func canonicalURI(uri string) (string, bool) {
	if uri == "" {
		return "", false
	}
	path, query, hasQuery := strings.Cut(uri, "?")
	canonical := path
	if canonical == "/index.php" || strings.HasPrefix(canonical, "/index.php/") {
		canonical = strings.TrimPrefix(canonical, "/index.php")
	}
	canonical = "/" + strings.Trim(canonical, `/\`)
	if canonical == path {
		return "", false
	}
	if hasQuery {
		canonical += "?" + query
	}

	return canonical, true
}

// withoutDefaultLocale is the 301 target of a path under the default locale's
// prefix (/en/about → /about), which has no URL of its own. Empty segments go,
// so /en//evil.example cannot become a protocol-relative //evil.example.
func withoutDefaultLocale(path, query, def string) (string, bool) {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	if def == "" || segments[0] != def {
		return "", false
	}
	rest := slices.DeleteFunc(segments[1:], func(s string) bool { return s == "" })
	location := "/" + strings.Join(rest, "/")
	if query != "" {
		location += "?" + query
	}

	return location, true
}

// splitLocale: /uk/pro-nas → (uk, pro-nas); a path without a known
// non-default prefix is the default locale's.
func splitLocale(uri string, languages []LanguageRow, def string) (string, string) {
	path, _, _ := strings.Cut(uri, "?")
	path = strings.Trim(path, "/")
	first, rest, _ := strings.Cut(path, "/")
	for _, l := range languages {
		if l.IsFrontendActive && l.Locale == first && l.Locale != def {
			return first, rest
		}
	}

	return def, path
}

// discovery is what the site advertises to crawlers and agents.
type discovery struct {
	// indexing is seo.indexing_enabled (default on).
	indexing bool
	// markdown: twins are served (seo.markdown.enabled, and indexing on).
	markdown bool
	// llms: llms.txt is served (seo.llms_txt.enabled, and indexing on).
	llms bool
	// signals is the Content-Signal value, when seo.content_signals.enabled.
	signals string
	// robotsExtra are the editor's extra robots.txt lines.
	robotsExtra string
}

func newDiscovery(settings map[string]any) discovery {
	on := func(key string, def bool) bool {
		v, ok := settings[key]
		if !ok || v == nil {
			return def
		}

		return Truthy(v)
	}
	d := discovery{indexing: on("seo.indexing_enabled", true)}
	d.markdown = d.indexing && on("seo.markdown.enabled", false)
	d.llms = d.indexing && on("seo.llms_txt.enabled", false)
	if on("seo.content_signals.enabled", false) {
		yes := func(key string, def bool) string {
			if on(key, def) {
				return "yes"
			}

			return "no"
		}
		d.signals = "search=" + yes("seo.content_signals.search", true) +
			", ai-input=" + yes("seo.content_signals.ai_input", true) +
			", ai-train=" + yes("seo.content_signals.ai_train", false)
	}
	d.robotsExtra = asString(settings["seo.robots_extra"])

	return d
}

// frontendSettings are the site.* and seo.* settings, JSON-decoded; media
// keys still hold ids.
func (c *CMS) frontendSettings(ctx context.Context) (map[string]any, error) {
	rows, err := c.store.settings(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, row := range rows {
		if !strings.HasPrefix(row.Key, "site.") && !strings.HasPrefix(row.Key, "seo.") {
			continue
		}
		if row.Value == nil {
			out[row.Key] = nil

			continue
		}
		var v any
		if err := json.Unmarshal([]byte(*row.Value), &v); err != nil {
			report(ctx, err, "decoding a setting", "cms.setting", row.Key)

			continue
		}
		out[row.Key] = v
	}

	return out, nil
}

// mediaSettings store a media id; the shared prop carries the URL instead.
var mediaSettings = []string{"site.logo", "site.favicon", "seo.default_og_image", "seo.identity.logo"}

// shared is the cms prop every site page gets. formPage is the page layout form
// blocks post to: the current page, else home.
func (c *CMS) shared(rc *ResolveContext, languages []LanguageRow, formPage *PageRow) (map[string]any, error) {
	frontend := []any{}
	for _, l := range languages {
		if l.IsFrontendActive {
			frontend = append(frontend, map[string]any{"locale": l.Locale, "name": l.Name, "is_default": l.IsDefault})
		}
	}
	settings, err := c.frontendSettings(rc)
	if err != nil {
		return nil, err
	}
	// site.name is a string in the page's locale, translated or not.
	if _, ok := settings["site.name"]; ok {
		settings["site.name"] = nullable(siteNameIn(settings, rc.Locales))
	}
	for _, key := range mediaSettings {
		if v, ok := settings[key]; ok {
			if url, ok := rc.MediaURL(v); ok {
				settings[key] = url
			} else {
				settings[key] = nil
			}
		}
	}
	for key, value := range c.contacts(rc) {
		settings[key] = value
	}
	groups, err := c.publicGroups(rc)
	if err != nil {
		return nil, err
	}
	for key, value := range groups {
		settings[key] = value
	}
	if formPage == nil {
		formPage = rc.systemPage("home")
	}
	layoutCtx := rc.forPage(formPage)
	systemPages, err := c.systemPageURLs(rc)
	if err != nil {
		return nil, err
	}
	shell, err := c.layoutForSite(layoutCtx, ShellKey)
	if err != nil {
		return nil, err
	}
	blockLists, err := c.layoutBlockLists(layoutCtx, ShellKey)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"cms": map[string]any{
			"settings":      settings,
			"locale":        rc.Locales.Locale,
			"defaultLocale": rc.Locales.Fallback,
			"languages":     frontend,
			"shell":         shell,
			"layout":        blockLists,
			"systemPages":   systemPages,
			"debug":         c.debug(),
			"strings": map[string]any{
				"previewBanner": lang.T(rc, rc.Locales.Locale, "pages.preview.banner"),
			},
		},
	}, nil
}

// systemPageURLs is cms.systemPages: the URL of each live system page that has
// one, in the locale; {} when none has one. Cached per locale until the content
// or the live set changes.
func (c *CMS) systemPageURLs(rc *ResolveContext) (any, error) {
	urls, err := rememberLive(rc, c.store.content, "system-pages:"+rc.Locale(), func(context.Context) (map[string]any, error) {
		return c.liveSystemPageURLs(rc)
	})
	if err != nil || urls == nil {
		return map[string]any{}, err
	}

	return urls, nil
}

func (c *CMS) liveSystemPageURLs(rc *ResolveContext) (map[string]any, error) {
	urls := map[string]any{}
	keys := make([]string, 0, len(c.systemPages))
	for _, p := range c.systemPages {
		if !p.NoURL {
			keys = append(keys, p.Key)
		}
	}
	rc.primeSystemPages(keys...)
	live := map[string]*PageRow{}
	var ids []int64
	for _, key := range keys {
		if page := rc.systemPage(key); page != nil && page.IsLive(rc.now) {
			live[key] = page
			ids = append(ids, page.ID)
		}
	}
	rc.primePaths(ids)
	for _, key := range keys {
		page, ok := live[key]
		if !ok {
			continue
		}
		if path, ok := rc.path(page.ID, rc.Locales.Locale); ok {
			urls[key] = c.urlPath(path, rc.Locales.Locale, rc.Locales.Fallback)
		}
	}

	return urls, nil
}

// recordMiss counts a 404 in the log after the response, unless the path is
// scanner noise or seo.not_found.enabled is off (a stored null reads as on).
func (c *CMS) recordMiss(r *web.Request, miss notFoundHit) {
	if isNotFoundNoise(miss.path, c.cfg.NotFoundIgnore) {
		return
	}
	r.Background(func(ctx context.Context) error {
		settings, err := c.frontendSettings(ctx)
		if err != nil {
			return err
		}
		if v := settings["seo.not_found.enabled"]; v != nil && !phpTruthy(v) {
			return nil
		}

		return c.store.recordNotFound(ctx, miss, now(ctx))
	})
}

// phpTruthy is PHP's (bool) cast of a decoded JSON value: false, 0, "",
// "0" and an empty list or object are false.
func phpTruthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v != "" && v != "0"
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	}

	return true
}

// isNotFoundNoise: an empty path, one longer than any route, or one holding
// an ignored fragment in any case.
func isNotFoundNoise(path string, ignore []string) bool {
	if path == "" || utf8.RuneCountInString(path) > 2048 {
		return true
	}
	path = strings.ToLower(path)
	for _, fragment := range ignore {
		if fragment != "" && strings.Contains(path, strings.ToLower(fragment)) {
			return true
		}
	}

	return false
}
