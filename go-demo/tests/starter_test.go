package tests

import (
	"encoding/json"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/laraveltest"
)

func starterOf(t *testing.T, client *laraveltest.Client, id int, typ string) []any {
	t.Helper()
	raw := column(t, client, "tbtop_pages", "starter_blocks", "id", id)
	var all map[string]any
	switch v := raw.(type) {
	case map[string]any:
		all = v
	case string:
		_ = json.Unmarshal([]byte(v), &all)
	}
	list, _ := all[typ].([]any)

	return list
}

func kindsOf(content []any) []string {
	var out []string
	for _, raw := range content {
		out = append(out, raw.(map[string]any)["kind"].(string))
	}

	return out
}

// A category's starter shapes its new articles, and Apply syncs it onto the
// articles it already has: new elements arrive inactive and empty, the
// blocks the page added itself stay.
func TestAStarterShapesNewAndExistingArticles(t *testing.T) {
	client, panel := blogAdmin(t)
	edit := func() *admintest.Page { return pageEditor(panel, 10) }
	edit().CallAction("pageStarterBlockAdd_article_faq").AssertNotified("Block added to the starter")
	edit().CallAction("pageStarterBlockAdd_article_callback").AssertNotified("Block added to the starter")
	faq := starterOf(t, client, 10, "article")[0].(map[string]any)["id"].(string)
	edit().CallAction("pageStarterBlockMoveDown_article_" + faq).AssertNotified("Starter block order saved")
	if got := starterOf(t, client, 10, "article"); len(got) != 2 || got[1].(map[string]any)["id"] != faq {
		t.Fatalf("starter = %v", got)
	}

	panel.Page("cms/pages").OpenAction("pageCreate").Fill(admintest.Bag{
		"name": map[string]any{"en": "New post"}, "slug": map[string]any{"en": "new-post"}, "type": "article", "parent_id": "10",
	}).CallAction("pageCreateSave").AssertNotified("Page created")
	content := column(t, client, "tbtop_pages", "content", "id", 15).([]any)
	if kinds := kindsOf(content); len(kinds) != 2 || kinds[0] != "callback" || kinds[1] != "faq" {
		t.Fatalf("a new article's blocks = %v", content)
	}
	if block := content[1].(map[string]any); block["tpl_id"] != faq || block["active"] != true {
		t.Errorf("a starter block = %v", block)
	}

	stored, _ := column(t, client, "tbtop_pages", "content", "id", 11).([]any)
	before := len(stored)
	edit().CallAction("pageStarterBlocksApply_article").AssertNotified("Starter blocks applied to 5 pages")
	content = column(t, client, "tbtop_pages", "content", "id", 11).([]any)
	if len(content) != before+2 || content[0].(map[string]any)["active"] != false || content[1].(map[string]any)["tpl_id"] != faq {
		t.Errorf("an existing article after Apply = %v", content)
	}
	if got := column(t, client, "tbtop_pages", "content", "id", 15).([]any); len(got) != 2 {
		t.Errorf("Apply must leave a page's starter blocks alone: %v", got)
	}

	edit().CallAction("pageStarterBlockRemove_article_" + faq).AssertNotified("Block removed")
	edit().CallAction("pageStarterBlocksApply_article").AssertNotified("Starter blocks applied to 5 pages")
	if kinds := kindsOf(column(t, client, "tbtop_pages", "content", "id", 15).([]any)); len(kinds) != 1 || kinds[0] != "callback" {
		t.Errorf("a block the starter dropped must go: %v", kinds)
	}
}

// The API shows a category's starters, read-only, so an agent knows what a
// new page there starts with; an article has none.
func TestTheAPIShowsACategorysStarter(t *testing.T) {
	client, panel := blogAdmin(t)
	pageEditor(panel, 10).CallAction("pageStarterBlockAdd_article_faq").AssertNotified("Block added to the starter")
	id := starterOf(t, client, 10, "article")[0].(map[string]any)["id"]
	as := client.WithToken(goldenToken)
	got := status(t, as.GetJSON(api+"/pages/10"), 200)
	want := `{"article":[{"id":"` + id.(string) + `","kind":"faq"}],"category":[]}`
	if asJSON(got["starter_blocks"]) != want {
		t.Errorf("starter_blocks = %s, want %s", asJSON(got["starter_blocks"]), want)
	}
	if _, has := status(t, as.GetJSON(api+"/pages/11"), 200)["starter_blocks"]; has {
		t.Error("an article carries starter_blocks")
	}
	if got := status(t, as.PatchJSON(api+"/pages/10", map[string]any{"starter_blocks": map[string]any{}}), 422); asJSON(got["errors"]) == "" {
		t.Errorf("a write of starter_blocks = %v", got)
	}
}
