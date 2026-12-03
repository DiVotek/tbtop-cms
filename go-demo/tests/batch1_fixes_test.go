package tests

import (
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
)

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

// The header carries the bell, the inbox with its unread count, the
// view-site link and the profile menu, as PHP CmsChrome.
func TestTheHeaderHasTheBellAndTheInbox(t *testing.T) {
	client, panel := landingAdmin(t)
	insertSubmission(t, client, 1, `{"name":"Ada"}`, "1")
	body := panel.Page("cms/pages").AssertOK().Response().Body
	for _, want := range []string{`"kind":"notifications"`, `"name":"inbox"`, `"/admin/cms/submissions"`, `"name":"view-site"`, `"kind":"userMenu"`} {
		if !strings.Contains(body, want) {
			t.Errorf("header lacks %s", want)
		}
	}
}

// A 404 row shows Ignore while active and Unignore once ignored, whatever
// the driver reads the flag as (SQLite reads 0/1).
func TestA404RowOffersOnlyTheActionThatChangesIt(t *testing.T) {
	client, panel := landingAdmin(t)
	client.Get("/gone").AssertStatus(404)
	page := panel.Page("cms/not-found").AssertOK()
	hidden := func(action string, row admintest.Bag) bool {
		cond, ok := findHiddenIf(page.Response().JSON, action)
		if !ok {
			t.Fatalf("no hiddenIf on %s", action)
		}

		return evalCond(cond, row)
	}
	active := page.Table("cms_not_found").Fetch().Rows()
	if len(active) != 1 || hidden("notFoundIgnore", active[0]) || !hidden("notFoundUnignore", active[0]) {
		t.Errorf("an active row: ignore hidden %v, unignore hidden %v", hidden("notFoundIgnore", active[0]), hidden("notFoundUnignore", active[0]))
	}
	page.Table("cms_not_found").CallRowAction("notFoundIgnore", 1).AssertNotified("Marked as ignored")
	ignored := panel.Page("cms/not-found").Table("cms_not_found").Tab("ignored").Fetch().Rows()
	if len(ignored) != 1 || !hidden("notFoundIgnore", ignored[0]) || hidden("notFoundUnignore", ignored[0]) {
		t.Errorf("an ignored row (%v): ignore hidden %v, unignore hidden %v", ignored, hidden("notFoundIgnore", ignored[0]), hidden("notFoundUnignore", ignored[0]))
	}
}

// findHiddenIf is the hiddenIf of the node named name in a page tree.
func findHiddenIf(tree any, name string) (map[string]any, bool) {
	switch v := tree.(type) {
	case map[string]any:
		if v["name"] == name {
			for _, holder := range []any{v, v["meta"], v["options"]} {
				if m, ok := holder.(map[string]any); ok {
					if cond, ok := m["hiddenIf"].(map[string]any); ok {
						return cond, true
					}
				}
			}
		}
		for _, child := range v {
			if cond, ok := findHiddenIf(child, name); ok {
				return cond, true
			}
		}
	case []any:
		for _, child := range v {
			if cond, ok := findHiddenIf(child, name); ok {
				return cond, true
			}
		}
	}

	return nil, false
}

// evalCond evaluates eq, truthy and not as the client does (JS semantics).
func evalCond(cond map[string]any, row admintest.Bag) bool {
	switch cond["op"] {
	case "not":
		return !evalCond(cond["cond"].(map[string]any), row)
	case "truthy":
		switch v := row[cond["field"].(string)].(type) {
		case nil:
			return false
		case bool:
			return v
		case float64:
			return v != 0
		case string:
			return v != ""
		}

		return true
	case "eq":
		return row[cond["field"].(string)] == cond["value"]
	}

	return false
}
