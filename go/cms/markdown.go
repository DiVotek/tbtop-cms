package cms

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"github.com/DiVotek/tbtop-cms/go/cms/mdtext"
	"github.com/DiVotek/tbtop-cms/go/cms/richtext"
)

// MarkdownContentType is the content type of a markdown twin.
const MarkdownContentType = "text/markdown; charset=utf-8"

const (
	defaultPerType = 50
	maxPerType     = 500
)

// MarkdownContext is what a block's or page type's Markdown gets: the page, its
// locale and canonical URL, and helpers that escape stored text.
type MarkdownContext struct {
	Page    *PageRow
	Locales Locales
	// URL is the page's canonical URL.
	URL string
	// Fields are the page's resolved type fields.
	Fields map[string]any
	// PerType is the llms.txt per-type limit, which also caps child lists.
	PerType int
	// Source is the page's source object ([SourceBacked]); nil off one.
	Source any

	rc *ResolveContext
	// markdownLinks: page links point at markdown twins.
	markdownLinks bool
}

// Locale is the locale the page is rendered in.
func (mc *MarkdownContext) Locale() string { return mc.Locales.Locale }

// Context is the request the page renders in, whose application holds the
// translations; nil outside one.
func (mc *MarkdownContext) Context() context.Context {
	if mc.rc == nil {
		return nil
	}

	return mc.rc
}

// Field is one of the page's resolved type fields; nil when it has none.
func (mc *MarkdownContext) Field(name string) any { return mc.Fields[name] }

// Text is plain text as escaped paragraphs.
func (mc *MarkdownContext) Text(text string) string { return mdtext.Text(text) }

// Escape escapes markdown syntax in inline text.
func (mc *MarkdownContext) Escape(text string) string { return mdtext.Escape(text) }

// Heading is "## text"; level 2 is a block's own heading (the page heading
// is the only H1).
func (mc *MarkdownContext) Heading(text string, level int) string { return mdtext.Heading(level, text) }

// Link is [label](url), a relative url made absolute against the site; an
// unsafe URL leaves the label only.
func (mc *MarkdownContext) Link(label, url string) string {
	if !richtext.SafeURL(url) {
		return mdtext.Link(label, url, richtext.SafeURL)
	}

	return mdtext.Link(label, mdtext.Absolute(url, mc.base()), richtext.SafeURL)
}

// base is the site URL links are made absolute against.
func (mc *MarkdownContext) base() string {
	if mc.rc == nil || mc.rc.site == nil {
		return ""
	}

	return mc.rc.site.baseURL()
}

// List is a bullet list of already rendered items.
func (mc *MarkdownContext) List(items []string) string { return mdtext.List(items) }

// Richtext is a stored richtext value (a document or HTML) as markdown, its
// relative links made absolute against the site.
func (mc *MarkdownContext) Richtext(value any) string {
	if mc.rc == nil {
		return richtext.ToMarkdownAt(value, mc.base())
	}

	return richtext.ToMarkdownWith(value, mc.base(), mc.rc.richtextImages(value))
}

// Children are the page's live, indexable children with a path in the
// locale, by sort order, then newest first, at most limit.
func (mc *MarkdownContext) Children(limit int) []PageRow {
	children, err := mc.rc.site.store.children(mc.rc, mc.Page.ID)
	if err != nil {
		report(mc.rc, err, "reading a page's children", "cms.page.id", mc.Page.ID)

		return nil
	}
	listed := children[:0]
	ids := []int64{}
	for _, p := range children {
		if p.IsLive(mc.rc.now) && p.IsIndexable && !p.isErrorPage() {
			listed = append(listed, p)
			ids = append(ids, p.ID)
		}
	}
	mc.rc.prime(ids)
	listed = slices.DeleteFunc(listed, func(p PageRow) bool {
		_, ok := mc.rc.path(p.ID, mc.Locale())

		return !ok
	})
	slices.SortStableFunc(listed, func(a, b PageRow) int {
		if c := cmp.Compare(a.SortOrder, b.SortOrder); c != 0 {
			return c
		}
		if c := compareTimes(b.PublishedAt, a.PublishedAt); c != 0 {
			return c
		}

		return cmp.Compare(b.ID, a.ID)
	})
	if len(listed) > limit {
		listed = listed[:limit]
	}

	return listed
}

// PageItem is "[label](url): description" for a page, pointing at its
// markdown twin when twins are on; false without a path in the locale.
func (mc *MarkdownContext) PageItem(page *PageRow) (string, bool) {
	path, ok := mc.rc.path(page.ID, mc.Locale())
	if !ok {
		return "", false
	}
	site := mc.rc.site
	href := site.absolute(site.urlPath(path, mc.Locale(), mc.Locales.Fallback))
	if mc.markdownLinks {
		href = site.markdownURL(path, mc.Locale(), mc.Locales.Fallback)
	}
	link := mc.Link(firstText(page, []string{"heading", "name"}, mc.Locales), href)
	if notes := mdtext.Inline(ownSeoDescription(page, mc.Locales)); notes != "" {
		return link + ": " + mdtext.Escape(notes), true
	}

	return link, true
}

