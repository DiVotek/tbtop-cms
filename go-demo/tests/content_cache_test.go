package tests

import (
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
)

// staleContent moves the cms content version after a test wrote the
// database behind the cms's back: the site caches its content reads until a
// cms write moves it, as PHP's CmsCache does after a raw DB::table write.
func staleContent(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	if _, err := cache.IncrementOrAdd(client.Context(), "tbtop-cms:content-version", 1, time.Hour); err != nil {
		t.Fatal(err)
	}
}

// The site keeps a collection between requests; a write the cms makes (an
// entry save, a reorder) shows at once, a write behind its back does not.
func TestTheSiteCachesACollectionUntilTheCmsWritesContent(t *testing.T) {
	client, panel := landingAdmin(t)
	insertEntry(t, client, "reviews", "published", 1, map[string]any{"author": "Ada"})
	placeTestimonials(t, client, map[string]any{"mode": "all"})
	if got := strings.Join(pickedAuthors(t, client), ","); got != "Ada" {
		t.Fatalf("first read: %s", got)
	}
	insertEntry(t, client, "reviews", "published", 2, map[string]any{"author": "Bo"})
	if got := strings.Join(pickedAuthors(t, client), ","); got != "Ada" {
		t.Errorf("a raw insert must wait for the cache: %s", got)
	}

	panel.Page("cms/collections/{collection}/{entry}/edit", admintest.Params{"collection": "reviews", "entry": 1}).
		Form("entryEditor").Fill(admintest.Bag{"author": "Ada L."}).Submit().AssertHasNoErrors()
	if got := strings.Join(pickedAuthors(t, client), ","); got != "Ada L.,Bo" {
		t.Errorf("after an entry save: %s", got)
	}

	list := panel.Page("cms/collections").AssertOK()
	client.PostJSON(list.URL()+"/tables/entries_reviews/reorder", map[string]any{"ids": []any{2, 1}}).AssertOK()
	if got := strings.Join(pickedAuthors(t, client), ","); got != "Bo,Ada L." {
		t.Errorf("after a reorder: %s", got)
	}
}

// A cached sitemap never outlives the next scheduled publish: the page
// shows once its published_at passes, with no write in between.
func TestTheCachedSitemapFollowsAScheduledPublish(t *testing.T) {
	client, _ := landingAdmin(t)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(client.Context(), db.Values{"published_at": client.Now().Add(20 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	staleContent(t, client)
	if body := client.Get("/sitemap-1.xml").AssertOK().Body; strings.Contains(body, "/about-us<") {
		t.Fatalf("a scheduled page must stay out: %s", truncate(body))
	}
	client.Travel(30 * time.Minute)
	if body := client.Get("/sitemap-1.xml").AssertOK().Body; !strings.Contains(body, "/about-us<") {
		t.Errorf("the page must show once published_at passed: %s", truncate(body))
	}
}
