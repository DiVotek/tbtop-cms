package cms

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/urls"
)

/* Generated OG images: a page with no og:image of its own shows a PNG drawn
from an SVG template (its title, the site's name, logo and colour, its cover).
Editors turn it on under Settings → SEO → Social; it is off by default. The
image's URL carries a hash of what it shows, so it is rendered once, on its
first request, and a changed title gives a new URL that social networks fetch
again. */

// OGImage configures generated OG images (Config.OGImage). Generation is the
// editor's switch, seo.og.generate under Settings → SEO; this is the look.
type OGImage struct {
	// Template is the site's template; nil takes DefaultOGTemplate. A page
	// type that is OGImaged uses its own.
	Template *OGTemplate
	// Fonts are what a template's font-family may name, besides the built-in
	// Inter (400 and 700, Latin, Greek and Cyrillic). A family a template
	// names but no font has falls back to Inter, in the image and in wrap.
	Fonts []Font
}

// Font is a font file a template draws with: an OTF or TTF, its family as
// font-family names it.
type Font struct {
	Family string
	// Weight is 100…900; 0 reads 400.
	Weight int
	Italic bool
	Data   []byte
}

// OGTemplate draws a page's OG image: SVG is an html/template whose root
// <svg> has width and height in px (1200 and 630 for every network), Data
// adds the template's own values as .Extra. Values are escaped as XML text, so
// a title with < or & is drawn as typed. Besides .Title and the rest of
// OGData, a template has:
//
//	{{range $i, $line := wrap .Title 64 1040 3 "700"}}…{{end}}
//	    the text in lines no wider than 1040 px at 64 px, at most 3, the last
//	    one ending in … when the text is longer; the last argument is the
//	    weight, or "Family weight" ("Manrope 700"), default 400
//	{{with image .Image 520 550}}<image href="{{.}}" …/>{{end}}
//	    a media reference (an id, or a field's value) as a data: URL, scaled
//	    to cover 520×550; empty for none
//	{{date .Published "2 Jan 2006"}}  a time in the layout, "" for nil
//	{{add 250 (mul $i 86)}}, sub, upper
//
// An image comes in only through image: the renderer reads no file and no URL.
type OGTemplate struct {
	SVG string
	// Data returns the template's .Extra: rc is the page's context (rc.Page,
	// rc.Fields, rc.Source). It runs on every render of the page, so it
	// should read through rc.Load. What it returns is part of the image's
	// hash: return what the image shows (a price, a photo id), not a time.
	Data func(rc *ResolveContext) (any, error)
}

// OGImaged is a page type with its own OG image template, in place of
// Config.OGImage.Template.
type OGImaged interface{ OGImage() OGTemplate }

// OGData is what an OG template reads.
type OGData struct {
	// Title is the page's og:title: its own og title, else its SEO title or
	// name.
	Title string `json:"title"`
	// Description is the page's og:description.
	Description string `json:"description"`
	Locale      string `json:"locale"`
	// Type is the page type's key.
	Type string `json:"type"`
	// URL is the page's canonical URL; Host its host name.
	URL       string     `json:"url"`
	Host      string     `json:"host"`
	Published *time.Time `json:"published"`
	// Image is the page's cover (a media reference for image); nil for none.
	Image any    `json:"image"`
	Site  OGSite `json:"site"`
	// Fields are the page's resolved page.fields.
	Fields map[string]any `json:"fields"`
	// Extra is what the template's Data returned.
	Extra any `json:"extra"`
}

// OGSite is the site in an OG template: Settings → Site's name and logo, the
// colour from Settings → SEO → Social.
type OGSite struct {
	Name  string `json:"name"`
	Logo  any    `json:"logo"`
	Color string `json:"color"`
}

// DefaultOGColor is the brand colour of a site that has not set one.
const DefaultOGColor = "#2563eb"

