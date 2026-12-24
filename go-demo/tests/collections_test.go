package tests

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
)

func insertEntry(t *testing.T, client *laraveltest.Client, collection, status string, order int, data map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(data)
	title, _ := data["author"].(string)
	if err := db.Table("tbtop_entries").Insert(client.Context(), db.Values{
		"collection": collection, "data": string(raw), "title": title, "status": status,
		"sort_order": order, "lock_version": 0, "created_at": "2026-01-01 00:00:00", "updated_at": "2026-01-01 00:00:00",
	}); err != nil {
		t.Fatal(err)
	}
}

// placeTestimonials adds a testimonials block with value to the about page.
func placeTestimonials(t *testing.T, client *laraveltest.Client, value any) {
	t.Helper()
	content := column(t, client, "tbtop_pages", "content", "id", 1).([]any)
	content = append(content[:2], map[string]any{
		"id": "t1", "kind": "testimonials", "active": true,
		"data": map[string]any{"heading": map[string]any{"en": "Said about us"}, "reviews": value},
	})
	raw, _ := json.Marshal(content)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(client.Context(), db.Values{"content": string(raw)}); err != nil {
		t.Fatal(err)
	}
}

func inertiaProps(t *testing.T, client *laraveltest.Client, uri string) map[string]any {
	t.Helper()
	res := client.WithHeader("X-Inertia", "true").Get(uri)
	if version := res.Header.Get("X-Inertia-Version"); res.Status == http.StatusConflict && version != "" {
		// The admin's client has its own version: visit as the loaded bundle does.
		res = client.WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", version).Get(uri)
	}
	var page struct {
		Props map[string]any `json:"props"`
	}
	if err := json.Unmarshal([]byte(res.Body), &page); err != nil {
		t.Fatalf("%s: not JSON (%d): %s", uri, res.Status, truncate(res.Body))
	}

	return page.Props
}

func pickedAuthors(t *testing.T, client *laraveltest.Client) []string {
	t.Helper()
	elements := inertiaProps(t, client, "/about-us")["render"].(map[string]any)["elements"].(map[string]any)
	block, ok := elements["t1"].(map[string]any)
	if !ok {
		t.Fatalf("no testimonials block: %v", elements)
	}
	authors := []string{}
	for _, e := range block["props"].(map[string]any)["reviews"].([]any) {
		authors = append(authors, e.(map[string]any)["author"].(string))
	}

	return authors
}

// A block's collection field lists the published entries by the mode the
// editor picked; drafts never reach the site.
func TestACollectionFieldPicksEntriesByMode(t *testing.T) {
	client, _ := landingAdmin(t)
	insertEntry(t, client, "reviews", "published", 1, map[string]any{"author": "Ada", "quote": map[string]any{"en": "Fast"}, "services": []any{"1"}})
	insertEntry(t, client, "reviews", "draft", 2, map[string]any{"author": "Bob"})
	insertEntry(t, client, "reviews", "published", 3, map[string]any{"author": "Cy"})
	insertEntry(t, client, "reviews", "published", 4, map[string]any{"author": "Di", "services": []any{"1"}})

	for _, c := range []struct {
		value any
		want  string
	}{
		{map[string]any{"mode": "all"}, "Ada,Cy,Di"},
		{nil, "Ada,Cy,Di"},
		{map[string]any{"mode": "latest", "limit": 2}, "Di,Cy"},
		{map[string]any{"mode": "related"}, "Ada,Di"},
		{map[string]any{"mode": "manual", "ids": []any{"4", "2", "1"}}, "Di,Ada"},
		{map[string]any{"mode": "nope"}, "Ada,Cy,Di"},
	} {
		placeTestimonials(t, client, c.value)
		if got := strings.Join(pickedAuthors(t, client), ","); got != c.want {
			t.Errorf("%v: %s, want %s", c.value, got, c.want)
		}
	}
}

