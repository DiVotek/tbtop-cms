package tests

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// promo is a page type with default blocks.
type promo struct{}

func (promo) Key() string                  { return "promo" }
func (promo) Fields(*admin.S) []admin.Node { return nil }
func (promo) Template(*cms.PageRow) []map[string]any {
	return []map[string]any{{"kind": "faq", "data": map[string]any{"heading": map[string]any{"en": "Questions"}}}}
}

// A page type's Template is a new page's content, each block with a fresh id,
// and what a page whose content is null renders (PHP template()).
func TestANewPageStartsWithItsTypesTemplate(t *testing.T) {
	client := laraveltest.New(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.PageTypes = append(c.PageTypes, promo{}) }, nil),
		laraveltest.Env(map[string]string{
			"APP_ENV": "testing", "DATABASE_URL": "sqlite:storage/testing.sqlite", "APP_URL": "http://localhost",
			"APP_DEBUG": "false", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory",
		}),
		laraveltest.RefreshDatabase,
	)
	var input goldenInput
	readJSON(t, fixtures+"/blog/input.json", &input)
	now, _ := time.Parse(time.RFC3339, input.Now)
	client.TravelTo(now)
	seed(t, client, input)
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))
	panel := admintest.New(t, client.Client, "/admin")

	panel.Page("cms/pages").OpenAction("pageCreate").Fill(admintest.Bag{
		"name": map[string]any{"en": "Spring sale"}, "slug": map[string]any{"en": "spring-sale"}, "type": "promo",
	}).CallAction("pageCreateSave").AssertNotified("Page created")
	content := column(t, client, "tbtop_pages", "content", "id", 15).([]any)
	if len(content) != 1 {
		t.Fatalf("content = %v", content)
	}
	block := content[0].(map[string]any)
	if block["kind"] != "faq" || block["active"] != true || len(asString(block["id"])) < 20 {
		t.Errorf("block = %v", block)
	}

	if _, err := db.Table("tbtop_pages").WhereEq("id", 15).Update(client.Context(), db.Values{"content": nil, "status": "published", "published_at": "2026-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}
	elements := inertiaProps(t, client, "/spring-sale")["render"].(map[string]any)["elements"].(map[string]any)
	raw, _ := json.Marshal(elements)
	if _, ok := elements["template-0"]; !ok {
		t.Errorf("the null content does not render the template: %s", raw)
	}
}

func asString(v any) string { s, _ := v.(string); return s }