// compareTimes orders nil first.
func compareTimes(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}

	return a.Compare(*b)
}

// markdownSuffixPath: about.md → about, index.md → the home path; false for
// another path.
func markdownSuffixPath(path string) (string, bool) {
	path = strings.Trim(path, "/")
	stem, ok := strings.CutSuffix(path, ".md")
	if !ok || stem == "" {
		return "", false
	}
	if stem == "index" {
		return "", true
	}

	return stem, true
}

// acceptsMarkdown: Accept prefers markdown. A browser's */* counts for HTML
// only; on equal quality the type listed first wins, as agents send
// "text/markdown, text/html". An Inertia visit never gets markdown.
func acceptsMarkdown(accept string, inertia bool) bool {
	if inertia {
		return false
	}
	mdIndex, mdQuality := -1, 0.0
	htmlIndex, htmlQuality := -1, 0.0
	for index, item := range strings.Split(accept, ",") {
		parts := strings.Split(item, ";")
		media := strings.ToLower(strings.TrimSpace(parts[0]))
		if media == "" {
			continue
		}
		quality := 1.0
		for _, p := range parts[1:] {
			if q, ok := strings.CutPrefix(strings.TrimSpace(p), "q="); ok {
				if f, err := strconv.ParseFloat(q, 64); err == nil {
					quality = f

					break
				}
			}
		}
		switch {
		case media == "text/markdown":
			if mdIndex < 0 {
				mdIndex, mdQuality = index, quality
			}
		case media == "text/html" || media == "text/*" || media == "*/*":
			if htmlIndex < 0 || quality > htmlQuality {
				htmlIndex, htmlQuality = index, quality
			}
		}
	}
	if mdIndex < 0 || mdQuality <= 0 {
		return false
	}
	if htmlIndex < 0 {
		return true
	}

	return mdQuality > htmlQuality || (mdQuality == htmlQuality && mdIndex < htmlIndex)
}

// perType is seo.llms_txt.per_type, clamped to 1..500; 50 when unset.
func perType(settings map[string]any) int {
	n, ok := intValue(settings["seo.llms_txt.per_type"])
	if !ok {
		if s, isString := settings["seo.llms_txt.per_type"].(string); isString {
			if parsed, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
				n, ok = parsed, true
			}
		}
	}
	if !ok || n < 1 {
		return defaultPerType
	}

	return int(min(n, maxPerType))
}

// markdownAnswer is the page as markdown for agents (its twin). twin is a
// request for the .md URL rather than the page's own URL with Accept:
// text/markdown.
func (c *CMS) markdownAnswer(rc *ResolveContext, page *PageRow, languages []LanguageRow, disc discovery, settings map[string]any, twin bool) (*answer, error) {
	resolved, err := c.resolvePage(rc, page, languages)
	if err != nil {
		return nil, err
	}
	seo := resolved.seo
	canonical := asString(seo["canonical"])
	mc := &MarkdownContext{
		Page:          page,
		Locales:       rc.Locales,
		URL:           canonical,
		Fields:        orEmptyMap(resolved.ctx.Fields),
		PerType:       perType(settings),
		Source:        rc.source,
		rc:            resolved.ctx,
		markdownLinks: disc.markdown,
	}

	heading, ok := pageText(page, "heading", rc.Locales)
	if !ok || strings.TrimSpace(heading) == "" {
		heading = asString(seo["ownTitle"])
	}
	summary, _ := pageText(page, "summary", rc.Locales)
	parts := []string{frontmatter(mc, seo)}
	code, err := c.siteText(resolved.ctx, page, resolved.body, nil)
	if err != nil {
		return nil, err
	}
	// The code's own title is the page's.
	if code == nil || !mdTitle.MatchString(code.Markdown) {
		parts = append(parts, mdtext.Heading(1, heading), mc.Text(summary))
	}
	if body, ok := bodyValue(page, rc.Locales); ok && code == nil {
		parts = append(parts, mc.Richtext(body))
	}
	for _, b := range resolved.blocks {
		if code == nil {
			parts = append(parts, c.blockMarkdown(b, mc))
		}
	}
	if code != nil {
		parts = append(parts, code.Markdown)
		seo["jsonLd"] = withSiteSchema(seo["jsonLd"], canonical, code.Schema)
	} else if m := c.pageMarkdown(page); m != nil {
		if md, ok := m.Markdown(mc); ok {
			parts = append(parts, strings.TrimSpace(md))
		}
	} else if allowed, _, _ := c.nesting(page.Type); len(allowed) > 0 {
		// A type that takes children lists them.
		if md, ok := ChildrenMarkdown(mc); ok {
			parts = append(parts, md)
		}
	}
	parts = append(parts, c.aboutMarkdown(mc, settings))
	if nodes, ok := seo["jsonLd"].([]any); ok && len(nodes) > 0 {
		parts = append(parts, mdtext.Fence(prettyJSON(nodes), "json"))
	}
	parts = slices.DeleteFunc(parts, func(p string) bool { return p == "" })
	body := strings.Join(parts, "\n\n") + "\n"

	headers := [][2]string{{"Link", "<" + canonical + ">; rel=\"canonical\""}, {"Vary", "Accept"}}
	// The .md URL stays out of search indexes: search engines take the
	// canonical only as a hint and index the twin beside the HTML page. The
	// page's own URL answering Accept: text/markdown does not carry it, so a
	// cache that drops Vary cannot hand a noindex to the HTML page.
	if twin || seo["noindex"] == true {
		headers = append(headers, [2]string{"X-Robots-Tag", "noindex"})
	}
	if disc.signals != "" {
		headers = append(headers, [2]string{"Content-Signal", disc.signals})
	}

	return textAnswer(MarkdownContentType, body, headers...), nil
}

