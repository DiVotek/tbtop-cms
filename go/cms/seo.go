package cms

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// seoInput is what the seo prop reads besides the page.
type seoInput struct {
	languages []LanguageRow
	blocks    []resolvedBlock
	// trail is the page's breadcrumbs ([{label, path, url}]), the page last.
	trail []any
}

// atom is a time as PHP toAtomString() in UTC.
func atom(t *time.Time) any {
	if t == nil {
		return nil
	}

	return t.UTC().Format("2006-01-02T15:04:05+00:00")
}

// resolveSeo is the page's seo prop: title and description (own values,
// templates), canonical and hreflang alternates, Open Graph, verification
// tokens and JSON-LD (WebSite, BreadcrumbList, the page's schema type, block
// nodes, the site identity). A port of PHP SeoResolver.
func (c *CMS) resolveSeo(rc *ResolveContext, page *PageRow, in seoInput) (map[string]any, error) {
	settings, err := c.frontendSettings(rc)
	if err != nil {
		return nil, err
	}
	locales := rc.Locales
	siteName := asString(settings["site.name"])

	alternates := c.alternates(rc, page, in.languages)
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

	ownTitle := ownSeoTitle(page, locales)
	ownDescription := ownSeoDescription(page, locales)
	ogTitle := orString(localized(page.Seo()["og_title"], locales.Locale), ownTitle)
	description := orString(ownDescription, localized(settings["seo.default_description"], locales.Locale))
	ogDescription := orString(localized(page.Seo()["og_description"], locales.Locale), description)

	parent := ""
	if n := len(in.trail); n >= 2 {
		parent = asString(asMap(in.trail[n-2])["label"])
	}
	templates := seoTemplates{settings: settings, locale: locales.Locale}

	identity := newSiteIdentity(c, rc, settings)
	image, hasImage := c.ogImage(rc, page, settings)
	sc := schemaContext{
		name:        orString(firstText(page, []string{"heading", "name"}, locales), ogTitle),
		description: ogDescription,
		url:         canonical,
		modified:    atom(page.UpdatedAt),
		author:      identity.author(),
		publisher:   identity.publisher(),
	}
	if hasImage {
		sc.image = image.URL
	}
	if page.IsLive(rc.now) {
		sc.published = atom(page.PublishedAt)
	}
	kind := c.schemaType(page)
	og := openGraphOf(kind, sc)
	var parts []any
	if kind == "CollectionPage" {
		parts = c.collectionParts(rc, page)
	}

	jsonLd := []any{}
	if siteName != "" {
		jsonLd = append(jsonLd, Obj("@context", "https://schema.org", "@type", "WebSite", "name", siteName, "url", c.baseURL()))
	}
	if list := c.breadcrumbList(in.trail, ogTitle, canonical); list != nil {
		jsonLd = append(jsonLd, list)
	}
	jsonLd = append(jsonLd, buildSchema(kind, sc, parts))
	blockCtx := SchemaContext{URL: canonical, Locale: locales.Locale}
	for _, b := range in.blocks {
		entry := c.blocks[b.Kind]
		if entry == nil {
			continue
		}
		if s, ok := entry.block.(SchemaBlock); ok {
			if node := s.Schema(b.Props, blockCtx); node != nil {
				jsonLd = append(jsonLd, node)
			}
		}
	}
	if node := identity.node(locales); node != nil {
		jsonLd = append(jsonLd, node)
	}

	ogLocale := func(locale string) any {
		for _, l := range in.languages {
			if l.Locale == locale && l.OgLocale != nil {
				return *l.OgLocale
			}
		}

		return nil
	}
	ogAlternates := []any{}
	list := []any{}
	for _, a := range alternates {
		list = append(list, map[string]any{"locale": a.locale, "url": a.url})
		if a.locale == locales.Locale {
			continue
		}
		if l := ogLocale(a.locale); l != nil {
			ogAlternates = append(ogAlternates, l)
		}
	}
	twitterCard := asString(settings["seo.twitter_card"])
	if twitterCard != "summary" && twitterCard != "summary_large_image" {
		twitterCard = "summary"
		if hasImage {
			twitterCard = "summary_large_image"
		}
	}
	var favicon any
	if id, ok := settings["site.favicon"].(string); ok && id != "" {
		if url, ok := rc.MediaURL(id); ok {
			favicon = url
		}
	}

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
		"ogType":               og.kind,
		"ogUrl":                canonical,
		"ogLocale":             ogLocale(locales.Locale),
		"ogLocaleAlternates":   ogAlternates,
		"articlePublishedTime": og.published,
		"articleModifiedTime":  og.modified,
		"articleAuthor":        og.author,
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
// otherwise. No fallback (PHP LocalizedSeo::value).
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
// http(s) URL with a host; a stored value of any other shape is no override
// (PHP SchemaContextFactory::validCanonicalOverride).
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

// seoTemplates render <title> and the description: per-type templates or
// the site suffix (PHP SeoTemplates + SeoTextRenderer).
type seoTemplates struct {
	settings map[string]any
	locale   string
}

func (t seoTemplates) get(key string) string { return localized(t.settings[key], t.locale) }

func (t seoTemplates) title(page *PageRow, base, parent string) string {
	template := t.template(page, "title", "seo.title_template")
	if template == "" {
		suffix := asString(t.settings["seo.title_suffix"])
		switch {
		case suffix == "":
			return base
		case base == "":
			return suffix
		}

		return base + " " + suffix
	}

	return t.render(template, "{title}", base, parent)
}

func (t seoTemplates) description(page *PageRow, base, parent string) string {
	template := t.template(page, "description", "seo.description_template")
	if template == "" {
		return base
	}

	return t.render(template, "{description}", base, parent)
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

// render fills {title}/{description}, {site_name}, {sep} and {parent}
// ({date} renders empty), then cleans up whitespace and dangling separators.
func (t seoTemplates) render(template, variable, value, parent string) string {
	separator := orString(t.get("seo.title_separator"), "—")
	rendered := strings.NewReplacer(
		variable, value,
		"{site_name}", asString(t.settings["site.name"]),
		"{sep}", separator,
		"{parent}", parent,
		"{date}", "",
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

// ogImageInfo is what og:image publishes: the URL absolute, alt never blank,
// mime an image/* type, the size as a pair or not at all.
type ogImageInfo struct {
	URL           string
	alt, mime     any
	width, height any
}

// ogImage is the page's seo.og_image, else its image, else the site's
// seo.default_og_image. A broken own reference still counts: the editor made
// a choice, and the site default does not replace it.
func (c *CMS) ogImage(rc *ResolveContext, page *PageRow, settings map[string]any) (ogImageInfo, bool) {
	var reference any
	if over, ok := page.Seo()["og_image"].(string); ok && over != "" {
		reference = over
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

// schemaContext is what a schema node is built from.
type schemaContext struct {
	name, description, url string
	// image is the og:image, absolute; "" for none.
	image string
	// published is set only while the page is live.
	published, modified any
	author, publisher   *Object
}

type openGraph struct {
	kind                string
	published, modified any
	author              any
}

// schemaType is seo.schema.type when the page's type allows it, else the
// type's first; WebPage for an unregistered type.
func (c *CMS) schemaType(page *PageRow) string {
	t, ok := c.mostSpecific(page)
	if !ok {
		return "WebPage"
	}
	allowed := t.schemaTypes()
	stored, _ := asMap(page.Seo()["schema"])["type"].(string)
	if slices.Contains(allowed, stored) {
		return stored
	}
	if len(allowed) > 0 {
		return allowed[0]
	}

	return "WebPage"
}

func isArticle(kind string) bool {
	return kind == "Article" || kind == "NewsArticle" || kind == "BlogPosting"
}

func openGraphOf(kind string, sc schemaContext) openGraph {
	if !isArticle(kind) {
		return openGraph{kind: "website"}
	}
	og := openGraph{kind: "article", published: sc.published, modified: sc.modified}
	if sc.author != nil {
		og.author, _ = sc.author.Get("name")
	}

	return og
}

// buildSchema is the type's node; parts are a CollectionPage's hasPart entries.
func buildSchema(kind string, sc schemaContext, parts []any) *Object {
	node := Obj("@context", "https://schema.org", "@type", kind, "name", sc.name, "url", sc.url)
	if sc.description != "" {
		node.Set("description", sc.description)
	}
	if sc.image != "" {
		node.Set("image", sc.image)
	}
	if sc.published != nil {
		node.Set("datePublished", sc.published)
	}
	if sc.modified != nil {
		node.Set("dateModified", sc.modified)
	}
	if isArticle(kind) {
		node.Set("headline", headline(sc.name))
		node.Set("mainEntityOfPage", Obj("@type", "WebPage", "@id", sc.url))
		if sc.author != nil {
			node.Set("author", sc.author)
		}
		if sc.publisher != nil {
			node.Set("publisher", sc.publisher)
		}
	}
	if kind == "CollectionPage" && len(parts) > 0 {
		node.Set("hasPart", parts)
	}

	return node
}

// headline is at most 110 characters, cut at a word.
func headline(name string) string {
	const limit = 110
	if utf8.RuneCountInString(name) <= limit {
		return name
	}
	runes := []rune(name)
	cut := string(runes[:limit+1])
	if space := strings.LastIndex(cut, " "); space >= 0 {
		return strings.TrimRight(cut[:space], " \t\n\r")
	}

	return strings.TrimRight(string(runes[:limit]), " \t\n\r")
}

var (
	verificationMeta    = regexp.MustCompile(`(?i)<meta\b[^>]*>`)
	verificationContent = regexp.MustCompile(`(?i)\bcontent\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	verificationValid   = regexp.MustCompile(`^[A-Za-z0-9_\-+/=]{1,512}$`)
)

// verificationToken is a search console ownership token from what the
// editor pasted: the bare token or the whole <meta name=… content=…> tag.
// Anything that is not a well-formed token is dropped (PHP VerificationToken).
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
