package cms

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"github.com/DiVotek/tbtop-cms/go/cms/mdtext"
	"go.laravel.com/config"
)

const (
	plainText      = "text/plain; charset=utf-8"
	xmlContentType = "application/xml"
	maxPerChunk    = 50_000
)

// siteFile is the file at path (the request path as sent, locale prefix
// included): robots.txt, sitemap.xml and its chunks, llms.txt; nil for another
// path. The sitemap and llms.txt are cached until the content or the live set
// changes; the indexing switches are read outside the cache. The site route
// answers them before looking a page up.
func (c *CMS) siteFile(ctx context.Context, path string, locales Locales, languages []LanguageRow, disc discovery, at time.Time) (*answer, error) {
	path, _, _ = strings.Cut(path, "?")
	path = strings.Trim(path, "/")
	if path == "robots.txt" {
		if config.From(ctx).App.Env != config.Production {
			return textAnswer(plainText, robotsClosed), nil
		}

		return textAnswer(plainText, c.robotsTxt(disc)), nil
	}
	if !disc.indexing {
		return nil, nil
	}
	if file, err := c.indexNowKeyFile(ctx, path); file != nil || err != nil {
		return file, err
	}
	if disc.llms && llmsPath(path, locales) {
		body, err := rememberLive(ctx, c.store.content, "llms-txt:"+locales.Locale, func(ctx context.Context) (string, error) {
			return c.llmsTxt(ctx, locales, languages, disc, at)
		})
		if err != nil {
			return nil, err
		}

		// For agents, not search results: linked from every page, it would
		// otherwise get indexed.
		return textAnswer(plainText, body, [2]string{"X-Robots-Tag", "noindex"}), nil
	}
	if path == "sitemap.xml" {
		body, err := rememberLive(ctx, c.store.content, "sitemap-index", func(ctx context.Context) (string, error) {
			return c.sitemapIndex(ctx, at)
		})
		if err != nil {
			return nil, err
		}

		return textAnswer(xmlContentType, body), nil
	}
	if chunk, ok := sitemapChunkNumber(path); ok {
		body, err := rememberLive(ctx, c.store.content, "sitemap-chunk:"+strconv.Itoa(chunk), func(ctx context.Context) (string, error) {
			return c.sitemapChunk(ctx, chunk, locales, at)
		})
		if err != nil || body == "" {
			return nil, err
		}

		return textAnswer(xmlContentType, body), nil
	}

	return nil, nil
}

// llmsPath: /llms.txt for the default locale, /uk/llms.txt for another.
func llmsPath(path string, locales Locales) bool {
	if locales.Locale == locales.Fallback {
		return path == "llms.txt"
	}

	return path == locales.Locale+"/llms.txt"
}

// robotsOwned are directives the cms writes itself; a custom line claiming
// one is dropped.
var robotsOwned = []string{"user-agent", "allow", "disallow", "sitemap", "content-signal"}

// robotsClosed is robots.txt outside production (APP_ENV not production): a
// dev or staging copy of the site stays out of search whatever its settings.
const robotsClosed = "# APP_ENV is not production: the site is closed to crawlers.\nUser-agent: *\nDisallow: /\n"

// robotsTxt is robots.txt in production.
func (c *CMS) robotsTxt(disc discovery) string {
	lines := []string{"User-agent: *"}
	if disc.indexing {
		lines = append(lines, "Allow: /")
		for _, path := range c.robotsDisallow() {
			lines = append(lines, "Disallow: "+path)
		}
		if disc.signals != "" {
			lines = append(lines, "Content-Signal: "+disc.signals)
		}
	} else {
		lines = append(lines, "Disallow: /")
	}
	lines = append(lines, robotsCustomLines(disc.robotsExtra)...)
	if disc.indexing {
		lines = append(lines, "", "Sitemap: "+c.absolute("/sitemap.xml"))
	}

	return strings.Join(append(lines, ""), "\n")
}

// robotsDisallow are the admin path, /login and Config.SEO.RobotsDisallow,
// normalized to /path, deduplicated.
func (c *CMS) robotsDisallow() []string {
	var out []string
	for _, path := range append([]string{c.cfg.AdminPath, "login"}, c.cfg.SEO.RobotsDisallow...) {
		path = strings.Trim(strings.TrimSpace(path), "/")
		if path != "" && !slices.Contains(out, "/"+path) {
			out = append(out, "/"+path)
		}
	}

	return out
}

