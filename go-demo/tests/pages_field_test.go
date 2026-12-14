package tests

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/laraveltest"
)

const relatedID = "01JRELATED0000000000000001"

// blogEditor is the blog's home page with a Related block, open in the editor.
func blogEditor(t *testing.T) (*laraveltest.Client, *admintest.Page) {
	t.Helper()
	client := newClient(t)
	seedScenario(t, client, "blog")
	setContent(t, client, 1, block(relatedID, "related", map[string]any{"articles": []any{"11"}}))
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))

	return client, admintest.New(t, client.Client, "/admin").Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).AssertOK()
}

func create(t *testing.T, client *laraveltest.Client, page *admintest.Page, name string) (int, map[string]any) {
	t.Helper()
	res := client.WithHeader("Accept", "application/json").PostJSON(page.URL("selectCreate", "block_"+relatedID+"_articles"), map[string]any{"name": name})
	var out map[string]any
	_ = json.Unmarshal([]byte(res.Body), &out)

	return res.Status, out
}

// Item 78: PagesOf offers only articles, PagesMax caps the pick at three, and
// PagesCreatable makes a published article next to the others from a name.
func TestAPagesFieldOffersItsTypeCapsThePickAndCreatesAPage(t *testing.T) {
	client, page := blogEditor(t)
	labels := optionLabels(t, client, page.URL("selectOptions", "block_"+relatedID+"_articles"), map[string]any{"search": ""})
	for _, l := range labels {
		if l == "Blog" || l == "Home" {
			t.Fatalf("a non-article is offered: %v", labels)
		}
	}

	status, made := create(t, client, page, "Third post")
	if status != 200 || made["label"] != "Third post" {
		t.Fatalf("create = %d %v", status, made)
	}
	if got := column(t, client, "tbtop_pages", "status", "id", made["value"]); got != "published" {
		t.Errorf("status = %v", got)
	}
	if got := column(t, client, "tbtop_pages", "parent_id", "id", made["value"]); got != int64(10) {
		t.Errorf("parent = %v, want the blog", got)
	}
	// the same name (any case) picks that page instead of a second one.
	if _, again := create(t, client, page, "third POST"); again["value"] != made["value"] {
		t.Errorf("a second page for the same name: %v vs %v", again, made)
	}

	page.Form("pageEditor").Fill(admintest.Bag{"block_" + relatedID + "_articles": []any{"11", "12", "14", made["value"]}}).
		Submit().AssertHasErrors("block_" + relatedID + "_articles")
	page.Form("pageEditor").Fill(admintest.Bag{"block_" + relatedID + "_articles": []any{"11", "12", made["value"]}}).
		Submit().AssertHasNoErrors()
}

// A pages field searches pages by name (drafts too), labels stored ids, and
// refuses an id that is no page.
func TestThePagesFieldSearchesPagesAndRefusesUnknownIds(t *testing.T) {
	client, panel := blogAdmin(t)
	insertEntry(t, client, "reviews", "published", 1, map[string]any{"author": "Ada"})
	editor := panel.Page("cms/collections/{collection}/{entry}/edit", admintest.Params{"collection": "reviews", "entry": 1}).AssertOK()
	options := editor.URL("selectOptions", "services")

	got := status(t, client.PostJSON(options, map[string]any{"search": "POST"}), 200)
	if asJSON(got["options"]) != `[{"label":"First post","value":"11"},{"label":"Second post","value":"12"},{"label":"Draft post","value":"13"},{"label":"Future post","value":"14"}]` {
		t.Errorf("search = %v", got)
	}
	got = status(t, client.PostJSON(options, map[string]any{"search": "блог"}), 200)
	if asJSON(got["options"]) != `[]` {
		t.Errorf("a uk name matched in the en search: %v", got)
	}
	got = status(t, client.PostJSON(options, map[string]any{"values": []any{"12", "10"}}), 200)
	if asJSON(got["options"]) != `[{"label":"Second post","value":"12"},{"label":"Blog","value":"10"}]` {
		t.Errorf("labels = %v", got)
	}

	editor.Form("entryEditor").Fill(admintest.Bag{"services": []any{"12", "999"}}).Submit().
		AssertHasErrors("services.1")
	editor.Form("entryEditor").Fill(admintest.Bag{"services": []any{"12", "10"}}).Submit().AssertHasNoErrors()
	if got := column(t, client, "tbtop_entries", "data", "id", 1).(map[string]any); asJSON(got["services"]) != `["12","10"]` {
		t.Errorf("services = %v", got["services"])
	}
}

// A link field (here in the shell's header links repeater) gets the page
// search endpoint, which answers the relation-search protocol to admins.
func TestTheLinkFieldSearchesPages(t *testing.T) {
	client, panel := landingAdmin(t)
	page := panel.Page("cms/layouts/{layout}", admintest.Params{"layout": "shell"}).AssertOK()
	if !strings.Contains(page.Response().Body, `"searchEndpoint":"/admin/link/page-search"`) {
		t.Fatalf("the link field has no search endpoint")
	}

	got := status(t, client.PostJSON("/admin/link/page-search", map[string]any{"search": "about"}), 200)
	if asJSON(got["options"]) != `[{"label":"About us","names":{"en":"About us","uk":"Про нас"},"value":"1"}]` {
		t.Errorf("search = %v", got)
	}
	got = status(t, client.PostJSON("/admin/link/page-search", map[string]any{"value": "1"}), 200)
	if asJSON(got["option"]) != `{"label":"About us","names":{"en":"About us","uk":"Про нас"},"value":"1"}` {
		t.Errorf("by value = %v", got)
	}
	got = status(t, client.PostJSON("/admin/link/page-search", map[string]any{"value": "2"}), 200)
	if got["option"] != nil {
		t.Errorf("an unknown page = %v", got)
	}
	if res := newClient(t).PostJSON("/admin/link/page-search", map[string]any{"search": ""}); res.Status == 200 {
		t.Errorf("a guest searched pages")
	}

	page.Form("layoutFields").Fill(admintest.Bag{"header_links": []any{map[string]any{"link": map[string]any{"type": "page", "page": "9"}}}}).
		Submit().AssertHasErrors()
	page.Form("layoutFields").Fill(admintest.Bag{"header_links": []any{map[string]any{"link": map[string]any{"type": "page", "page": "1"}}}}).
		Submit().AssertHasNoErrors()
}