// ogRendererVersion is part of every image's hash: bump it when the renderer
// or the built-in fonts change what a template draws.
const ogRendererVersion = "1"

var (
	ogSvgTag    = regexp.MustCompile(`(?s)<svg\b[^>]*>`)
	ogSvgWidth  = regexp.MustCompile(`\swidth\s*=\s*["'](\d+)(?:px)?["']`)
	ogSvgHeight = regexp.MustCompile(`\sheight\s*=\s*["'](\d+)(?:px)?["']`)
	ogColor     = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
)

// ogTemplate is a parsed OGTemplate with its size and fingerprint.
type ogTemplate struct {
	tpl           *template.Template
	data          func(rc *ResolveContext) (any, error)
	width, height int
	fingerprint   string
}

// parseOGTemplate checks a template when the cms starts: it parses, and its
// root <svg> has a size.
func parseOGTemplate(name string, t OGTemplate) (*ogTemplate, error) {
	tag := ogSvgTag.FindString(t.SVG)
	if tag == "" {
		return nil, fmt.Errorf("the OG template of %s has no <svg> element", name)
	}
	w, h := ogSvgWidth.FindStringSubmatch(tag), ogSvgHeight.FindStringSubmatch(tag)
	if w == nil || h == nil {
		return nil, fmt.Errorf(`the OG template of %s needs width and height in px on its <svg> ("1200", "630")`, name)
	}
	width, _ := strconv.Atoi(w[1])
	height, _ := strconv.Atoi(h[1])
	if width < 1 || height < 1 || width > 4096 || height > 4096 {
		return nil, fmt.Errorf("the OG template of %s is %d×%d: each side must be 1…4096 px", name, width, height)
	}
	tpl, err := template.New(name).Funcs(ogTemplateFuncs(nil)).Parse(t.SVG)
	if err != nil {
		return nil, fmt.Errorf("the OG template of %s: %w", name, err)
	}
	sum := sha256.Sum256([]byte(t.SVG))

	return &ogTemplate{tpl: tpl, data: t.Data, width: width, height: height, fingerprint: hex.EncodeToString(sum[:])}, nil
}

// addOGTemplates parses the site's template and each OGImaged page type's.
func (c *CMS) addOGTemplates(cfg OGImage) error {
	site := DefaultOGTemplate()
	if cfg.Template != nil {
		site = *cfg.Template
	}
	t, err := parseOGTemplate("the site", site)
	if err != nil {
		return err
	}
	c.ogSite = t
	c.ogTypes = map[string]*ogTemplate{}
	for _, key := range c.typeOrder {
		typed, ok := c.pageTypes[key].pageType.(OGImaged)
		if !ok {
			continue
		}
		t, err := parseOGTemplate("page type "+key, typed.OGImage())
		if err != nil {
			return err
		}
		c.ogTypes[key] = t
	}
	c.og, err = newOGRenderer(cfg.Fonts)

	return err
}

// ogTemplateOf is the page's template: its subtype's, its type's, else the site's.
func (c *CMS) ogTemplateOf(page *PageRow) *ogTemplate {
	if page.Subtype != nil {
		if t := c.ogTypes[*page.Subtype]; t != nil {
			return t
		}
	}
	if t := c.ogTypes[page.Type]; t != nil {
		return t
	}

	return c.ogSite
}

// ogGenerates tells whether the editor turned generation on.
func ogGenerates(settings map[string]any) bool {
	on, _ := settings["seo.og.generate"].(bool)

	return on
}

func ogColorOf(settings map[string]any) string {
	if s := strings.TrimSpace(asString(settings["seo.og.color"])); ogColor.MatchString(s) {
		return s
	}

	return DefaultOGColor
}

// ogPage is a page's generated image: what its template reads and the hash
// of that, which names the PNG.
type ogPage struct {
	tpl  *ogTemplate
	data OGData
	hash string
}

// errOGData marks a template's Data failing: the page shows no generated image.
var errOGData = errors.New("the OG template's Data failed")

