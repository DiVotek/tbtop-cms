package tests

import (
	"errors"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
)

const cyrUpper, cyrLower = "/%D1%81%D1%82%D0%B0%D1%80%D0%B8%D0%B9", "/%d1%81%d1%82%d0%b0%d1%80%d0%b8%d0%b9"

// A redirect answers however its path was typed and however the browser spells
// it; the 404 log counts the spellings as one path.
func TestACyrillicRedirectAnswersHoweverItIsSpelled(t *testing.T) {
	for _, typed := range []string{"/старий", cyrUpper, cyrLower} {
		client, panel := landingAdmin(t)
		client.Get(cyrLower).AssertStatus(404)
		client.Get(cyrUpper).AssertStatus(404)
		if got := column(t, client, "tbtop_not_found_hits", "hits", "path", "старий"); asJSON(got) != "2" {
			t.Errorf("hits = %v", got)
		}
		panel.Page("cms/redirects").OpenAction("redirectCreate").
			Fill(admintest.Bag{"from_path": typed, "to_path": "/about-us", "locale": "all", "status_code": "301"}).
			CallAction("redirectCreateSave").AssertNotified("Redirect created")
		client.Get(cyrUpper).AssertRedirect("/about-us")
		client.Get(cyrLower).AssertRedirect("/about-us")
	}
}

// The migration keeps the row that answered until now of two that are one path,
// and running it again changes nothing.
func TestTheMigrationDecodesStoredRedirectPaths(t *testing.T) {
	client, _ := landingAdmin(t)
	ins := func(locale any, from, to string) {
		if err := db.Table("tbtop_redirects").Insert(client.Context(), db.Values{"locale": locale, "from_path": from, "to_path": to, "status_code": 301, "is_auto": false}); err != nil {
			t.Fatal(err)
		}
	}
	ins("en", "старий", "dead")
	ins("en", cyrUpper[1:], "live")
	ins(nil, cyrLower[1:], "нова")
	ins("en", "plain", "x")
	for _, m := range cms.From(client.Context()).Migrations() {
		if m.Name == "2026_12_24_000002_decode_redirect_paths" {
			for range 2 {
				if err := m.Run(client.Context()); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if n, _ := db.Table("tbtop_redirects").Count(client.Context()); n != 3 {
		t.Errorf("%d redirects, want 3", n)
	}
	if got := column(t, client, "tbtop_redirects", "to_path", "from_path", "старий", "locale", "en"); got != "live" {
		t.Errorf("kept to = %v", got)
	}
	client.Get(cyrLower).AssertRedirect("/live")
	client.Get("/plain").AssertRedirect("/x")
}

// A redirect whose from has parameters answers the addresses that have them
// all, in any order and among others, before the page there; the ones it names
// stay behind. A language's prefix in from or to is that language.
func TestARedirectFromAnAddressWithParameters(t *testing.T) {
	client, _ := blogAdmin(t)
	ctx := client.Context()
	site := cms.From(ctx)
	save := func(locale, from, to string) error {
		_, err := site.SaveRedirect(ctx, cms.RedirectInput{Locale: locale, From: from, To: to, Status: 301}, 0)

		return err
	}
	for _, r := range [][3]string{
		{"", "/index.php?route=product/product&product_id=5", "/blog/first-post"},
		{"", "/index.php?route=product/product&product_id=5&lang=uk", "/uk/bloh"},
		{"", "/index.php?route=product%2Fproduct&product_id=50", "/blog?from=shop"},
		{"", "/blog?id=7", "/blog/second-post"},
		{"", "/?p=12", "/blog"},
		{"", "/old", "/index.php?route=product/product&product_id=5"},
		{"", "/uk/stara?id=1", "/bloh"},
		{"uk", "/staryi", "/uk/bloh"},
		{"", "/uk/davnii", "/bloh"},
		{"", "/mid", "/far"},
	} {
		if err := save(r[0], r[1], r[2]); err != nil {
			t.Fatalf("%v: %v", r, err)
		}
	}
	guest := client.NewBrowser().WithoutRedirects()
	for path, want := range map[string]string{
		"/index.php?route=product/product&product_id=5":                "/blog/first-post",
		"/index.php?product_id=5&utm_source=x&route=product%2Fproduct": "/blog/first-post?utm_source=x",
		"/index.php?route=product/product&product_id=5&lang=uk":        "/uk/bloh",
		"/index.php?route=product/product&product_id=50&utm_source=x":  "/blog?from=shop",
		"/index.php?route=product/product&product_id=6":                "/?route=product/product&product_id=6",
		"/index.php/blog": "/blog",
		"/blog?id=7":      "/blog/second-post",
		"/?p=12":          "/blog",
		"/old?gclid=1":    "/blog/first-post",
		"/uk/stara?id=1":  "/uk/bloh",
		"/uk/staryi?a=1":  "/uk/bloh?a=1",
		"/uk/davnii":      "/uk/bloh",
		"/index.php?route=product/product&product_id=5&a=1&b=2&c=3&d=4&e=5&f=6&utm_source=1&utm_medium=2&utm_campaign=3&gclid=4": "/blog/first-post?a=1&b=2&c=3&d=4&e=5&f=6&utm_source=1&utm_medium=2&utm_campaign=3&gclid=4",
	} {
		if res := guest.Get(path); res.Status != 301 || strings.TrimPrefix(res.Header.Get("Location"), "http://localhost") != want {
			t.Errorf("%s: %d %q, want %q", path, res.Status, res.Header.Get("Location"), want)
		}
	}
	guest.Get("/blog?id=8").AssertOK()
	guest.Get("/davnii").AssertStatus(404)
	guest.Get("/stara?id=1").AssertStatus(404)

	for _, r := range []struct{ locale, from, to, key string }{
		{"", "/index.php?product_id=5&route=product/product", "/blog", "from_taken"},
		{"", "/index.php?a=1", "/index.php?a=1&b=2", "loop"},
		{"", "/first?a=1", "/first?a=1", "loop"},
		{"", "/far?a=1", "/mid?a=1", "loop"},
		{"en", "/uk/x", "/blog", "from_other_locale"},
		{"", "/x#top", "/blog", "from_fragment"},
	} {
		var refused *cms.RedirectError
		if err := save(r.locale, r.from, r.to); !errors.As(err, &refused) || refused.Key != r.key {
			t.Errorf("%s → %s: %v, want %s", r.from, r.to, err, r.key)
		}
	}
	// Two that lead to each other through their parameters, past the check.
	for from, to := range map[string]string{"ring?a=1": "ring?b=1", "ring?b=1": "ring?a=1"} {
		if err := db.Table("tbtop_redirects").Insert(ctx, db.Values{"locale": nil, "from_path": from, "to_path": to, "status_code": 301, "is_auto": false}); err != nil {
			t.Fatal(err)
		}
	}
	guest.Get("/ring?a=1").AssertStatus(404)
}
