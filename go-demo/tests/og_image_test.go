package tests

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"regexp"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"
	"demo/host"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

var ogURL = regexp.MustCompile(`^http://localhost/_cms/og/en/(\d+)/([0-9a-f]{20})\.png$`)

// ogClient is the blog (or another scenario) on a fake public disk, with
// generation turned on when on is true.
func ogClient(t *testing.T, scenario string, on bool, withCMS func(*cms.Config)) *laraveltest.Client {
	t.Helper()
	client := newTestClient(t, bootstrap.OptionsWith(withCMS, nil), testEnv(t), laraveltest.RefreshDatabase, laraveltest.FakeDisk("public"))
	seedScenario(t, client, scenario)
	if on {
		setSetting(t, client, "seo.og.generate", "true")
		staleContent(t, client)
	}

	return client
}

func ogImageOf(t *testing.T, client *laraveltest.Client, uri string) map[string]any {
	t.Helper()
	seo, _ := inertiaProps(t, client, uri)["seo"].(map[string]any)
	if seo == nil {
		t.Fatalf("%s has no seo prop", uri)
	}

	return seo
}

// decodePNG checks a response is a PNG of w×h and returns it.
func decodePNG(t *testing.T, body string, w, h int) image.Image {
	t.Helper()
	img, err := png.Decode(strings.NewReader(body))
	if err != nil {
		t.Fatalf("not a PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != w || b.Dy() != h {
		t.Fatalf("the image is %d×%d, want %d×%d", b.Dx(), b.Dy(), w, h)
	}

	return img
}

// Off by default: a page shows what it showed before, and the image route
// answers nothing.
func TestGeneratedOGImagesAreOffByDefault(t *testing.T) {
	client := ogClient(t, "blog", false, nil)
	if url, _ := ogImageOf(t, client, "/blog/first-post")["ogImage"].(string); strings.Contains(url, "/_cms/og/") {
		t.Errorf("og:image = %s with generation off", url)
	}
	client.Get("/_cms/og/en/11/0123456789abcdef0123.png").AssertStatus(404)
}

// On, a page with no image of its own gets a PNG drawn from the template:
// og:image names it by a hash of what it shows, the first request renders
// and stores it, and a changed title gives a new URL while the old one keeps
// its image.
func TestAPageWithoutAnImageGetsAGeneratedOne(t *testing.T) {
	client := ogClient(t, "blog", true, nil)
	seo := ogImageOf(t, client, "/blog/first-post")
	m := ogURL.FindStringSubmatch(asString(seo["ogImage"]))
	if m == nil || m[1] != "11" {
		t.Fatalf("og:image = %v, want a generated image of page 11", seo["ogImage"])
	}
	if seo["ogImageType"] != "image/png" || asJSON(seo["ogImageWidth"]) != "1200" || asJSON(seo["ogImageHeight"]) != "630" || seo["ogImageAlt"] != seo["ogTitle"] {
		t.Errorf("og:image meta = %v %v×%v alt %v", seo["ogImageType"], seo["ogImageWidth"], seo["ogImageHeight"], seo["ogImageAlt"])
	}
	path := strings.TrimPrefix(asString(seo["ogImage"]), "http://localhost")
	res := client.Get(path).AssertOK()
	if res.Header.Get("Content-Type") != "image/png" || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("headers %v", res.Header)
	}
	// A CDN keeps no answer that sets a cookie.
	if cookies := res.Header.Values("Set-Cookie"); len(cookies) > 0 {
		t.Errorf("the image sets cookies: %v", cookies)
	}
	decodePNG(t, res.Body, 1200, 630)
	client.Disk("public").AssertExists("tbtop-cms/og/11/en-" + m[2] + ".png")
	if again := client.Get(path).AssertOK(); again.Body != res.Body {
		t.Error("the second request drew another image")
	}

	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"seo": `{"title":{"en":"Tom & Jerry <b>at home</b>"}}`})

		return err
	})
	staleContent(t, client)
	renamed := ogURL.FindStringSubmatch(asString(ogImageOf(t, client, "/blog/first-post")["ogImage"]))
	if renamed == nil || renamed[2] == m[2] {
		t.Fatalf("a new title kept the image URL %v", renamed)
	}
	if old := client.Get(path).AssertOK(); old.Body != res.Body {
		t.Error("the old URL lost the image it named")
	}
	disk := client.Disk("public")
	flat := "tbtop-cms/og/11-en-" + m[2] + ".png" // where images were kept before
	if err := disk.Put(client.Context(), flat, []byte("old")); err != nil {
		t.Fatal(err)
	}
	// A hash never drawn gets today's image, briefly cached.
	unknown := client.Get("/_cms/og/en/11/0123456789abcdef0123.png").AssertOK()
	if !strings.Contains(unknown.Header.Get("Cache-Control"), "max-age=3600") {
		t.Errorf("an unknown hash is cached as %q", unknown.Header.Get("Cache-Control"))
	}
	now := strings.Replace(path, m[2], renamed[2], 1)
	decodePNG(t, client.Get(now).AssertOK().Body, 1200, 630)

	// One image a language is kept, and the old URL shows it.
	client.Get(strings.Replace(now, "/og/en/", "/og/uk/", 1)).AssertOK()
	disk.AssertMissing(flat)
	disk.AssertMissing("tbtop-cms/og/11/en-" + m[2] + ".png")
	disk.AssertExists("tbtop-cms/og/11/en-" + renamed[2] + ".png")
	if old := client.Get(path).AssertOK(); old.Body != client.Get(now).Body {
		t.Error("the old URL does not show today's image")
	}

	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"status": "draft"})

		return err
	})
	client.Get(now).AssertStatus(404)
	panel := admintest.New(t, client.ActingAs(adminUser(t, client, "admin@example.com")).Client, "/admin")
	pageEditor(panel, 11).CallAction("pageEditDelete")
	panel.Page("cms/pages").Table("cms_pages").Tab("deleted").OpenRowAction("pageForceDelete", 11).CallAction("pageForceDeleteConfirm").
		AssertNotified("Page deleted permanently")
	disk.AssertMissing("tbtop-cms/og/11/en-" + renamed[2] + ".png")
}