// blockMarkdown is the block's own Markdown, else the text of its
// translatable fields in form order.
func (c *CMS) blockMarkdown(b resolvedBlock, mc *MarkdownContext) string {
	entry := c.blocks[b.Kind]
	if entry == nil {
		return ""
	}
	if m, ok := entry.block.(MarkdownBlock); ok {
		if md, ok := m.Markdown(b.Props, mc); ok {
			return strings.TrimSpace(md)
		}
	}
	nodes := entry.fields(mc.rc.S())
	paths := translatablePaths(nodes)
	order := allPaths(nodes)

	return strings.TrimSpace(markdownFallback(map[string]any(b.Props), paths, order, "", mc))
}

func markdownFallback(value any, paths, order []string, path string, mc *MarkdownContext) string {
	var parts []string
	add := func(part string) {
		if part != "" {
			parts = append(parts, part)
		}
	}
	switch v := value.(type) {
	case string:
		if !slices.Contains(paths, path) {
			return ""
		}
		if richtext.LooksLikeHTML(v) {
			return mc.Richtext(v)
		}

		return mc.Text(v)
	case []any:
		for _, item := range v {
			add(markdownFallback(item, paths, order, path, mc))
		}
	case map[string]any:
		for _, key := range keysInFormOrder(v, order, path) {
			child := key
			if path != "" {
				child = path + "." + key
			}
			add(markdownFallback(v[key], paths, order, child, mc))
		}
	default:
		return ""
	}

	return strings.Join(parts, "\n\n")
}

// keysInFormOrder are m's keys in the order the form declares them under
// prefix (Go maps have none), then the rest sorted.
func keysInFormOrder(m map[string]any, order []string, prefix string) []string {
	rank := func(key string) int {
		full := key
		if prefix != "" {
			full = prefix + "." + key
		}
		if i := slices.Index(order, full); i >= 0 {
			return i
		}

		return len(order)
	}
	keys := sortedKeys(m)
	slices.SortStableFunc(keys, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })

	return keys
}

func frontmatter(mc *MarkdownContext, seo map[string]any) string {
	lines := []string{"---"}
	for _, kv := range [][2]string{
		{"title", asString(seo["title"])},
		{"description", asString(seo["description"])},
		{"url", mc.URL},
		{"lang", mc.Locale()},
		{"image", asString(seo["ogImage"])},
	} {
		if kv[1] != "" {
			lines = append(lines, kv[0]+": "+jsonString(kv[1]))
		}
	}
	var alternates []string
	for _, raw := range orderedValues(seo["alternates"]) {
		row := asMap(raw)
		if row == nil || asString(row["locale"]) == mc.Locale() {
			continue
		}
		alternates = append(alternates, "  "+jsonString(asString(row["locale"]))+": "+jsonString(asString(row["url"])))
	}
	if len(alternates) > 0 {
		lines = append(lines, "alternates:")
		lines = append(lines, alternates...)
	}
	lines = append(lines, "---")

	return strings.Join(lines, "\n")
}

// aboutMarkdown is "## About {site}" with the llms.txt intro and the contact lines.
func (c *CMS) aboutMarkdown(mc *MarkdownContext, settings map[string]any) string {
	intro := mdtext.Block(llmsIntro(settings, mc.Locales))
	contacts := strings.Join(c.contactLines(mc.rc), "\n")
	var parts []string
	for _, p := range []string{intro, contacts} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	label := lang.With(mc.Context(), mc.Locale(), "llms.markdown.about", "site", c.siteName(settings, mc.Locales))

	return mc.Heading(label, 2) + "\n\n" + strings.Join(parts, "\n\n")
}

// llmsIntro is seo.llms_txt.intro in the locale, else the default locale.
func llmsIntro(settings map[string]any, locales Locales) string {
	return localizedWithFallback(settings["seo.llms_txt.intro"], locales.Locale, locales.Fallback)
}

// siteName is site.name in the locale as inline markdown, else the site's host.
func (c *CMS) siteName(settings map[string]any, locales Locales) string {
	if name := mdtext.Inline(siteNameIn(settings, locales)); name != "" {
		return name
	}
	if u, err := url.Parse(c.baseURL()); err == nil {
		return u.Hostname()
	}

	return ""
}