// Entries are created in a modal, edited with a lock and deleted from the table.
func TestAnEntryIsCreatedEditedWithALockAndDeleted(t *testing.T) {
	client, panel := landingAdmin(t)
	list := panel.Page("cms/collections").AssertOK()
	list.OpenAction("entryCreate_reviews").
		Fill(admintest.Bag{"author": "Ada", "quote": map[string]any{"en": "Great", "uk": "Чудово"}, "status": "published"}).
		CallAction("entryCreateSave_reviews").AssertModalClosed().AssertRedirect("/admin/cms/collections/reviews/1/edit")
	if got := column(t, client, "tbtop_entries", "title", "id", 1); got != "Ada" {
		t.Errorf("title = %v", got)
	}

	editor := panel.Page("cms/collections/{collection}/{entry}/edit", admintest.Params{"collection": "reviews", "entry": 1}).AssertOK()
	editor.Form("entryEditor").Fill(admintest.Bag{"author": "Ada L.", "status": "draft"}).Submit().AssertHasNoErrors().AssertNotified("Saved")
	if got := column(t, client, "tbtop_entries", "status", "id", 1); got != "draft" {
		t.Errorf("status = %v", got)
	}
	if got := column(t, client, "tbtop_entries", "data", "id", 1).(map[string]any); got["author"] != "Ada L." || got["quote"].(map[string]any)["uk"] != "Чудово" {
		t.Errorf("data = %v", got)
	}
	editor.Form("entryEditor").Fill(admintest.Bag{"author": "Stale"}).Submit().
		AssertNotified("This entry was changed by someone else while you were editing, so your unsaved edits were not applied — the form now shows the latest version.", "error")
	panel.Page("cms/collections/{collection}/{entry}/edit", admintest.Params{"collection": "phones", "entry": 1}).AssertStatus(404)

	panel.Page("cms/collections").Table("entries_reviews").OpenRowAction("entries_reviewsDelete", 1).CallAction("entries_reviewsDeleteConfirm").AssertNotified("Entry deleted")
	panel.Page("cms/collections/{collection}/{entry}/edit", admintest.Params{"collection": "reviews", "entry": 1}).AssertStatus(404)
}

// A deleted entry leaves the site, the lists and the picker's search, keeps
// its place in a page's pick, and comes back from the trash as it was; only
// a trashed one is deleted for good, and only through its own collection.
func TestADeletedEntryIsRestoredOrDeletedForGood(t *testing.T) {
	client, panel := landingAdmin(t)
	for i, name := range []string{"Ada", "Bo", "Cy"} {
		insertEntry(t, client, "reviews", "published", i+1, map[string]any{"author": name})
	}
	placeTestimonials(t, client, map[string]any{"mode": "manual", "ids": []any{"2", "1"}})
	authors := func(want string) {
		t.Helper()
		if got := strings.Join(pickedAuthors(t, client), ","); got != want {
			t.Errorf("the site shows %s, want %s", got, want)
		}
	}
	table := func() *admintest.Table { return panel.Page("cms/collections").AssertOK().Table("entries_reviews") }
	trash := func() *admintest.Table { return table().Tab("deleted") }
	authors("Bo,Ada")

	table().OpenRowAction("entries_reviewsDelete", 2).CallAction("entries_reviewsDeleteConfirm").AssertNotified("Entry deleted")
	authors("Ada")
	if got := status(t, client.PostJSON("/admin/entry-search", map[string]any{"collection": "reviews", "search": "Bo"}), 200); asJSON(got["options"]) != `[]` {
		t.Errorf("the search offers a trashed entry: %v", got)
	}
	if got := status(t, client.PostJSON("/admin/entry-search", map[string]any{"collection": "reviews", "ids": []any{2}}), 200); asJSON(got["options"]) != `[{"deleted":true,"draft":false,"label":"Bo","value":"2"}]` {
		t.Errorf("a trashed pick = %v", got)
	}
	panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).Form("pageEditor").
		Fill(admintest.Bag{"block_t1_reviews": map[string]any{"mode": "manual", "ids": []any{"2", "1"}}}).Submit().AssertHasNoErrors()

	trash().CallRowAction("entries_reviewsRestore", 2).AssertNotified("Entry restored")
	authors("Bo,Ada")
	if at := column(t, client, "tbtop_entries", "deleted_at", "id", 2); at != nil {
		t.Errorf("deleted_at = %v after a restore", at)
	}

	// A live entry is not deleted for good, nor one of another collection.
	table().OpenRowAction("entries_reviewsForceDelete", 2).CallAction("entries_reviewsForceDeleteConfirm").AssertStatus(404)
	table().OpenRowAction("entries_reviewsDelete", 2).CallAction("entries_reviewsDeleteConfirm").AssertNotified("Entry deleted")
	trash().OpenRowAction("entries_reviewsForceDelete", 2).CallAction("entries_reviewsForceDeleteConfirm").AssertNotified("Entry deleted permanently")
	if n, _ := db.Table("tbtop_entries").WhereEq("id", 2).Count(client.Context()); n != 0 {
		t.Error("the entry is still there after a delete for good")
	}
	authors("Ada")

	events, err := db.Table("activity_log").WhereEq("subject_type", "entry").OrderBy("id").Pluck[string](client.Context(), "event")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(events, ","); got != "deleted,restored,deleted,force_deleted" {
		t.Errorf("the audit log = %s", got)
	}
}