// The page's own social image wins over the generated one; a draft's image
// is not shown to a visitor; an unknown locale or page answers 404.
func TestAnUploadedImageWinsAndDraftsStayHidden(t *testing.T) {
	client := ogClient(t, "blog", true, nil)
	exec(t, client, func() error {
		if err := db.Table("tbtop_media").Insert(client.Context(), db.Values{
			"id": 1, "name": "cover", "disk": "public", "path": "media/cover.png", "mime": "image/png", "size": 10, "width": 1200, "height": 630,
		}); err != nil {
			return err
		}
		_, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"seo": `{"og_image":"1"}`})

		return err
	})
	staleContent(t, client)
	if url := ogImageOf(t, client, "/blog/first-post")["ogImage"]; url != "http://localhost/storage/media/cover.png" {
		t.Errorf("og:image = %v, want the uploaded image", url)
	}
	for _, path := range []string{
		"/_cms/og/en/13/0123456789abcdef0123.png", // a draft
		"/_cms/og/de/12/0123456789abcdef0123.png", // no such locale
		"/_cms/og/en/999/0123456789abcdef0123.png",
		"/_cms/og/en/12/not-a-hash.png",
	} {
		client.Get(path).AssertStatus(404)
	}

	// A draft's preview signs its image: the link opens it with no session,
	// the bare path does not.
	admin := client.ActingAs(adminUser(t, client, "admin@example.com"))
	signed := strings.TrimPrefix(asString(ogImageOf(t, admin, "/blog/draft-post")["ogImage"]), "http://localhost")
	path, _, ok := strings.Cut(signed, "?")
	if !ok {
		t.Fatalf("a draft's og:image is not signed: %q", signed)
	}
	client.NewBrowser().Get(path).AssertStatus(404)
	client.NewBrowser().Get(signed).AssertOK()
}

// The preview of a draft over a published page signs the draft's own image;
// its path without the signature does not show it.
func TestTheDraftOfAPublishedPageHasItsOwnImage(t *testing.T) {
	guest := ogClient(t, "blog", true, func(c *cms.Config) { c.Drafts = true })
	client := guest.ActingAs(adminUser(t, guest, "admin@example.com"))
	image := func(uri string) string {
		return strings.TrimPrefix(asString(ogImageOf(t, client, uri)["ogImage"]), "http://localhost")
	}
	live := image("/blog/first-post")
	saveDraft(admintest.New(t, client.Client, "/admin"), 11, admintest.Bag{"og_title": map[string]any{"en": "Not out yet"}}).AssertHasNoErrors()
	if image("/blog/first-post") != live {
		t.Error("a draft changed the live page's image")
	}
	draft := image("/blog/first-post?draft=1")
	shown := guest.Get(live).AssertOK().Body
	unsigned, _, _ := strings.Cut(draft, "?")
	guest.Get(unsigned + "?draft=1").AssertStatus(404)
	if guest.Get(unsigned).Body != shown {
		t.Error("the bare path shows the draft")
	}
	if guest.Get(draft).AssertOK().Body == shown {
		t.Error("the draft's preview shows the live page's image")
	}
}

