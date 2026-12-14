package tests

import (
	"strings"
	"testing"
)

// A PATCH changes a page's subtype (and with it the type fields it takes)
// and its indexing.
func TestAPatchChangesSubtypeAndIndexing(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	page := status(t, as.PatchJSON(api+"/pages/11", map[string]any{
		"subtype": "service", "fields": map[string]any{"price": "100 EUR"}, "is_indexable": false,
	}), 200)
	if page["subtype"] != "service" || page["is_indexable"] != false {
		t.Errorf("page = subtype %v, is_indexable %v", page["subtype"], page["is_indexable"])
	}
	if got := column(t, client, "tbtop_pages", "subtype", "id", 11); got != "service" {
		t.Errorf("stored subtype = %v", got)
	}
	if got := asJSON(column(t, client, "tbtop_pages", "fields", "id", 11)); !strings.Contains(got, "100 EUR") {
		t.Errorf("stored fields = %v", got)
	}
	got := status(t, as.PatchJSON(api+"/pages/11", map[string]any{"subtype": "nope", "is_indexable": "no"}), 422)
	errs := asJSON(got["errors"])
	for _, want := range []string{`"subtype":["nope is not a subtype of article."]`, `"is_indexable":["The is indexable field must be true or false."]`} {
		if !strings.Contains(errs, want) {
			t.Errorf("errors = %s, want %s", errs, want)
		}
	}
	page = status(t, as.PatchJSON(api+"/pages/11", map[string]any{"subtype": nil}), 200)
	if page["subtype"] != nil {
		t.Errorf("subtype after null = %v", page["subtype"])
	}
}

// A new parent_id moves the page and its URLs; the tree's rules hold, a
// cycle is refused, and an article moved to the top becomes a page.
func TestAPatchMovesAPageWhereTheTreeAllows(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	news := status(t, as.PostJSON(api+"/pages", map[string]any{
		"type": "category", "translations": map[string]any{"en": map[string]any{"name": "News"}},
	}), 201)
	newsID := news["id"]
	sub := status(t, as.PostJSON(api+"/pages", map[string]any{
		"type": "category", "parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": "Archive"}},
	}), 201)

	page := status(t, as.PatchJSON(api+"/pages/11", map[string]any{"parent_id": newsID}), 200)
	if url := page["url"].(map[string]any)["en"]; url != "http://localhost/news/first-post" {
		t.Errorf("moved url = %v", url)
	}
	if res := client.Get("/news/first-post"); res.Status != 200 {
		t.Errorf("the moved page answers %d", res.Status)
	}

	for _, c := range []struct {
		id     string
		parent any
		want   string
	}{
		{"10", sub["id"], "under itself or one of its descendants"},
		{"10", 12, "cannot contain"},
		{"1", newsID, "A system page keeps its place"},
		{"12", "x", "must be an integer"},
	} {
		got := status(t, as.PatchJSON(api+"/pages/"+c.id, map[string]any{"parent_id": c.parent}), 422)
		if msg := asJSON(got["errors"]); !strings.Contains(msg, c.want) {
			t.Errorf("page %s under %v: %s, want %q", c.id, c.parent, msg, c.want)
		}
	}

	page = status(t, as.PatchJSON(api+"/pages/12", map[string]any{"parent_id": nil}), 200)
	if page["type"] != "page" || page["parent_id"] != nil {
		t.Errorf("an article at the top = type %v, parent %v", page["type"], page["parent_id"])
	}
}