func robotsCustomLines(raw string) []string {
	var out []string
	for _, line := range strings.FieldsFunc(strings.TrimSpace(raw), func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimRight(line, " \t")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		directive, _, _ := strings.Cut(line, ":")
		if strings.HasPrefix(trimmed, "#") || !slices.Contains(robotsOwned, strings.ToLower(strings.TrimSpace(directive))) {
			out = append(out, line)
		}
	}

	return out
}

// sitemapChunkNumber: sitemap-7.xml → 7; numbered from 1, no leading zero.
func sitemapChunkNumber(path string) (int, bool) {
	digits, ok := strings.CutPrefix(path, "sitemap-")
	if !ok {
		return 0, false
	}
	digits, ok = strings.CutSuffix(digits, ".xml")
	if !ok || len(digits) == 0 || len(digits) > 9 || digits[0] == '0' {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n < 1 {
		return 0, false
	}

	return n, true
}

// sitemapPages are the pages the sitemap lists, and how many go in one
// chunk (the budget split across the frontend locales).
func (c *CMS) sitemapPages(ctx context.Context, at time.Time) ([]PageRow, int, error) {
	settings, err := c.frontendSettings(ctx)
	if err != nil {
		return nil, 0, err
	}
	budget := c.cfg.SEO.SitemapPerChunk
	if budget < 1 {
		budget = 1000
	}
	if n, ok := numeric(settings["seo.sitemap_per_chunk"]); ok && n >= 1 {
		budget = int(n)
	}
	budget = min(budget, maxPerChunk)
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, 0, err
	}
	frontend := 0
	for _, l := range languages {
		if l.IsFrontendActive {
			frontend++
		}
	}
	pages, err := c.store.indexablePages(ctx, at)
	if err != nil {
		return nil, 0, err
	}
	pages = slices.DeleteFunc(pages, func(p PageRow) bool { return p.isErrorPage() })
	if pages, err = c.withoutEmptyArchives(ctx, pages, at); err != nil {
		return nil, 0, err
	}

	return pages, max(budget/max(frontend, 1), 1), nil
}

func chunkCount(pages, perChunk int) int { return max((pages+perChunk-1)/perChunk, 1) }

func (c *CMS) sitemapIndex(ctx context.Context, at time.Time) (string, error) {
	pages, perChunk, err := c.sitemapPages(ctx, at)
	if err != nil {
		return "", err
	}
	languages, err := c.store.languages(ctx)
	if err != nil {
		return "", err
	}
	lists, err := c.store.listsChangedAt(ctx, pages, at)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\"?>\n<sitemapindex xmlns=\"http://www.sitemaps.org/schemas/sitemap/0.9\">")
	for n := 1; n <= chunkCount(len(pages), perChunk); n++ {
		fmt.Fprintf(&b, "<sitemap><loc>%s</loc>", xmlEscape(c.absolute(fmt.Sprintf("/sitemap-%d.xml", n))))
		// The chunk changed when the last of its pages did.
		var changed *time.Time
		for i := (n - 1) * perChunk; i < min(n*perChunk, len(pages)); i++ {
			for _, l := range languages {
				if l.IsFrontendActive {
					changed = latest(changed, latest(pages[i].modifiedAt(l.Locale, at), lists[pages[i].ID]))
				}
			}
		}
		if changed != nil {
			fmt.Fprintf(&b, "<lastmod>%s</lastmod>", atomString(*changed))
		}
		b.WriteString("</sitemap>")
	}
	b.WriteString("</sitemapindex>\n")

	return b.String(), nil
}

type sitemapEntry struct {
	loc, priority string
	lastmod       any
	alternates    []alternate
	image         string
}

// sitemapChunk is sitemap-N.xml; "" past the last chunk.
func (c *CMS) sitemapChunk(ctx context.Context, chunk int, locales Locales, at time.Time) (string, error) {
	pages, perChunk, err := c.sitemapPages(ctx, at)
	if err != nil || chunk > chunkCount(len(pages), perChunk) {
		return "", err
	}
	from := (chunk - 1) * perChunk
	pages = pages[from:min(from+perChunk, len(pages))]
	entries, err := c.sitemapEntries(ctx, pages, locales, at)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\"?>\n<urlset xmlns=\"http://www.sitemaps.org/schemas/sitemap/0.9\" " +
		"xmlns:xhtml=\"http://www.w3.org/1999/xhtml\" " +
		"xmlns:image=\"http://www.google.com/schemas/sitemap-image/1.1\">")
	for _, e := range entries {
		b.WriteString(urlXML(e, locales.Fallback))
	}
	b.WriteString("</urlset>\n")

	return b.String(), nil
}