// The page's cover is drawn in, scaled from the media disk; the brand
// colour comes from the settings.
func TestTheCoverAndBrandColourAreDrawnIn(t *testing.T) {
	client := ogClient(t, "blog", true, nil)
	setSetting(t, client, "seo.og.color", `"#ff0000"`)
	staleContent(t, client)
	var photo bytes.Buffer
	green := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for i := range green.Pix {
		if i%4 == 1 || i%4 == 3 {
			green.Pix[i] = 255
		}
	}
	if err := jpeg.Encode(&photo, green, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Disk("public").Put(client.Context(), "media/green.jpg", photo.Bytes()); err != nil {
		t.Fatal(err)
	}
	exec(t, client, func() error {
		if err := db.Table("tbtop_media").Insert(client.Context(), db.Values{
			"id": 1, "name": "green", "disk": "public", "path": "media/green.jpg", "mime": "image/jpeg", "size": photo.Len(), "width": 400, "height": 300,
		}); err != nil {
			return err
		}
		_, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"image": "1"})

		return err
	})
	staleContent(t, client)
	path := strings.TrimPrefix(asString(ogImageOf(t, client, "/blog/first-post")["ogImage"]), "http://localhost")
	img := decodePNG(t, client.Get(path).AssertOK().Body, 1200, 630)
	if !near(img.At(600, 60), color.RGBA{0, 255, 0, 255}) {
		t.Errorf("the cover is not drawn: pixel %v", img.At(600, 60))
	}
	if !near(img.At(100, 76), color.RGBA{255, 0, 0, 255}) {
		t.Errorf("the brand colour is not drawn: pixel %v", img.At(100, 76))
	}
}

func near(c color.Color, want color.RGBA) bool {
	r, g, b, _ := c.RGBA()
	d := func(a uint32, w uint8) bool { return int(a>>8)-int(w) < 40 && int(w)-int(a>>8) < 40 }

	return d(r, want.R) && d(g, want.G) && d(b, want.B)
}

// ogLanding is the demo's landing type with its own template, which draws
// what its Data returns.
type ogLanding struct{ host.Landing }

func (ogLanding) OGImage() cms.OGTemplate {
	return cms.OGTemplate{
		SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="600" height="300"><rect width="600" height="300" fill="{{.Extra.Fill}}"/>` +
			`{{range wrap .Title 40 500 2}}<text x="20" y="80" font-size="40">{{.}}</text>{{end}}</svg>`,
		Data: func(rc *cms.ResolveContext) (any, error) {
			return map[string]string{"Fill": "#0000ff", "Type": rc.Page.Type}, nil
		},
	}
}

// A page type's own template and Data replace the site's for its pages.
func TestAPageTypeDrawsItsOwnTemplate(t *testing.T) {
	client := ogClient(t, "landing", true, func(c *cms.Config) {
		for i, pt := range c.PageTypes {
			if pt.Key() == "landing" {
				c.PageTypes[i] = ogLanding{}
			}
		}
	})
	seo := ogImageOf(t, client, "/about-us")
	if asJSON(seo["ogImageWidth"]) != "600" || asJSON(seo["ogImageHeight"]) != "300" {
		t.Fatalf("og:image size %v×%v, want the type's 600×300", seo["ogImageWidth"], seo["ogImageHeight"])
	}
	img := decodePNG(t, client.Get(strings.TrimPrefix(asString(seo["ogImage"]), "http://localhost")).AssertOK().Body, 600, 300)
	if !near(img.At(590, 290), color.RGBA{0, 0, 255, 255}) {
		t.Errorf("Data's fill is not drawn: pixel %v", img.At(590, 290))
	}
}

// A template the cms cannot use fails the start, naming what is wrong.
func TestABrokenOGTemplateFailsTheStart(t *testing.T) {
	for svg, want := range map[string]string{
		`<svg width="1200" height="630">{{.Title</svg>`: "the OG template of the site",
		`<svg viewBox="0 0 1200 630"></svg>`:            "needs width and height",
		`<div></div>`:                                   "has no <svg> element",
	} {
		func() {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(asString(r), want) {
					t.Errorf("%s: start error %v, want %q", svg, r, want)
				}
			}()
			cms.New(cms.Config{PageTypes: cms.DefaultPageTypes(), SchemaTypes: cms.DefaultSchemaTypes(), OGImage: cms.OGImage{Template: &cms.OGTemplate{SVG: svg}}})
		}()
	}
}
