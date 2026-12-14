package tests

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// A host's system page is created by cms:install with its slug and blocks,
// renders in its own layout and reaches the site in cms.systemPages, as PHP
// tbtop-cms.pages.system.
func TestAHostSystemPage(t *testing.T) {
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) {
			c.SystemPages = []cms.SystemPage{
				{Key: "search", Name: "Search", Slug: "find", Layout: "promo", Content: []map[string]any{{"kind": "faq"}}},
				{Key: "error_4xx", Name: "Lost"},
			}
		}, nil),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	client.Command("cms:install --skip-migrations").AssertSuccessful().
		AssertErrorOutputContains("created system pages: home, error_4xx, error_5xx, search.")

	if got := column(t, client, "tbtop_pages", "name", "system_key", "error_4xx").(map[string]any)["en"]; got != "Lost" {
		t.Errorf("error_4xx name = %v", got)
	}
	content := column(t, client, "tbtop_pages", "content", "system_key", "search").([]any)
	if len(content) != 1 || content[0].(map[string]any)["kind"] != "faq" || asString(content[0].(map[string]any)["id"]) == "" {
		t.Fatalf("content = %v", content)
	}

	props := inertiaProps(t, client, "/find")
	raw, _ := json.Marshal(props)
	if !strings.Contains(string(raw), `"systemPages":{"home":"/","search":"/find"}`) {
		t.Errorf("cms.systemPages: %s", truncate(string(raw)))
	}
	if !strings.Contains(string(raw), `"layout":{"data"`) || !strings.Contains(string(raw), `"key":"promo"`) {
		t.Errorf("the page does not render in its layout: %s", truncate(string(raw)))
	}
}

// An editor renames a system page's slug in the admin: the page is still
// found by its key (cms.systemPages follows), and the old path answers a 301
// to the new one, as for any page.
func TestASystemPageSlugChangesInTheAdminWithARedirect(t *testing.T) {
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) {
			c.SystemPages = []cms.SystemPage{{Key: "search", Name: "Search", Slug: "cart"}}
		}, nil),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	client.Command("cms:install --skip-migrations").AssertSuccessful()
	id := int(column(t, client, "tbtop_pages", "id", "system_key", "search").(int64))
	panel := admintest.New(t, client.ActingAs(adminUser(t, client, "admin@example.com")).Client, "/admin")

	pageEditor(panel, id).AssertFieldEnabled("slug").Form("pageEditor").
		Fill(admintest.Bag{"slug": map[string]any{"en": "koszyk"}}).Submit().AssertHasNoErrors()

	client.Get("/cart").AssertStatus(301).AssertHeader("Location", "http://localhost/koszyk")
	raw, _ := json.Marshal(inertiaProps(t, client, "/koszyk"))
	if !strings.Contains(string(raw), `"search":"/koszyk"`) {
		t.Errorf("cms.systemPages does not follow the slug: %s", truncate(string(raw)))
	}
}

// The pages API (and so MCP and site.Pages) moves a system page's slug the
// same way; home and the error pages have no slug to send.
func TestASystemPageSlugChangesThroughTheAPI(t *testing.T) {
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) {
			c.SystemPages = []cms.SystemPage{{Key: "search", Name: "Search", Slug: "cart"}}
		}, nil),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	client.Command("cms:install --skip-migrations").AssertSuccessful()
	as := client.WithToken(issue(t, client, "ed@example.test", ""))
	id := column(t, client, "tbtop_pages", "id", "system_key", "search").(int64)
	slug := map[string]any{"translations": map[string]any{"en": map[string]any{"slug": "koszyk"}}}

	status(t, as.PatchJSON(fmt.Sprintf("%s/pages/%d", api, id), slug), 200)
	client.Get("/cart").AssertStatus(301).AssertHeader("Location", "http://localhost/koszyk")

	home := column(t, client, "tbtop_pages", "id", "system_key", "home").(int64)
	errs := status(t, as.PatchJSON(fmt.Sprintf("%s/pages/%d", api, home), slug), 422)["errors"].(map[string]any)
	if list, _ := errs["translations.en.slug"].([]any); len(list) == 0 || list[0] != "Home and the error pages have no slug to change." {
		t.Errorf("home slug: %v", errs)
	}
}
