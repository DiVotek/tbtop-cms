package cms

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"github.com/DiVotek/tbtop-cms/go/cms/richtext"
)

// resolvedPage is a page resolved for one request: what both the HTML props
// and the markdown twin are built from.
type resolvedPage struct {
	// ctx is the page's context: the page and its type fields set.
	ctx    *ResolveContext
	blocks []resolvedBlock
	body   string
	trail  []any
	seo    map[string]any
}

func (c *CMS) resolvePage(rc *ResolveContext, page *PageRow, languages []LanguageRow) (*resolvedPage, error) {
	rc.paging.setRendered(page.ID)
	ctx := rc.forPage(page)
	if types := c.typesOf(page); len(types) > 0 {
		ctx.Fields = c.pageFields(ctx, types, page)
	}
	blocks, body := c.blocksAndBody(ctx, page)
	c.bindActions(blocks, rc.Locales.Locale, page.ID)
	trail, err := c.breadcrumbs(rc, page)
	if err != nil {
		return nil, err
	}
	seo, err := c.resolveSeo(rc, page, seoInput{languages: languages, blocks: blocks, trail: trail, fields: ctx.Fields})
	if err != nil {
		return nil, err
	}
	// An archive no live page picks is noindex.
	empty, err := c.isEmptyArchive(rc, page)
	if err != nil {
		return nil, err
	}
	if empty || rc.paging.noIndexed() {
		seo["noindex"] = true
	}
	if err := rc.paging.pagedSeo(seo); err != nil {
		return nil, err
	}

	return &resolvedPage{ctx: ctx, blocks: blocks, body: body, trail: trail, seo: seo}, nil
}

// blocksAndBody resolves the page's blocks and its body's HTML; a body with
// pictures resolves beside the blocks, so its media load in their wave.
func (c *CMS) blocksAndBody(ctx *ResolveContext, page *PageRow) ([]resolvedBlock, string) {
	value, ok := bodyValue(page, ctx.Locales)
	if !ok || len(richtext.MediaIDs(value)) == 0 {
		return ctx.resolveBlockList(c.renderedContent(page)), pageBody(ctx, page)
	}
	var blocks []resolvedBlock
	var body string
	ctx.parallel(2, func(rc *ResolveContext, i int) {
		if i == 0 {
			blocks = rc.resolveBlockList(c.renderedContent(page))
		} else {
			body = pageBody(rc, page)
		}
	})

	return blocks, body
}

// pageFields are page.fields: the base type's, then the subtype's. A field both
// declare is resolved by the subtype alone, and any key both return is the
// subtype's.
func (c *CMS) pageFields(rc *ResolveContext, types []*pageTypeEntry, page *PageRow) map[string]any {
	stored := page.Fields()
	out := map[string]any{}
	for i, t := range types {
		own := cloneMap(stored)
		for _, later := range types[i+1:] {
			for _, name := range fieldNamesOf(later.pageType.Fields(rc.S())) {
				delete(own, name)
			}
		}
		for k, v := range c.typeFields(rc, t, page, own) {
			out[k] = v
		}
	}

	return out
}

func (c *CMS) typeFields(rc *ResolveContext, t *pageTypeEntry, page *PageRow, stored map[string]any) map[string]any {
	nodes := t.pageType.Fields(rc.S())
	input := Input(rc.Locales.Flatten(stored, translatablePaths(nodes)))
	if t.fields != nil {
		out, err := t.fields.call(rc, input)
		if err == nil {
			var fields map[string]any
			fields, err = asFieldsMap(out)
			if err == nil {
				return fields
			}
		}
		report(rc, err, "resolving a page's fields", "cms.page.id", page.ID)

		return map[string]any{}
	}

	return resolveForm(rc, nodes, input)
}

// bindActions adds action and honeypotField (when one is set) to each form
// block's props.
func (c *CMS) bindActions(blocks []resolvedBlock, locale string, pageID int64) {
	honeypot := c.cfg.Forms.honeypot()
	for _, b := range blocks {
		entry := c.blocks[b.Kind]
		if entry == nil || entry.form == nil || b.Props == nil {
			continue
		}
		b.Props["action"] = c.formAction(locale, pageID, b.ID)
		if honeypot != "" {
			b.Props["honeypotField"] = honeypot
		}
	}
}

func (c *CMS) formAction(locale string, pageID int64, blockID string) string {
	return c.absolute("/_cms/forms/" + locale + "/" + formatNumber(float64(pageID)) + "/" + blockID)
}