func (c *CMS) sitemapEntries(ctx context.Context, pages []PageRow, locales Locales, at time.Time) ([]sitemapEntry, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(pages))
	for i, p := range pages {
		ids[i] = p.ID
	}
	type localePaths struct {
		locale string
		paths  map[int64]string
	}
	var all []localePaths
	for _, l := range languages {
		if !l.IsFrontendActive {
			continue
		}
		paths, err := c.store.paths(ctx, l.Locale, ids)
		if err != nil {
			return nil, err
		}
		all = append(all, localePaths{l.Locale, paths})
	}
	lists, err := c.store.listsChangedAt(ctx, pages, at)
	if err != nil {
		return nil, err
	}
	rc := c.newResolveContext(ctx, locales, at)
	var entries []sitemapEntry
	for i := range pages {
		page := &pages[i]
		var alternates []alternate
		var ownPaths []string
		defaultPath, hasPath := "", false
		for _, lp := range all {
			path, ok := lp.paths[page.ID]
			if !ok {
				continue
			}
			alternates = append(alternates, alternate{lp.locale, c.absolute(c.urlPath(path, lp.locale, locales.Fallback))})
			ownPaths = append(ownPaths, path)
			if lp.locale == locales.Fallback {
				defaultPath, hasPath = path, true
			}
		}
		if !hasPath && len(ownPaths) > 0 {
			defaultPath, hasPath = ownPaths[0], true
		}
		image := ""
		if ref := ownImageReference(page); ref != "" {
			if url, ok := rc.MediaURL(ref); ok {
				image = c.absoluteMediaURL(url)
			}
		}
		priority := sitemapPriority(defaultPath, hasPath)
		for _, a := range alternates {
			entries = append(entries, sitemapEntry{loc: a.url, lastmod: atom(latest(page.modifiedAt(a.locale, at), lists[page.ID])), priority: priority, alternates: alternates, image: image})
		}
	}

	return entries, nil
}

// ownImageReference is the page's seo.og_image override, else its image.
func ownImageReference(page *PageRow) string {
	if over, ok := page.Seo()["og_image"].(string); ok && over != "" {
		return over
	}
	if page.Image != nil {
		return *page.Image
	}

	return ""
}

// sitemapPriority: home 1.0, then 0.2 less per level from 0.8, at least 0.3.
func sitemapPriority(path string, hasPath bool) string {
	priority := 1.0
	path = strings.Trim(path, "/")
	if !hasPath || path != "" {
		depth := float64(strings.Count(path, "/"))
		priority = max(0.8-depth*0.2, 0.3)
	}

	return strconv.FormatFloat(priority, 'f', 1, 64)
}

func urlXML(e sitemapEntry, def string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<url><loc>%s</loc>", xmlEscape(e.loc))
	if e.lastmod != nil {
		fmt.Fprintf(&b, "<lastmod>%s</lastmod>", e.lastmod)
	}
	fmt.Fprintf(&b, "<priority>%s</priority>", e.priority)
	links := slices.Clone(e.alternates)
	for _, a := range e.alternates {
		if a.locale == def {
			links = append(links, alternate{"x-default", a.url})

			break
		}
	}
	for _, a := range links {
		fmt.Fprintf(&b, "<xhtml:link rel=\"alternate\" hreflang=\"%s\" href=\"%s\"/>", xmlEscape(a.locale), xmlEscape(a.url))
	}
	if e.image != "" {
		fmt.Fprintf(&b, "<image:image><image:loc>%s</image:loc></image:image>", xmlEscape(e.image))
	}
	b.WriteString("</url>")

	return b.String()
}

func xmlEscape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(text)
}

// llmsListed are the live, indexable pages with a path in the locale (error
// pages left out), with those paths.
type llmsListed struct {
	pages []PageRow
	paths map[int64]string
}

