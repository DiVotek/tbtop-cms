package tests

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/laraveltest"
)

var (
	firstPostLastmod = regexp.MustCompile(`<loc>http://localhost/blog/first-post</loc><lastmod>([^<]+)</lastmod>`)
	dateModified     = regexp.MustCompile(`dateModified\\?"\s*:\s*\\?"([^"\\]+)`)
)

// assertModified checks the first post's sitemap lastmod and its schema
// dateModified both say want.
func assertModified(t *testing.T, client *laraveltest.Client, step string, want time.Time) {
	t.Helper()
	at := want.UTC().Format("2006-01-02T15:04:05+00:00")
	if m := firstPostLastmod.FindStringSubmatch(client.Get("/sitemap-1.xml").AssertOK().Body); m == nil || m[1] != at {
		t.Errorf("%s: sitemap lastmod = %v, want %s", step, m, at)
	}
	if m := dateModified.FindStringSubmatch(client.Get("/blog/first-post").AssertOK().Body); m == nil || m[1] != at {
		t.Errorf("%s: dateModified = %v, want %s", step, m, at)
	}
}

// Search engines see a page change by its sitemap lastmod and its schema
// dateModified: a save in the admin, over the API or over MCP moves both.
func TestEveryEditMovesThePagesModifiedDate(t *testing.T) {
	client, panel := blogAdmin(t)
	bearer := issue(t, client, "agent@example.test", "")

	client.Travel(time.Hour)
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"heading": map[string]any{"en": "Edited"}}).Submit().AssertHasNoErrors()
	assertModified(t, client, "admin", client.Now())

	client.Travel(time.Hour)
	status(t, client.WithToken(bearer).PatchJSON(api+"/pages/11", map[string]any{"translations": map[string]any{"en": map[string]any{"heading": "Over the API"}}}), 200)
	assertModified(t, client, "api", client.Now())

	client.Travel(time.Hour)
	if _, isErr := toolCall(t, client, bearer, "cms.pages.update", map[string]any{"id": 11, "translations": map[string]any{"en": map[string]any{"heading": "Over MCP"}}}); isErr {
		t.Fatal("cms.pages.update refused")
	}
	assertModified(t, client, "mcp", client.Now())
}

// A page saved now and scheduled for tomorrow goes live tomorrow: from then
// it reports its publish time as its last change, never the earlier save.
func TestAScheduledPublishIsThePagesModifiedDate(t *testing.T) {
	client, panel := blogAdmin(t)
	publishAt := client.Now().UTC().Add(24 * time.Hour).Truncate(time.Minute)
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{
		"status": "published", "published_at": publishAt.Format("2006-01-02 15:04:05"),
	}).Submit().AssertHasNoErrors()

	client.Travel(48 * time.Hour)
	assertModified(t, client, "after the scheduled publish", publishAt)
}

// A save that changes nothing, in the admin or over the API, writes nothing:
// the page keeps its modified date and its version.
func TestASaveWithoutChangesKeepsThePagesModifiedDate(t *testing.T) {
	client, panel := blogAdmin(t)
	bearer := issue(t, client, "agent@example.test", "")
	// The first save in the editor stores the page the way the editor does.
	pageEditor(panel, 11).Form("pageEditor").Submit().AssertHasNoErrors()
	start := client.Now()
	version := column(t, client, "tbtop_pages", "lock_version", "id", 11)

	client.Travel(time.Hour)
	pageEditor(panel, 11).Form("pageEditor").Submit().AssertHasNoErrors()
	page := status(t, client.WithToken(bearer).GetJSON(api+"/pages/11"), 200)
	status(t, client.WithToken(bearer).PatchJSON(api+"/pages/11", map[string]any{
		"translations": map[string]any{"en": map[string]any{"name": page["translations"].(map[string]any)["en"].(map[string]any)["name"]}},
		"fields":       page["fields"],
	}), 200)
	assertModified(t, client, "unchanged", start)
	if got := column(t, client, "tbtop_pages", "lock_version", "id", 11); asJSON(got) != asJSON(version) {
		t.Errorf("lock_version %v, was %v", got, version)
	}

	// A new slug alone is a change: the page shows at a new address.
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"slug": map[string]any{"en": "renamed"}}).Submit().AssertHasNoErrors()
	if body := client.Get("/sitemap-1.xml").AssertOK().Body; !strings.Contains(body, "/blog/renamed</loc><lastmod>"+client.Now().UTC().Format("2006-01-02T15:04:05+00:00")) {
		t.Errorf("a renamed page keeps its old lastmod: %s", truncate(body))
	}
}

