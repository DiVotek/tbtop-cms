package tests

import (
	"regexp"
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
	if _, isErr := toolCall(t, client, bearer, "cms_update_page", map[string]any{"id": 11, "translations": map[string]any{"en": map[string]any{"heading": "Over MCP"}}}); isErr {
		t.Fatal("cms_update_page refused")
	}
	assertModified(t, client, "mcp", client.Now())
}

// A page saved now and scheduled for tomorrow goes live tomorrow: from then
// it reports its publish time as its last change, never the earlier save.
func TestAScheduledPublishIsThePagesModifiedDate(t *testing.T) {
	client, panel := blogAdmin(t)
	publishAt := client.Now().Add(24 * time.Hour).Truncate(time.Minute)
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{
		"status": "published", "published_at": publishAt.Format("2006-01-02 15:04:05"),
	}).Submit().AssertHasNoErrors()

	client.Travel(48 * time.Hour)
	assertModified(t, client, "after the scheduled publish", publishAt)
}