// llmsTxt is llms.txt in the locale.
func (c *CMS) llmsTxt(ctx context.Context, locales Locales, languages []LanguageRow, disc discovery, at time.Time) (string, error) {
	settings, err := c.frontendSettings(ctx)
	if err != nil {
		return "", err
	}
	localizedSetting := func(key string) string {
		return localizedWithFallback(settings[key], locales.Locale, locales.Fallback)
	}
	rc := c.newResolveContext(ctx, locales, at)
	blocks := []string{"# " + c.siteName(settings, locales)}
	if summary := mdtext.Inline(orString(localizedSetting("seo.llms_txt.summary"), localizedSetting("seo.default_description"))); summary != "" {
		blocks = append(blocks, "> "+summary)
	}
	if intro := mdtext.Block(localizedSetting("seo.llms_txt.intro")); intro != "" {
		blocks = append(blocks, intro)
	}
	if contacts := c.contactLines(rc); len(contacts) > 0 {
		blocks = append(blocks, strings.Join(contacts, "\n"))
	}

	limit := perType(settings)
	var chosen []string
	for _, t := range orderedValues(settings["seo.llms_txt.types"]) {
		if s, ok := t.(string); ok {
			chosen = append(chosen, s)
		}
	}
	pages, err := c.store.indexablePages(ctx, at)
	if err != nil {
		return "", err
	}
	ids := make([]int64, len(pages))
	for i, p := range pages {
		ids[i] = p.ID
	}
	paths, err := c.store.paths(ctx, locales.Locale, ids)
	if err != nil {
		return "", err
	}
	listed := llmsListed{paths: paths}
	for _, p := range pages {
		if _, ok := paths[p.ID]; ok && !p.isErrorPage() {
			listed.pages = append(listed.pages, p)
		}
	}

	type section struct {
		title string
		links []LlmsLink
	}
	var sections []section
	for _, key := range c.typeOrder {
		if len(chosen) > 0 && !slices.Contains(chosen, key) {
			continue
		}
		title := c.llmsTypeTitle(ctx, key, locales.Locale)
		if key == "article" {
			articleSections, err := c.articleSections(ctx, listed, title, locales, disc, limit)
			if err != nil {
				return "", err
			}
			for _, s := range articleSections {
				sections = append(sections, section{s.title, s.links})
			}

			continue
		}
		var typed []*PageRow
		for i := range listed.pages {
			if listed.pages[i].Type == key {
				typed = append(typed, &listed.pages[i])
			}
		}
		sortByTree(typed, listed.paths)
		if links := c.llmsLinks(typed, listed, locales, disc, limit); len(links) > 0 {
			sections = append(sections, section{title, links})
		}
	}
	for _, host := range c.cfg.SEO.LlmsSections {
		if links := host.Links(ctx, locales.Locale); len(links) > 0 {
			sections = append(sections, section{host.Title(locales.Locale), links})
		}
	}
	optional := []LlmsLink{{
		Name:  lang.T(ctx, locales.Locale, "llms.optional.sitemap"),
		URL:   c.absolute("/sitemap.xml"),
		Notes: lang.T(ctx, locales.Locale, "llms.optional.sitemap_notes"),
	}}
	for _, l := range languages {
		if l.IsFrontendActive && l.Locale != locales.Locale {
			optional = append(optional, LlmsLink{
				Name:  l.Name,
				URL:   c.absolute(c.urlPath("llms.txt", l.Locale, locales.Fallback)),
				Notes: lang.T(ctx, locales.Locale, "llms.optional.language_notes"),
			})
		}
	}
	sections = append(sections, section{"Optional", optional})
	for _, s := range sections {
		blocks = append(blocks, llmsSection(s.title, s.links, c.baseURL()))
	}

	return strings.Join(blocks, "\n\n") + "\n", nil
}

type llmsSectionLinks struct {
	title string
	links []LlmsLink
}

