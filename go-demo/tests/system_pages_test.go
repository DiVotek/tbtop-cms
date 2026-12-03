package tests

import (
	"encoding/json"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// A host's system page is created by cms:install with its slug and blocks,
// renders in its own layout and reaches the site in cms.systemPages, as PHP
// tbtop-cms.pages.system.
func TestAHostSystemPage(t *testing.T) {
	client := laraveltest.New(t,
		bootstrap.OptionsWith(func(c *cms.Config) {
			c.SystemPages = []cms.SystemPage{
				{Key: "search", Name: "Search", Slug: "find", Layout: "promo", Content: []map[string]any{{"kind": "faq"}}},
				{Key: "error_4xx", Name: "Lost"},
			}
		}, nil),
		laraveltest.Env(map[string]string{
			"APP_ENV": "testing", "DATABASE_URL": "sqlite:storage/testing.sqlite", "APP_URL": "http://localhost",
			"APP_DEBUG": "false", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory",
		}),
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
