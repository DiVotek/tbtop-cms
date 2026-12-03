package tests

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/laraveltest"
)

const relatedID = "01JRELATED0000000000000001"

// blogEditor is the blog's home page with a Related block, open in the editor.
func blogEditor(t *testing.T) (*laraveltest.Client, *admintest.Page) {
	t.Helper()
	var input goldenInput
	readJSON(t, fixtures+"/blog/input.json", &input)
	at, _ := time.Parse(time.RFC3339, input.Now)
	client := newClient(t)
	client.TravelTo(at)
	seed(t, client, input)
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