// ogPageOf is the page's generated image as rc (the page's locale) sees it.
// fields are the page's resolved page.fields; nil resolves them.
func (c *CMS) ogPageOf(rc *ResolveContext, page *PageRow, settings map[string]any, og ogText, fields map[string]any) (ogPage, error) {
	ctx := rc.forPage(page)
	ctx.source = rc.source
	if fields == nil {
		if types := c.typesOf(page); len(types) > 0 {
			fields = c.pageFields(ctx, types, page)
		}
	}
	if fields == nil {
		fields = map[string]any{}
	}
	ctx.Fields = fields
	tpl := c.ogTemplateOf(page)
	data := OGData{
		Title: og.title, Description: og.description, Locale: rc.Locales.Locale, Type: page.Type,
		URL: og.url, Published: page.PublishedAt, Fields: fields,
		Site: OGSite{Name: siteNameIn(settings, rc.Locales), Color: ogColorOf(settings)},
	}
	if u, err := url.Parse(og.url); err == nil {
		data.Host = u.Hostname()
	}
	if page.Image != nil && *page.Image != "" {
		data.Image = *page.Image
	}
	if _, ok := positiveID(settings["site.logo"]); ok {
		data.Site.Logo = settings["site.logo"]
	}
	if tpl.data != nil {
		extra, err := tpl.data(ctx)
		if err != nil {
			return ogPage{}, fmt.Errorf("%w: %w", errOGData, err)
		}
		data.Extra = extra
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return ogPage{}, fmt.Errorf("%w: %w", errOGData, err)
	}
	sum := sha256.New()
	for _, part := range [][]byte{[]byte(ogRendererVersion), []byte(tpl.fingerprint), []byte(c.og.fingerprint), raw} {
		sum.Write(part)
		sum.Write([]byte{0})
	}

	return ogPage{tpl: tpl, data: data, hash: hex.EncodeToString(sum.Sum(nil))[:20]}, nil
}

// ogText is what the seo prop already worked out for og:title and og:url.
type ogText struct{ title, description, url string }

// ogImagePath is the generated image's path on the site.
func ogImagePath(locale string, pageID int64, hash string) string {
	return fmt.Sprintf("/_cms/og/%s/%d/%s.png", url.PathEscape(locale), pageID, hash)
}

// generatedOGImage is og:image with generation on: the URL of the page's
// generated PNG. A template whose Data fails is reported, and the page falls
// back to its cover or the site's default.
func (c *CMS) generatedOGImage(rc *ResolveContext, page *PageRow, settings map[string]any, og ogText, fields map[string]any) (ogImageInfo, bool) {
	if !ogGenerates(settings) {
		return ogImageInfo{}, false
	}
	p, err := c.ogPageOf(rc, page, settings, og, fields)
	if err != nil {
		report(rc, err, "building a page's OG image", "cms.page.id", page.ID)

		return ogImageInfo{}, false
	}

	link := c.absolute(ogImagePath(rc.Locales.Locale, page.ID, p.hash))
	if rc.draft || !page.IsLive(rc.now) {
		// Only a preview shows a draft's head; the image route has no session
		// to ask, so its URL carries the access. The same all day.
		var query url.Values
		if rc.draft {
			query = url.Values{draftParam: {"1"}}
		}
		until := rc.now.UTC().Truncate(24 * time.Hour).Add(48 * time.Hour)
		if link, err = urls.TemporarySignedURLUntil(rc, ogImagePath(rc.Locales.Locale, page.ID, p.hash), until, query); err != nil {
			report(rc, err, "signing a draft's OG image", "cms.page.id", page.ID)

			return ogImageInfo{}, false
		}
	}

	return ogImageInfo{
		URL: link, alt: nullable(p.data.Title),
		mime: "image/png", width: p.tpl.width, height: p.tpl.height,
	}, true
}
