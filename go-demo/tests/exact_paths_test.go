package tests

import (
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
)

// A negative sort order lifts a page or a language above the rest. MySQL
// refused it while the columns were unsigned (error 1264, a 500).
func TestANegativeSortOrderIsSaved(t *testing.T) {
	client, panel := blogAdmin(t)
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"sort_order": -1}).Submit().AssertHasNoErrors()
	if v := column(t, client, "tbtop_pages", "sort_order", "id", 11); v != int64(-1) {
		t.Errorf("page sort_order = %v", v)
	}

	createLanguage(panel, admintest.Bag{"locale": "de", "sort_order": -1}).AssertNotified("Language created")
	if v := column(t, client, "tbtop_languages", "sort_order", "locale", "de"); v != int64(-1) {
		t.Errorf("language sort_order = %v", v)
	}
}

// Paths compare in the case they were stored on every database: MySQL's
// default collation served /ABOUT-US as /about-us and refused a redirect
// from "Old-Page" beside one from "old-page".
func TestPagesAndRedirectsMatchTheirPathExactly(t *testing.T) {
	client, _ := landingAdmin(t)
	client.Get("/about-us").AssertOK()
	client.Get("/ABOUT-US").AssertNotFound()

	for from, to := range map[string]string{"old-page": "lower", "Old-Page": "mixed", "cafe": "plain", "café": "accented"} {
		if err := db.Table("tbtop_redirects").Insert(client.Context(), db.Values{
			"locale": "en", "from_path": from, "to_path": to, "status_code": 301, "is_auto": false,
		}); err != nil {
			t.Fatalf("redirect from %q: %v", from, err)
		}
	}
	client.Get("/old-page").AssertRedirect("/lower")
	client.Get("/Old-Page").AssertRedirect("/mixed")
	client.Get("/cafe").AssertRedirect("/plain")
	client.Get("/OLD-PAGE").AssertNotFound()
}