// pageProps are the page's own props: page, render, seo, breadcrumbs, path, isPreview.
func (c *CMS) pageProps(rc *ResolveContext, page *PageRow, path string, languages []LanguageRow) (map[string]any, error) {
	resolved, err := c.resolvePage(rc, page, languages)
	if err != nil {
		return nil, err
	}
	var layout any
	if key := c.pageLayout(page); key != "" {
		if layout, err = c.layoutForSite(rc.forPage(page), key); err != nil {
			return nil, err
		}
	}
	var image any
	if page.Image != nil && *page.Image != "" {
		if url, ok := resolved.ctx.MediaURL(*page.Image); ok {
			image = url
		}
	}
	text := func(column string) any {
		if s, ok := pageText(page, column, rc.Locales); ok {
			return s
		}

		return nil
	}
	var subtype any
	if page.Subtype != nil {
		subtype = *page.Subtype
	}

	return map[string]any{
		"page": map[string]any{
			"id":      page.ID,
			"type":    page.Type,
			"subtype": subtype,
			"status":  page.Status,
			"name":    text("name"),
			"title":   text("title"),
			"heading": text("heading"),
			"summary": text("summary"),
			"body":    resolved.body,
			"image":   image,
			"fields":  orEmptyMap(resolved.ctx.Fields),
			"layout":  layout,
		},
		"render":      assembleSpec(resolved.blocks, c.cfg.RootKind),
		"seo":         resolved.seo,
		"breadcrumbs": resolved.trail,
		"path":        path,
		"isPreview":   false,
	}, nil
}

// pageBody is the body's HTML in the locale, else the default locale.
func pageBody(rc *ResolveContext, page *PageRow) string {
	if v, ok := bodyValue(page, rc.Locales); ok {
		return rc.RichtextHTML(v)
	}

	return ""
}

func bodyValue(page *PageRow, locales Locales) (any, bool) {
	m := page.Translations("body")
	for _, candidate := range []string{locales.Locale, locales.Fallback} {
		if v, ok := m[candidate]; ok && !IsBlank(v) {
			return v, true
		}
	}

	return nil, false
}

// pageText is a translatable column in the locale, else the default locale;
// false when blank.
func pageText(page *PageRow, column string, locales Locales) (string, bool) {
	return locales.text(page.Translations(column))
}

// notFound is the 404 answer: the live error_4xx system page, else a fallback
// with a stock heading.
func (c *CMS) notFound(rc *ResolveContext, req siteRequest, languages []LanguageRow) (*answer, error) {
	// home is the form page of the layout around the error page.
	rc.primeSystemPages("error_4xx", "home")
	page := rc.systemPage("error_4xx")
	if page != nil && !page.IsLive(rc.now) {
		page = nil
	}
	shared, err := c.shared(rc, languages, nil)
	if err != nil {
		return nil, err
	}
	var props map[string]any
	if page != nil {
		props, err = c.pageProps(rc, page, "", languages)
		if err != nil {
			return nil, err
		}
		asErrorPage(props)
	} else {
		props, err = c.fallbackProps(rc)
		if err != nil {
			return nil, err
		}
	}

	return &answer{kind: answerPage, component: c.cfg.Component, url: req.uri, shared: shared, props: props, status: 404}, nil
}

// fallbackProps: no error page to render, so the page shape with a heading
// and every SEO key empty.
func (c *CMS) fallbackProps(rc *ResolveContext) (map[string]any, error) {
	settings, err := c.frontendSettings(rc)
	if err != nil {
		return nil, err
	}
	heading := lang.T(rc, rc.Locales.Locale, "errors.4xx.heading")
	card := "summary"
	if asString(settings["seo.twitter_card"]) == "summary_large_image" {
		card = "summary_large_image"
	}

	return map[string]any{
		"page": map[string]any{
			"id": nil, "type": "page", "subtype": nil, "status": nil, "name": nil, "title": nil,
			"heading": heading, "summary": nil, "body": "", "image": nil, "fields": map[string]any{},
		},
		"render": assembleSpec(nil, c.cfg.RootKind),
		"seo": map[string]any{
			"title": heading, "description": "", "canonical": nil,
			"ogImage": nil, "ogImageAlt": nil, "ogImageType": nil, "ogImageWidth": nil, "ogImageHeight": nil,
			"ogTitle": "", "ogDescription": "", "noindex": true, "siteName": siteNameIn(settings, rc.Locales),
			"ogType": "website", "ogUrl": nil, "ogLocale": nil, "ogLocaleAlternates": []any{},
			"articlePublishedTime": nil, "articleModifiedTime": nil, "articleAuthor": nil,
			"twitterCard": card, "alternates": []any{}, "xDefault": nil, "ownTitle": "", "ownDescription": "",
			"favicon": nil, "verificationGoogle": nil, "verificationBing": nil, "jsonLd": []any{},
		},
		"breadcrumbs": []any{},
		"path":        nil,
		"isPreview":   false,
	}, nil
}