// articleSections: one section per category holding articles (newest
// first), then the rest under the generic title. The category only names
// the section: its articles list even while it is a draft or noindex.
func (c *CMS) articleSections(ctx context.Context, listed llmsListed, generic string, locales Locales, disc discovery, limit int) ([]llmsSectionLinks, error) {
	var articles []*PageRow
	var parentIDs []int64
	for i := range listed.pages {
		if a := &listed.pages[i]; a.Type == "article" {
			articles = append(articles, a)
			if a.ParentID != nil && !slices.Contains(parentIDs, *a.ParentID) {
				parentIDs = append(parentIDs, *a.ParentID)
			}
		}
	}
	parents, err := c.store.pages(ctx, parentIDs)
	if err != nil {
		return nil, err
	}
	categoryPaths, err := c.store.paths(ctx, locales.Locale, parentIDs)
	if err != nil {
		return nil, err
	}
	var categories []*PageRow
	for i := range parents {
		if parents[i].Type == "category" {
			categories = append(categories, &parents[i])
		}
	}
	parentOf := func(a *PageRow, id int64) bool { return a.ParentID != nil && *a.ParentID == id }
	sortByTree(categories, categoryPaths)
	var out []llmsSectionLinks
	for _, category := range categories {
		var children []*PageRow
		for _, a := range articles {
			if parentOf(a, category.ID) {
				children = append(children, a)
			}
		}
		newest(children)
		if links := c.llmsLinks(children, listed, locales, disc, limit); len(links) > 0 {
			out = append(out, llmsSectionLinks{orString(firstText(category, []string{"name"}, locales), generic), links})
		}
	}
	var rest []*PageRow
	for _, a := range articles {
		if !slices.ContainsFunc(categories, func(cat *PageRow) bool { return parentOf(a, cat.ID) }) {
			rest = append(rest, a)
		}
	}
	newest(rest)
	if links := c.llmsLinks(rest, listed, locales, disc, limit); len(links) > 0 {
		out = append(out, llmsSectionLinks{generic, links})
	}

	return out, nil
}

func (c *CMS) llmsLinks(pages []*PageRow, listed llmsListed, locales Locales, disc discovery, limit int) []LlmsLink {
	var links []LlmsLink
	for _, page := range pages {
		if len(links) >= limit {
			break
		}
		path, ok := listed.paths[page.ID]
		if !ok {
			continue
		}
		url := c.absolute(c.urlPath(path, locales.Locale, locales.Fallback))
		if disc.markdown {
			url = c.markdownURL(path, locales.Locale, locales.Fallback)
		}
		links = append(links, LlmsLink{
			Name:  firstText(page, []string{"heading", "name"}, locales),
			URL:   url,
			Notes: ownSeoDescription(page, locales),
		})
	}

	return links
}

// llmsTypeTitle is the stock section title, else the type's label.
func (c *CMS) llmsTypeTitle(ctx context.Context, key, locale string) string {
	if lang.Has(ctx, locale, "llms.sections."+key) {
		return lang.T(ctx, locale, "llms.sections."+key)
	}
	if t, ok := c.pageTypes[key]; ok {
		return hostLabel(ctx, locale, t.label())
	}

	return key
}

// newest sorts by published_at, then id, newest first.
func newest(pages []*PageRow) {
	slices.SortStableFunc(pages, func(a, b *PageRow) int {
		if c := compareTimes(b.PublishedAt, a.PublishedAt); c != 0 {
			return c
		}

		return cmp.Compare(b.ID, a.ID)
	})
}

// sortByTree: home first, then by depth, sort order and id; pages without a
// path last.
func sortByTree(pages []*PageRow, paths map[int64]string) {
	key := func(p *PageRow) (int, int) {
		path, ok := paths[p.ID]
		path = strings.Trim(path, "/")
		switch {
		case !ok:
			return 2, 0
		case path == "":
			return 0, 0
		}

		return 1, strings.Count(path, "/")
	}
	slices.SortStableFunc(pages, func(a, b *PageRow) int {
		ga, da := key(a)
		gb, db := key(b)

		return cmp.Or(cmp.Compare(ga, gb), cmp.Compare(da, db), cmp.Compare(a.SortOrder, b.SortOrder), cmp.Compare(a.ID, b.ID))
	})
}

func llmsSection(title string, links []LlmsLink, base string) string {
	lines := []string{"## " + mdtext.Inline(title)}
	for _, link := range links {
		notes := mdtext.Inline(link.Notes)
		if notes != "" {
			notes = ": " + notes
		}
		lines = append(lines, "- ["+mdtext.LinkText(link.Name)+"]("+mdtext.URL(mdtext.Absolute(link.URL, base))+")"+notes)
	}

	return strings.Join(lines, "\n")
}