// The picker searches a collection's entries, drafts marked, and labels
// stored ids; a pick of an id outside the collection is refused on save.
func TestThePickerSearchesAndAForeignIdIsRefused(t *testing.T) {
	client, panel := landingAdmin(t)
	insertEntry(t, client, "reviews", "published", 1, map[string]any{"author": "Ada"})
	insertEntry(t, client, "reviews", "draft", 2, map[string]any{"author": "Adam"})
	insertEntry(t, client, "phones", "published", 1, map[string]any{"number": "+380 44 000 00 00"})

	got := status(t, client.PostJSON("/admin/entry-search", map[string]any{"collection": "reviews", "search": "ADA"}), 200)
	if asJSON(got["options"]) != `[{"deleted":false,"draft":false,"label":"Ada","value":"1"},{"deleted":false,"draft":true,"label":"Adam","value":"2"}]` {
		t.Errorf("search = %v", got)
	}
	insertEntry(t, client, "reviews", "published", 3, map[string]any{"author": "Олена 50%"})
	insertEntry(t, client, "reviews", "published", 4, map[string]any{"author": "Олена 500"})
	got = status(t, client.PostJSON("/admin/entry-search", map[string]any{"collection": "reviews", "search": "Олена 50%"}), 200)
	if asJSON(got["options"]) != `[{"deleted":false,"draft":false,"label":"Олена 50%","value":"4"}]` {
		t.Errorf("a literal %% = %v", got)
	}
	got = status(t, client.PostJSON("/admin/entry-search", map[string]any{"collection": "reviews", "ids": []any{2, "3", 1}}), 200)
	if asJSON(got["options"]) != `[{"deleted":false,"draft":true,"label":"Adam","value":"2"},{"deleted":false,"draft":false,"label":"Ada","value":"1"}]` {
		t.Errorf("by ids = %v", got)
	}
	if res := newClient(t).PostJSON("/admin/entry-search", map[string]any{"collection": "reviews"}); res.Status == 200 {
		t.Errorf("a guest searched entries")
	}

	placeTestimonials(t, client, map[string]any{"mode": "all"})
	editor := panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).AssertOK()
	// The picker in the editor carries its options, set on the cms's own field kind.
	body := editor.Response().Body
	for _, want := range []string{`"kind":"collection"`, `"label":"Reviews"`, `"collection":"reviews"`, `"searchEndpoint":"/admin/entry-search"`, `"cap":6`} {
		if !strings.Contains(body, want) {
			t.Errorf("the editor's picker lacks %s", want)
		}
	}
	editor.Form("pageEditor").Fill(admintest.Bag{"block_t1_reviews": map[string]any{"mode": "manual", "ids": []any{"3"}}}).
		Submit().AssertHasErrors("block_t1_reviews")
	editor.Form("pageEditor").Fill(admintest.Bag{"block_t1_reviews": map[string]any{"mode": "manual", "ids": []any{"2", "1"}}}).
		Submit().AssertHasNoErrors()
}

// The built-in phones, emails and socials feed cms.settings, the identity
// and the contact lines of llms.txt.
func TestContactsComeFromTheBuiltInCollections(t *testing.T) {
	client := blogClient(t)
	insertEntry(t, client, "phones", "published", 1, map[string]any{"number": "+380 44 000 00 00"})
	insertEntry(t, client, "phones", "draft", 2, map[string]any{"number": "+380 44 999 99 99"})
	insertEntry(t, client, "emails", "published", 1, map[string]any{"address": "hello@example.com"})
	insertEntry(t, client, "socials", "published", 1, map[string]any{"name": "Telegram", "label": "TG", "href": "https://t.me/acme"})

	settings := inertiaProps(t, client, "/blog/first-post")["cms"].(map[string]any)["settings"].(map[string]any)
	if asJSON(settings["site.contacts.phones"]) != `[{"number":"+380 44 000 00 00"}]` ||
		asJSON(settings["site.contacts.socials"]) != `[{"href":"https://t.me/acme","label":"TG","name":"Telegram"}]` {
		t.Errorf("settings = %v", settings)
	}
	if body := client.Get("/llms.txt").Body; !strings.Contains(body, "- Phone: +380 44 000 00 00\n- Email: hello@example.com\n- TG: https://t.me/acme") {
		t.Errorf("llms.txt:\n%s", body)
	}
}

// An empty create modal is refused: the entry's rules run before anything is stored.
func TestAnEmptyEntryCreateIsRefused(t *testing.T) {
	client, panel := landingAdmin(t)
	panel.Page("cms/collections").AssertOK().
		OpenAction("entryCreate_reviews").Fill(admintest.Bag{"author": nil}).
		CallAction("entryCreateSave_reviews").AssertHasErrors("author")
	if n, err := db.Table("tbtop_entries").Count(client.Context()); err != nil || n != 0 {
		t.Errorf("entries = %d (%v), want 0", n, err)
	}
}