// asErrorPage: an error page has no URL of its own and is not a node of the site.
func asErrorPage(props map[string]any) {
	if page := asMap(props["page"]); page != nil {
		delete(page, "layout")
	}
	if seo := asMap(props["seo"]); seo != nil {
		seo["canonical"] = nil
		seo["ogUrl"] = nil
		seo["noindex"] = true
		seo["jsonLd"] = []any{}
	}
	props["breadcrumbs"] = []any{}
	props["path"] = nil
}

const maxRedirectHops = 10

// redirect is the redirect for a path no page answers; nil for no match or a
// loop.
func (c *CMS) redirect(ctx context.Context, path, query string, locales Locales, languages []LanguageRow, at time.Time) (*answer, error) {
	row, err := c.matchRedirect(ctx, redirectPath(path), locales.Locale)
	if err != nil || row == nil {
		return nil, err
	}

	return c.followRedirects(ctx, &redirectHop{*row, query}, locales, languages, at)
}

// redirectByQuery is the redirect whose from names parameters the address has.
// Asked before anything rewrites the address: /index.php?route=… is an old
// shop's page, not a spelling of the home page.
func (c *CMS) redirectByQuery(ctx context.Context, uri string, languages []LanguageRow, at time.Time) (*answer, error) {
	_, query, _ := strings.Cut(uri, "?")
	if query == "" {
		return nil, nil
	}
	def := defaultLocale(languages)
	locale, path := splitLocale(uri, languages, def)
	hop, err := c.queryRedirect(ctx, redirectPath(path), query, answersIn(locale))
	if err != nil || hop == nil {
		return nil, err
	}

	return c.followRedirects(ctx, hop, Locales{Locale: locale, Fallback: def}, languages, at)
}

// followRedirects is the answer of first and the chain after it, in one hop
// for the visitor. The parameters a redirect names stay behind, the rest of the
// query goes on; a target with its own query keeps that.
func (c *CMS) followRedirects(ctx context.Context, first *redirectHop, locales Locales, languages []LanguageRow, at time.Time) (*answer, error) {
	locale, current := locales.Locale, first
	seen := map[int64]bool{}
	for range maxRedirectHops {
		if seen[current.row.ID] {
			return nil, nil
		}
		seen[current.row.ID] = true
		found := func(target string) (*answer, error) {
			return &answer{kind: answerRedirect, location: asciiURL(withQuery(target, current.rest)), status: first.row.StatusCode}, nil
		}
		if isExternal(current.row.ToPath) {
			return found(current.row.ToPath)
		}
		to, query, fragment := cutURL(redirectPath(current.row.ToPath))
		if prefix, rest := localePrefix(to, languages); prefix != "" {
			locale, to = prefix, rest
		}
		target := c.absolute(c.urlPath(to, locale, locales.Fallback))
		if query != "" {
			current.rest = query
		}
		next, err := c.nextRedirect(ctx, to, current.rest, locale, at)
		if err != nil {
			return nil, err
		}
		if next == nil {
			return found(target + fragment)
		}
		current = next
	}

	return nil, nil
}

// nextRedirect is the redirect a visitor sent to path?query would get there.
func (c *CMS) nextRedirect(ctx context.Context, path, query, locale string, at time.Time) (*redirectHop, error) {
	if hop, err := c.queryRedirect(ctx, path, query, answersIn(locale)); hop != nil || err != nil {
		return hop, err
	}
	row, err := c.matchRedirect(ctx, path, locale)
	if err != nil || row == nil {
		return nil, err
	}
	// A page that went live by its date keeps the row it covers.
	if page, err := c.sitePage(ctx, locale, path, at, false); err != nil || page != nil {
		return nil, err
	}

	return &redirectHop{*row, query}, nil
}

// matchRedirect: the locale's own row wins over an any-locale one; both
// are read in one query.
func (c *CMS) matchRedirect(ctx context.Context, from, locale string) (*RedirectRow, error) {
	rows, err := c.store.redirects(ctx, from, locale)
	if err != nil {
		return nil, err
	}
	var anyLocale *RedirectRow
	for i := range rows {
		if rows[i].Locale == nil {
			anyLocale = &rows[i]
		} else if *rows[i].Locale == locale {
			return &rows[i], nil
		}
	}

	return anyLocale, nil
}

