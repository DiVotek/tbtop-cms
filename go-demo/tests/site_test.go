package tests

import (
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
)

// A first visit gets the page's SEO in the server-rendered <head>: title,
// canonical, hreflang alternates and JSON-LD, with no SSR.
func TestAFirstVisitRendersTheSeoHead(t *testing.T) {
	client := newClient(t)
	seedScenario(t, client, "blog")

	body := client.Get("/blog/first-post").AssertOK().Body
	for _, want := range []string{
		"<title data-inertia=\"title\">Our first post</title>",
		`rel="canonical" href="http://localhost/blog/first-post"`,
		`href="http://localhost/uk/bloh/pershyy-dopys" hreflang="uk"`,
		`property="og:url" content="http://localhost/blog/first-post"`,
		`property="og:locale:alternate" content="uk_UA"`,
		`application/ld+json`,
		`"@type":"BreadcrumbList"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page head lacks %s", want)
		}
	}
}

func blogClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := newClient(t)
	seedScenario(t, client, "blog")

	return client
}

// A duplicate spelling of a URL, and a path under the default locale's
// prefix, answer 301 to the one URL (PHP CanonicalizeUrl and SetLanguage).
func TestDuplicateUrlsRedirectToTheCanonicalOne(t *testing.T) {
	client := blogClient(t)
	for uri, want := range map[string]string{
		"/blog/first-post/":           "/blog/first-post",
		"/uk/bloh/pershyy-dopys/?a=1": "/uk/bloh/pershyy-dopys?a=1",
		"/index.php/blog/first-post":  "/blog/first-post",
		"/index.php":                  "/",
		"//evil.example/":             "/evil.example",
		"/en/blog/first-post?a=1":     "http://localhost/blog/first-post?a=1",
		"/en":                         "http://localhost",
		"/en//evil.example":           "http://localhost/evil.example",
	} {
		res := client.WithoutRedirects().Get(uri)
		if res.Status != 301 || res.Header.Get("Location") != want {
			t.Errorf("%s: %d to %q, want 301 to %q", uri, res.Status, res.Header.Get("Location"), want)
		}
	}
}

// Every site answer carries the security headers, a 404 and robots.txt too.
func TestSiteAnswersCarryTheSecurityHeaders(t *testing.T) {
	client := blogClient(t)
	for _, uri := range []string{"/blog/first-post", "/missing", "/robots.txt"} {
		res := client.Get(uri)
		if got := res.Header.Get("Strict-Transport-Security"); got != "max-age=31536000" {
			t.Errorf("%s: Strict-Transport-Security = %q", uri, got)
		}
		if res.Header.Get("Content-Security-Policy-Report-Only") == "" {
			t.Errorf("%s: no Content-Security-Policy-Report-Only", uri)
		}
	}
}

// A category only names its articles' llms.txt section: while it is noindex
// they still list under its name, not under the generic Articles.
func TestLlmsTxtTitlesArticlesByANoindexCategory(t *testing.T) {
	client := blogClient(t)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 10).Update(client.Context(), db.Values{"is_indexable": false}); err != nil {
		t.Fatal(err)
	}
	body := client.Get("/llms.txt").AssertOK().Body
	if !strings.Contains(body, "## Blog\n- [First post]") {
		t.Errorf("the article is not under its category:\n%s", body)
	}
}

// A form block in a layout posts to the page it is shown on, as one in the
// page's own content does.
func TestAFormBlockInALayoutGetsItsAction(t *testing.T) {
	var input goldenInput
	readJSON(t, fixtures+"/landing/input.json", &input)
	client := newClient(t)
	seed(t, client, input)
	form := `[{"id":"01JFORMINLAYOUT00000000001","kind":"ContactForm","active":true,"data":{"heading":{"en":"Write to us"}}}]`
	if _, err := db.Table("tbtop_layouts").WhereEq("slot", "promo.banner").Update(client.Context(), db.Values{"content": form}); err != nil {
		t.Fatal(err)
	}
	body := client.WithHeader("X-Inertia", "true").Get("/about-us").AssertOK().Body
	if !strings.Contains(body, `"action":"http://localhost/_cms/forms/en/1/01JFORMINLAYOUT00000000001"`) {
		t.Errorf("the layout's form block has no action:\n%s", truncate(body))
	}
	client.WithoutRedirects().Post("/_cms/forms/en/1/01JFORMINLAYOUT00000000001", url.Values{
		"name": {"Ada"}, "email": {"ada@example.test"}, "message": {"Hi"},
	}).AssertRedirect("http://localhost")
	if got := column(t, client, "tbtop_form_submissions", "kind", "block_id", "01JFORMINLAYOUT00000000001"); got != "ContactForm" {
		t.Errorf("the layout form's submission: kind = %v", got)
	}
}

// robots.txt outside production closes the whole site, whatever the SEO
// settings say; in production it is the editor's file.
func TestRobotsTxtIsClosedOutsideProduction(t *testing.T) {
	client := blogClient(t)
	body := client.Get("/robots.txt").AssertOK().Body
	if !strings.Contains(body, "User-agent: *\nDisallow: /\n") || strings.Contains(body, "Allow: /") || strings.Contains(body, "Sitemap:") {
		t.Errorf("robots.txt under APP_ENV=testing = %q", body)
	}
}

// The title suffix stays off a title that already names the brand, and
// site.name, given per locale, reaches og:site_name, the JSON-LD and the
// shared settings in the page's locale, else the default one's.
func TestTheTitleSuffixAndTheSiteNameFollowTheBrandAndTheLocale(t *testing.T) {
	client := blogClient(t)
	setSetting(t, client, "seo.title_suffix", `"- Acme"`)
	setSetting(t, client, "seo.identity.type", `"organization"`)
	setSetting(t, client, "site.name", `{"en":"Acme","uk":"Акме"}`)
	for _, c := range []struct{ title, want string }{
		{"", "Acme"},
		{"Our first post", "Our first post - Acme"},
		{"Tax lawyers ACME in Kyiv", "Tax lawyers ACME in Kyiv"},
		{"Acmeology for beginners", "Acmeology for beginners - Acme"},
	} {
		if _, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{
			"name": `{"en":"` + c.title + `","uk":"Перший допис"}`, "seo": `{}`,
		}); err != nil {
			t.Fatal(err)
		}
		staleContent(t, client)
		if got := inertiaProps(t, client, "/blog/first-post")["seo"].(map[string]any)["title"]; got != c.want {
			t.Errorf("title of %q = %q, want %q", c.title, got, c.want)
		}
	}

	names := func(uri string) (siteName, website, identity, shared any) {
		props := inertiaProps(t, client, uri)
		nodes := jsonLdOf(t, client, uri)
		cms := props["cms"].(map[string]any)["settings"].(map[string]any)

		return props["seo"].(map[string]any)["siteName"], nodes[0]["name"], nodes[len(nodes)-1]["name"], cms["site.name"]
	}
	for uri, want := range map[string]string{"/blog/first-post": "Acme", "/uk/bloh/pershyy-dopys": "Акме"} {
		if a, b, c, d := names(uri); a != want || b != want || c != want || d != want {
			t.Errorf("%s: og:site_name %v, WebSite %v, identity %v, cms.settings %v; want %s", uri, a, b, c, d, want)
		}
	}
	setSetting(t, client, "site.name", `{"en":"Acme"}`)
	staleContent(t, client)
	if a, b, c, d := names("/uk/bloh/pershyy-dopys"); a != "Acme" || b != "Acme" || c != "Acme" || d != "Acme" {
		t.Errorf("uk without a translation: %v, %v, %v, %v; want the default locale's Acme", a, b, c, d)
	}
}