// A shared block shows on every page it is placed on: new data in it is a
// change to those pages. A page that does not place it keeps its date.
func TestASharedBlockEditMovesThePagesItIsOn(t *testing.T) {
	client := blogClient(t)
	bearer := issue(t, client, "agent@example.test", "")
	shared, _ := toolCall(t, client, bearer, "cms.sharedBlocks.save", map[string]any{"kind": "Hero", "name": "Sale banner",
		"data": map[string]any{"title": map[string]any{"en": "Sale"}}})
	if _, isErr := toolCall(t, client, bearer, "cms.pages.setBlocks", map[string]any{"id": 11, "blocks": []any{map[string]any{"shared": shared["id"]}}}); isErr {
		t.Fatal("placing the shared block refused")
	}
	placed := client.Now()
	other := column(t, client, "tbtop_pages", "updated_at", "id", 1)

	client.Travel(time.Hour)
	if _, isErr := toolCall(t, client, bearer, "cms.sharedBlocks.save", map[string]any{"id": shared["id"], "lock_version": 0, "name": "Renamed",
		"data": map[string]any{"title": map[string]any{"en": "Sale"}}}); isErr {
		t.Fatal("renaming the shared block refused")
	}
	assertModified(t, client, "a new name only", placed)

	client.Travel(time.Hour)
	if _, isErr := toolCall(t, client, bearer, "cms.sharedBlocks.save", map[string]any{"id": shared["id"], "lock_version": 1,
		"data": map[string]any{"title": map[string]any{"en": "Big sale"}}}); isErr {
		t.Fatal("updating the shared block refused")
	}
	assertModified(t, client, "new data", client.Now())
	if got := column(t, client, "tbtop_pages", "updated_at", "id", 1); asJSON(got) != asJSON(other) {
		t.Errorf("a page without the block moved: %v, was %v", got, other)
	}
}

// assertLastmods checks the first post and the blog listing it, in both
// languages, and the sitemap index, which carries the latest date of its pages.
func assertLastmods(t *testing.T, client *laraveltest.Client, step string, want map[string]time.Time) {
	t.Helper()
	lastmod := func(file, loc string) string {
		m := regexp.MustCompile(`<loc>http://localhost` + regexp.QuoteMeta(loc) + `</loc><lastmod>([^<]+)`).FindStringSubmatch(client.Get(file).AssertOK().Body)
		if m == nil {
			return "none"
		}

		return m[1]
	}
	var last time.Time
	for path, at := range want {
		if got := lastmod("/sitemap-1.xml", path); got != at.UTC().Format("2006-01-02T15:04:05+00:00") {
			t.Errorf("%s: lastmod of %s = %s, want %s", step, path, got, at.UTC())
		}
		if at.After(last) {
			last = at
		}
	}
	if got := lastmod("/sitemap.xml", "/sitemap-1.xml"); got != last.UTC().Format("2006-01-02T15:04:05+00:00") {
		t.Errorf("%s: the index says %s, want %s", step, got, last.UTC())
	}
}

// A page's date moves only in the language an edit changes, and its category's
// only when the edit changes what the list shows of it.
func TestAnEditMovesOnlyTheLanguageAndTheListItChanges(t *testing.T) {
	const post, postUk, list, listUk = "/blog/first-post", "/uk/bloh/pershyy-dopys", "/blog", "/uk/bloh"
	client := blogClient(t)
	bearer := issue(t, client, "agent@example.test", "")
	edit := func(id int, locale string, values map[string]any) {
		t.Helper()
		client.Travel(time.Hour)
		status(t, client.WithToken(bearer).PatchJSON(fmt.Sprintf("%s/pages/%d", api, id), map[string]any{"translations": map[string]any{locale: values}}), 200)
	}
	start := client.Now()
	want := map[string]time.Time{post: start, postUk: start, list: start, listUk: start}
	client.Travel(time.Hour)
	assertLastmods(t, client, "time alone", want)

	edit(11, "uk", map[string]any{"seo": map[string]any{"description": "Опис"}})
	want[postUk] = client.Now()
	assertLastmods(t, client, "uk SEO, not on the list", want)

	edit(11, "en", map[string]any{"summary": "A new summary"})
	want[post], want[list] = client.Now(), client.Now()
	assertLastmods(t, client, "en summary, on the list", want)

	edit(13, "uk", map[string]any{"name": "Чернетка"})
	assertLastmods(t, client, "a draft no list shows", want)

	client.Travel(time.Hour)
	status(t, client.WithToken(bearer).PostJSON(api+"/pages/13/publish", map[string]any{}), 200)
	want[list], want[listUk] = client.Now(), client.Now()
	assertLastmods(t, client, "a child published", want)

	client.Travel(time.Hour)
	set, _ := toolCall(t, client, bearer, "cms.pages.setBlocks", map[string]any{"id": 11, "blocks": []any{
		map[string]any{"kind": "Hero", "data": map[string]any{"title": map[string]any{"en": "Hello", "uk": "Привіт"}}}}})
	want[post], want[postUk] = client.Now(), client.Now()
	assertLastmods(t, client, "a block in both languages over MCP", want)

	client.Travel(time.Hour)
	if _, isErr := toolCall(t, client, bearer, "cms.pages.updateBlock", map[string]any{"id": 11, "block": set["blocks"].([]any)[0].(map[string]any)["id"],
		"data": map[string]any{"title": map[string]any{"uk": "Вітаємо"}}}); isErr {
		t.Fatal("cms.pages.updateBlock refused")
	}
	want[postUk] = client.Now()
	assertLastmods(t, client, "one block's uk title over MCP", want)
}