// isExternal: browsers fold \ into /, so \\evil.example is as external as //evil.example.
func isExternal(target string) bool {
	target = strings.ReplaceAll(target, `\`, "/")

	return strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "//")
}

// normalizePath: paths are stored without leading or trailing slashes; the
// home page is "". Backslashes go too: a stored \evil.example would answer
// with an external Location.
func normalizePath(path string) string { return strings.Trim(path, `/\`) }

// withQuery carries the request's query over, before any fragment; a target
// with its own query keeps it.
func withQuery(url, query string) string {
	if query == "" || strings.Contains(url, "?") {
		return url
	}
	if base, fragment, ok := strings.Cut(url, "#"); ok {
		return base + "?" + query + "#" + fragment
	}

	return url + "?" + query
}

// breadcrumbs are the page's trail: home, live ancestors, the page.
func (c *CMS) breadcrumbs(rc *ResolveContext, page *PageRow) ([]any, error) {
	homeID, hasHome, err := c.store.systemPageID(rc, "home")
	if err != nil {
		return nil, err
	}
	// The parent and home are read in one wave.
	var first []int64
	if page.ParentID != nil {
		first = append(first, *page.ParentID)
	}
	if hasHome && homeID != page.ID {
		first = append(first, homeID)
	}
	rc.prime(first)
	var chain []*PageRow
	seen := map[int64]bool{page.ID: true}
	parent, err := c.crumbParent(rc, page)
	if err != nil {
		return nil, err
	}
	for parent != nil && !seen[*parent] {
		seen[*parent] = true
		p := rc.anyPage(*parent)
		if p == nil {
			break
		}
		if parent, err = c.crumbParent(rc, p); err != nil {
			return nil, err
		}
		if p.IsLive(rc.now) {
			chain = append([]*PageRow{p}, chain...)
		}
	}
	var home *PageRow
	if hasHome && homeID != page.ID {
		home = rc.anyPage(homeID)
	}
	if home != nil && home.IsLive(rc.now) && home.ID != page.ID &&
		!slices.ContainsFunc(chain, func(p *PageRow) bool { return p.ID == home.ID }) {
		chain = append([]*PageRow{home}, chain...)
	}
	chain = append(chain, page)
	if len(chain) < 2 {
		return []any{}, nil
	}
	ids := make([]int64, len(chain))
	for i, p := range chain {
		ids[i] = p.ID
	}
	rc.primePaths(ids)
	out := []any{}
	for _, p := range chain {
		path, _ := rc.path(p.ID, rc.Locales.Locale)
		out = append(out, map[string]any{
			"label": crumbLabel(p, rc.Locales),
			"path":  path,
			"url":   c.urlPath(path, rc.Locales.Locale, rc.Locales.Fallback),
		})
	}

	return out, nil
}

// crumbParent is the page the trail goes up to from page: the one its type
// names (BreadcrumbParented), else its parent; nil at the top.
func (c *CMS) crumbParent(rc *ResolveContext, page *PageRow) (*int64, error) {
	var named BreadcrumbParented
	for _, t := range c.typesOf(page) {
		if b, ok := t.pageType.(BreadcrumbParented); ok {
			named = b
		}
	}
	if named != nil {
		id, ok, err := named.BreadcrumbParent(rc, page)
		if err != nil || ok {
			return &id, err
		}
	}

	return page.ParentID, nil
}

// crumbLabel is the page's name, else its title, in the locale and then the
// default locale.
func crumbLabel(page *PageRow, locales Locales) string {
	for _, candidate := range []string{locales.Locale, locales.Fallback} {
		for _, column := range []string{"name", "title"} {
			if s, ok := page.Translations(column)[candidate].(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}

	return ""
}

// asFieldsMap is a ResolveFields result as page.fields: a map as is, a
// struct as encoding/json writes it; nil is empty.
func asFieldsMap(out any) (map[string]any, error) {
	if m, ok := out.(map[string]any); ok || out == nil {
		if m == nil {
			m = map[string]any{}
		}

		return m, nil
	}
	if v := reflect.ValueOf(out); v.Kind() == reflect.Pointer && v.IsNil() {
		return map[string]any{}, nil
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{}

	return fields, json.Unmarshal(raw, &fields)
}

// PageText is a translatable text column of the page being rendered (name,
// title, heading or summary) in the locale, else the default locale; false when
// neither is filled or there is no page (a layout).
func (rc *ResolveContext) PageText(column string) (string, bool) {
	if rc.Page == nil {
		return "", false
	}

	return pageText(rc.Page, column, rc.Locales)
}

// PageBodyHTML is the Body of the page being rendered as HTML, with the same
// locale fallback; "" when empty or there is no page.
func (rc *ResolveContext) PageBodyHTML() string {
	if rc.Page == nil {
		return ""
	}

	return pageBody(rc, rc.Page)
}

// BodyHTMLOf is the Body of another page as HTML in the request's locale,
// with the same fallback; "" when empty. A host shows one page's text on
// another that has none of its own (a product's on its variant's page).
func (rc *ResolveContext) BodyHTMLOf(page *PageRow) string {
	if page == nil {
		return ""
	}

	return pageBody(rc, page)
}
