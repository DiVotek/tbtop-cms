package tests

import (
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
