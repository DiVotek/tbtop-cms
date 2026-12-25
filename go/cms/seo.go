package cms

import (
	"context"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"github.com/DiVotek/tbtop/packages/go/admin"
)

// seoInput is what the seo prop reads besides the page.
type seoInput struct {
	languages []LanguageRow
	blocks    []resolvedBlock
	// fields are the page's resolved page.fields; nil in the editor.
	fields map[string]any
	// trail is the page's breadcrumbs ([{label, path, url}]), the page last.
	trail []any
}

// atom is a time in RFC 3339 (ISO 8601) form, in UTC.
func atom(t *time.Time) any {
	if t == nil {
		return nil
	}

	return atomString(*t)
}

func atomString(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05+00:00") }

// resolveSeo is the page's seo prop: title and description (own values,
// templates), canonical and hreflang alternates, Open Graph, verification
// tokens and JSON-LD (WebSite, BreadcrumbList, the page's schema type, block
// nodes, the site identity).
func (c *CMS) resolveSeo(rc *ResolveContext, page *PageRow, in seoInput) (map[string]any, error) {
	settings, err := c.frontendSettings(rc)
	if err != nil {
		return nil, err
	}
	locales := rc.Locales
	siteName := siteNameIn(settings, locales)

	alternates := c.alternates(rc, page, in.languages)
	canonical, xDefault := canonicalOf(c, page, alternates, locales)

	ownTitle := ownSeoTitle(page, locales)
	ownDescription := c.pageSeoDescription(rc, page)
	ogTitle := orString(localized(page.Seo()["og_title"], locales.Locale), ownTitle)
	description := orString(ownDescription, localized(settings["seo.default_description"], locales.Locale))
	ogDescription := orString(localized(page.Seo()["og_description"], locales.Locale), description)

	parent := ""
	if n := len(in.trail); n >= 2 {
		parent = asString(asMap(in.trail[n-2])["label"])
	}
	templates := rc.seoTemplates(settings)

	identity := newSiteIdentity(c, rc, settings)
	image, hasImage := c.ogImage(rc, page, settings, ogText{title: ogTitle, description: ogDescription, url: canonical}, in.fields)
	sc := SchemaContext{
		URL:    canonical,
		Locale: locales.Locale,
		Page:   page,
		Name:   orString(firstText(page, []string{"heading", "name"}, locales), ogTitle),
		// og:description: the page's own, else its meta description.
		Description: ogDescription,
		Author:      identity.author(),
		Publisher:   identity.publisher(),
		Fields:      in.fields,
		Source:      rc.source,
		rc:          rc,
	}
	lists, err := c.store.listsChangedAt(rc, []PageRow{*page}, rc.now)
	if err != nil {
		return nil, err
	}
	if t := latest(page.modifiedAt(locales.Locale, rc.now), lists[page.ID]); t != nil {
		sc.Modified = atomString(*t)
	}
	if hasImage {
		sc.Image = image.URL
	}
	if page.IsLive(rc.now) && page.PublishedAt != nil {
		sc.Published = atomString(*page.PublishedAt)
	}
	for _, b := range in.blocks {
		sc.Blocks = append(sc.Blocks, PageBlock{Kind: b.Kind, Props: b.Props})
	}
	schema := c.pageSchema(page)
	og := openGraphOf(schema, sc)

	jsonLd := c.jsonLd(siteName, in, schema, sc, ogTitle, identity.node(locales))

	ogLocale := func(locale string) any { return ogLocaleOf(in.languages, locale) }
	list, ogAlternates := alternatesProps(alternates, in.languages, locales.Locale)
	twitterCard := twitterCardOf(settings, hasImage)
	favicon := faviconURL(rc, settings)

	seo := map[string]any{
		"title":                templates.title(page, ownTitle, parent),
		"description":          templates.description(page, description, parent),
		"canonical":            canonical,
		"ogImage":              nil,
		"ogImageAlt":           nil,
		"ogImageType":          nil,
		"ogImageWidth":         nil,
		"ogImageHeight":        nil,
		"ogTitle":              ogTitle,
		"ogDescription":        ogDescription,
		"noindex":              !page.IsIndexable || !newDiscovery(settings).indexing,
		"siteName":             siteName,
		"ogType":               og.Type,
		"ogUrl":                canonical,
		"ogLocale":             ogLocale(locales.Locale),
		"ogLocaleAlternates":   ogAlternates,
		"articlePublishedTime": nullable(og.PublishedTime),
		"articleModifiedTime":  nullable(og.ModifiedTime),
		"articleAuthor":        nullable(og.Author),
		"twitterCard":          twitterCard,
		"alternates":           list,
		"xDefault":             xDefault,
		"ownTitle":             ownTitle,
		"ownDescription":       ownDescription,
		"favicon":              favicon,
		"verificationGoogle":   verificationToken(settings["seo.verification.google"], "google-site-verification"),
		"verificationBing":     verificationToken(settings["seo.verification.bing"], "msvalidate.01"),
		"jsonLd":               jsonLd,
	}
	if hasImage {
		seo["ogImage"] = image.URL
		seo["ogImageAlt"] = image.alt
		seo["ogImageType"] = image.mime
		seo["ogImageWidth"] = image.width
		seo["ogImageHeight"] = image.height
	}

	return seo, nil
}

// jsonLd is the page's JSON-LD: WebSite, BreadcrumbList, the schema type's
// nodes, each SchemaBlock's node and the site identity's.
func (c *CMS) jsonLd(siteName string, in seoInput, schema SchemaType, sc SchemaContext, ogTitle string, identity *Object) []any {
	jsonLd := []any{}
	if siteName != "" {
		jsonLd = append(jsonLd, Obj("@context", "https://schema.org", "@type", "WebSite", "name", siteName, "url", c.baseURL()))
	}
	if list := c.breadcrumbList(in.trail, ogTitle, sc.URL); list != nil {
		jsonLd = append(jsonLd, list)
	}
	for _, node := range schema.Build(sc) {
		if o, isObj := node.(*Object); node != nil && (!isObj || o != nil) {
			jsonLd = append(jsonLd, node)
		}
	}
	for _, b := range in.blocks {
		entry := c.blocks[b.Kind]
		if entry == nil {
			continue
		}
		if s, ok := entry.block.(SchemaBlock); ok {
			if node := s.Schema(b.Props, sc); node != nil {
				jsonLd = append(jsonLd, node)
			}
		}
	}
	if identity != nil {
		jsonLd = append(jsonLd, identity)
	}

	return jsonLd
}

// ogLocaleOf is locale's og:locale from the languages table; nil without one.
func ogLocaleOf(languages []LanguageRow, locale string) any {
	for _, l := range languages {
		if l.Locale == locale && l.OgLocale != nil {
			return *l.OgLocale
		}
	}

	return nil
}

// alternatesProps is the alternates prop and the og:locale of every
// alternate but the current locale's.
func alternatesProps(alternates []alternate, languages []LanguageRow, current string) (list, ogAlternates []any) {
	ogAlternates, list = []any{}, []any{}
	for _, a := range alternates {
		list = append(list, map[string]any{"locale": a.locale, "url": a.url})
		if a.locale == current {
			continue
		}
		if l := ogLocaleOf(languages, a.locale); l != nil {
			ogAlternates = append(ogAlternates, l)
		}
	}

	return list, ogAlternates
}

// twitterCardOf is the seo.twitter_card setting, else summary_large_image
// with an image and summary without.
func twitterCardOf(settings map[string]any, hasImage bool) string {
	card := asString(settings["seo.twitter_card"])
	if card == "summary" || card == "summary_large_image" {
		return card
	}
	if hasImage {
		return "summary_large_image"
	}

	return "summary"
}

// faviconURL is the site.favicon media's URL; nil without one.
func faviconURL(rc *ResolveContext, settings map[string]any) any {
	if id, ok := settings["site.favicon"].(string); ok && id != "" {
		if url, ok := rc.MediaURL(id); ok {
			return url
		}
	}

	return nil
}

type alternate struct{ locale, url string }

// alternates is every frontend locale the page has a slug in, with its absolute URL.
func (c *CMS) alternates(rc *ResolveContext, page *PageRow, languages []LanguageRow) []alternate {
	out := []alternate{}
	for _, l := range languages {
		if !l.IsFrontendActive {
			continue
		}
		if path, ok := rc.path(page.ID, l.Locale); ok {
			out = append(out, alternate{l.Locale, c.absolute(c.urlPath(path, l.Locale, rc.Locales.Fallback))})
		}
	}

	return out
}

// breadcrumbList is the ancestors from the trail, then the page; nil for a trail of one.
func (c *CMS) breadcrumbList(trail []any, ogTitle, canonical string) *Object {
	type item struct{ name, url string }
	current := ogTitle
	var items []item
	for i, raw := range trail {
		crumb := asMap(raw)
		if i == len(trail)-1 {
			if label := asString(crumb["label"]); label != "" {
				current = label
			}

			continue
		}
		url := asString(crumb["url"])
		if url == "" {
			url = "/"
		}
		items = append(items, item{asString(crumb["label"]), c.absolute(url)})
	}
	items = append(items, item{current, canonical})
	if len(items) < 2 {
		return nil
	}
	list := make([]any, len(items))
	for i, it := range items {
		list[i] = Obj("@type", "ListItem", "position", i+1, "name", it.name, "item", it.url)
	}

	return Obj("@context", "https://schema.org", "@type", "BreadcrumbList", "itemListElement", list)
}

// collectionParts are a category's live, indexable children with a path in
// the locale (at most 100), as hasPart entries.
func (c *CMS) collectionParts(rc *ResolveContext, page *PageRow) []any {
	children, err := c.store.children(rc, page.ID)
	if err != nil {
		return nil
	}
	parts := []any{}
	count := 0
	for i := range children {
		child := &children[i]
		if !child.IsLive(rc.now) || !child.IsIndexable || child.DeletedAt != nil {
			continue
		}
		if count++; count > 100 {
			break
		}
		name := firstText(child, []string{"heading", "name"}, rc.Locales)
		path, ok := rc.path(child.ID, rc.Locales.Locale)
		if name == "" || !ok {
			continue
		}
		url := c.absolute(c.urlPath(path, rc.Locales.Locale, rc.Locales.Fallback))
		parts = append(parts, Obj("@type", "WebPage", "name", name, "url", url))
	}

	return parts
}

// localized is a plain string, or the locale's entry of a locale map; ""
// otherwise. No fallback.
func localized(raw any, locale string) string {
	switch v := raw.(type) {
	case string:
		return v
	case map[string]any:
		s, _ := v[locale].(string)

		return s
	}

	return ""
}

func localizedWithFallback(raw any, locale, def string) string {
	if v := localized(raw, locale); v != "" || def == "" || def == locale {
		return v
	}

	return localized(raw, def)
}

// validCanonicalOverride is seo.canonical in locale when it is an absolute
// http(s) URL with a host; a stored value of any other shape is no override.
func validCanonicalOverride(seo map[string]any, locale string) string {
	override := localized(seo["canonical"], locale)
	if override == "" {
		return ""
	}
	u, err := url.Parse(override)
	if err != nil || u.Host == "" {
		return ""
	}
	if scheme := strings.ToLower(u.Scheme); scheme != "http" && scheme != "https" {
		return ""
	}

	return override
}

func orString(s, fallback string) string {
	if s != "" {
		return s
	}

	return fallback
}

// firstText is the first non-blank text of columns, trying every column in
// the locale, then every column in the fallback.
func firstText(page *PageRow, columns []string, locales Locales) string {
	for _, locale := range []string{locales.Locale, locales.Fallback} {
		for _, column := range columns {
			if s, ok := page.Translations(column)[locale].(string); ok && !IsBlank(s) {
				return s
			}
		}
	}

	return ""
}

// ownSeoTitle is seo.title, else the title or name column.
func ownSeoTitle(page *PageRow, locales Locales) string {
	return orString(localized(page.Seo()["title"], locales.Locale), firstText(page, []string{"title", "name"}, locales))
}

// ownSeoDescription is seo.description, else the summary.
func ownSeoDescription(page *PageRow, locales Locales) string {
	return orString(localized(page.Seo()["description"], locales.Locale), firstText(page, []string{"summary"}, locales))
}

// pageSeoDescription is the page's own description, else the one its type
// writes.
func (c *CMS) pageSeoDescription(rc *ResolveContext, page *PageRow) string {
	if own := ownSeoDescription(page, rc.Locales); own != "" {
		return own
	}
	described := c.seoDescribed(page)
	if described == nil {
		return ""
	}
	text, err := described.SeoDescription(rc, page)
	if err != nil {
		report(rc, err, "describing a page for SEO", "cms.page.id", page.ID)

		return ""
	}
	if text == "" {
		// The report counted the page as described: say it was not.
		slog.WarnContext(rc, "page.seo_description_empty", "page", page.ID, "type", page.Type)
	}

	return text
}

// withTitleSuffix is base and the site suffix: none when base already holds
// the suffix's text (its separators trimmed) as a whole word, in any case;
// that text alone for an empty base.
func withTitleSuffix(base, suffix string) string {
	brand := strings.TrimFunc(suffix, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	switch {
	case brand == "":
		return base
	case base == "":
		return brand
	case containsWord(base, brand):
		return base
	}

	return base + " " + suffix
}

// containsWord: text holds word, in any case, with no letter or digit right
// before or after it.
func containsWord(text, word string) bool {
	text, word = strings.ToLower(text), strings.ToLower(word)
	wordRune := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for from := 0; from <= len(text)-len(word); {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(word)
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if (start == 0 || !wordRune(before)) && (end == len(text) || !wordRune(after)) {
			return true
		}
		_, size := utf8.DecodeRuneInString(text[start:])
		from = start + size
	}

	return false
}

// siteNameIn is site.name in the locale, else in the default one; a stored
// string is every locale's.
func siteNameIn(settings map[string]any, locales Locales) string {
	return strings.TrimSpace(localizedWithFallback(settings["site.name"], locales.Locale, locales.Fallback))
}

// defaultSiteName is site.name in the site's default locale, for what is
// written outside a site page: the panel, Telegram, the API.
func (c *CMS) defaultSiteName(ctx context.Context, settings map[string]any) string {
	def, err := c.DefaultLocale(ctx)
	if err != nil {
		report(ctx, err, "reading the default locale")
	}

	return siteNameIn(settings, Locales{Locale: def, Fallback: def})
}

// seoTemplates render <title> and the description: per-type templates or the
// site suffix.
type seoTemplates struct {
	settings map[string]any
	locale   string
	// fallback is the default locale, for site.name and seo.title_suffix.
	fallback string
	ctx      context.Context
	now      time.Time
}

// seoTemplates are the site's templates in the request's locale.
func (rc *ResolveContext) seoTemplates(settings map[string]any) seoTemplates {
	return seoTemplates{settings: settings, locale: rc.Locales.Locale, fallback: rc.Locales.Fallback, ctx: rc, now: rc.now}
}

func (t seoTemplates) get(key string) string { return localized(t.settings[key], t.locale) }

func (t seoTemplates) title(page *PageRow, base, parent string) string {
	template := t.template(page, "title", "seo.title_template")
	if template == "" {
		return withTitleSuffix(base, localizedWithFallback(t.settings["seo.title_suffix"], t.locale, t.fallback))
	}

	return t.render(page, template, "{title}", base, parent)
}

func (t seoTemplates) description(page *PageRow, base, parent string) string {
	template := t.template(page, "description", "seo.description_template")
	if template == "" {
		return base
	}

	return t.render(page, template, "{description}", base, parent)
}

// template is the subtype's template, the type's, then the site's.
func (t seoTemplates) template(page *PageRow, slot, siteKey string) string {
	for _, kind := range []string{page.subtype(), page.Type} {
		if kind == "" {
			continue
		}
		if s := t.get("seo.type_templates." + kind + "." + slot); s != "" {
			return s
		}
	}

	return t.get(siteKey)
}

// render fills {title}/{description}, {site_name}, {sep}, {parent} and
// {date}, then cleans up whitespace and dangling separators.
func (t seoTemplates) render(page *PageRow, template, variable, value, parent string) string {
	separator := orString(t.get("seo.title_separator"), "—")
	rendered := strings.NewReplacer(
		variable, value,
		"{site_name}", siteNameIn(t.settings, Locales{Locale: t.locale, Fallback: t.fallback}),
		"{sep}", separator,
		"{parent}", parent,
		"{date}", t.date(page),
	).Replace(template)
	collapsed := strings.Join(strings.Fields(rendered), " ")
	parts := []string{}
	for _, p := range strings.Split(collapsed, separator) {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}

	return strings.Join(parts, " "+separator+" ")
}

// date is the day a live page was published, in the app's zone, as t's
// language writes it; "" for any other page.
func (t seoTemplates) date(page *PageRow) string {
	if page.PublishedAt == nil || !page.IsLive(t.now) {
		return ""
	}

	return longDate(t.ctx, t.locale, page.PublishedAt.In(admin.Timezone(t.ctx)))
}

// longDate is "December 5, 2026" in locale. A language with no lines of its own
// (tbtop-cms::dates in lang/{locale}.json) gets 2026-12-05, not English words.
func longDate(ctx context.Context, locale string, at time.Time) string {
	format := lang.T(ctx, locale, "dates.long")
	if locale != lang.Fallback && format == lang.T(ctx, lang.Fallback, "dates.long") {
		return at.Format(time.DateOnly)
	}

	return lang.Fill(format, "day", strconv.Itoa(at.Day()), "year", strconv.Itoa(at.Year()),
		"month", lang.T(ctx, locale, "dates.months."+strconv.Itoa(int(at.Month()))))
}

// ogImageInfo is what og:image publishes: the URL absolute, alt never blank,
// mime an image/* type, the size as a pair or not at all.
type ogImageInfo struct {
	URL           string
	alt, mime     any
	width, height any
}

// canonicalOf is the page's canonical URL in locales.Locale (its own
// override first) and the x-default alternate's.
func canonicalOf(c *CMS, page *PageRow, alternates []alternate, locales Locales) (string, any) {
	canonical := c.baseURL()
	var xDefault any
	for _, a := range alternates {
		if a.locale == locales.Locale {
			canonical = a.url
		}
		if a.locale == locales.Fallback {
			xDefault = a.url
		}
	}
	if override := validCanonicalOverride(page.Seo(), locales.Locale); override != "" {
		canonical = override
	}

	return canonical, xDefault
}

// ogTextOf is og:title, og:description and og:url as the seo prop works
// them out, for the generated image of a page outside a page render.
func (c *CMS) ogTextOf(rc *ResolveContext, page *PageRow, settings map[string]any, languages []LanguageRow) ogText {
	locales := rc.Locales
	canonical, _ := canonicalOf(c, page, c.alternates(rc, page, languages), locales)
	ownTitle := ownSeoTitle(page, locales)
	description := orString(c.pageSeoDescription(rc, page), localized(settings["seo.default_description"], locales.Locale))

	return ogText{
		title:       orString(localized(page.Seo()["og_title"], locales.Locale), ownTitle),
		description: orString(localized(page.Seo()["og_description"], locales.Locale), description),
		url:         canonical,
	}
}

// ogImage is the page's seo.og_image; else, with generation on, its
// generated image (its cover drawn in); else its cover; else the site's
// seo.default_og_image. A broken own reference still counts: the editor made
// a choice, and the site default does not replace it.
func (c *CMS) ogImage(rc *ResolveContext, page *PageRow, settings map[string]any, og ogText, fields map[string]any) (ogImageInfo, bool) {
	var reference any
	if over, ok := page.Seo()["og_image"].(string); ok && over != "" {
		reference = over
	} else if info, ok := c.generatedOGImage(rc, page, settings, og, fields); ok {
		return info, true
	} else if page.Image != nil && *page.Image != "" {
		reference = *page.Image
	} else if _, ok := positiveID(settings["seo.default_og_image"]); ok {
		reference = settings["seo.default_og_image"]
	} else {
		return ogImageInfo{}, false
	}
	details, ok := rc.MediaDetails(reference)
	if !ok {
		return ogImageInfo{}, false
	}
	info := ogImageInfo{URL: c.absoluteMediaURL(details.URL)}
	if details.Alt != nil && *details.Alt != "" {
		info.alt = *details.Alt
	}
	if strings.HasPrefix(details.Mime, "image/") {
		info.mime = details.Mime
	}
	if details.Width != nil && *details.Width > 0 && details.Height != nil && *details.Height > 0 {
		info.width, info.height = *details.Width, *details.Height
	}

	return info, true
}

var (
	verificationMeta    = regexp.MustCompile(`(?i)<meta\b[^>]*>`)
	verificationContent = regexp.MustCompile(`(?i)\bcontent\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	verificationValid   = regexp.MustCompile(`^[A-Za-z0-9_\-+/=]{1,512}$`)
)

// verificationToken is a search console ownership token from what the editor
// pasted: the bare token or the whole <meta name=… content=…> tag. Anything
// that is not a well-formed token is dropped.
func verificationToken(raw any, metaName string) any {
	s, ok := raw.(string)
	if !ok {
		return nil
	}
	token := strings.TrimSpace(s)
	if tag := verificationMeta.FindString(token); tag != "" {
		name := regexp.MustCompile(`(?i)\bname\s*=\s*(["'])` + regexp.QuoteMeta(metaName) + `["']`)
		if name.MatchString(tag) {
			if m := verificationContent.FindStringSubmatch(tag); m != nil {
				token = strings.TrimSpace(m[1] + m[2])
			}
		}
	}
	if !verificationValid.MatchString(token) {
		return nil
	}

	return token
}
