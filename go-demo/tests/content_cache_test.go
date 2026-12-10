package tests

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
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

// queriesOf is a blog site whose visit answers the SQL one GET ran.
func queriesOf(t *testing.T) func(uri string) []string {
	t.Helper()
	var mu sync.Mutex
	var queries []string
	options := bootstrap.OptionsWith(nil, nil)
	options.QueryListener = func(_ context.Context, q db.ExecutedQuery) {
		mu.Lock()
		defer mu.Unlock()
		queries = append(queries, q.SQL)
	}
	client := newTestClient(t, options, testEnv(t), laraveltest.RefreshDatabase)
	seedScenario(t, client, "blog")

	return func(uri string) []string {
		mu.Lock()
		queries = nil
		mu.Unlock()
		client.Get(uri)
		mu.Lock()
		defer mu.Unlock()

		return append([]string(nil), queries...)
	}
}

func queried(q, table string) bool {
	return strings.Contains(q, `"`+table+`"`) || strings.Contains(q, "`"+table+"`")
}

// A second visit to a page reads its languages, settings and layouts from
// the cache: none of their tables is queried again.
func TestASecondVisitReadsSharedContentFromTheCache(t *testing.T) {
	visit := queriesOf(t)
	visit("/blog/first-post")
	for _, q := range visit("/blog/first-post") {
		for _, table := range []string{"tbtop_languages", "tbtop_settings", "tbtop_layouts"} {
			if queried(q, table) {
				t.Errorf("the second visit queried %s: %s", table, q)
			}
		}
	}
}

// A warm article is three queries: the page by its path, its parent and
// home in one wave, and the paths of its trail in every locale (the
// breadcrumbs and the hreflang alternates share them).
func TestAWarmArticleIsThreeQueries(t *testing.T) {
	visit := queriesOf(t)
	visit("/blog/first-post")
	if queries := visit("/blog/first-post"); len(queries) != 3 {
		t.Errorf("%d queries, want 3:\n%s", len(queries), strings.Join(queries, "\n"))
	}
}

// A missed path looks its redirect up once, the locale's own row and the
// any-locale one together.
func TestARedirectIsOneLookupPerHop(t *testing.T) {
	visit := queriesOf(t)
	n := 0
	for _, q := range visit("/nothing-here") {
		if queried(q, "tbtop_redirects") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d redirect lookups, want 1", n)
	}
}

// A host that writes a page through the PageRow model, not through the cms,
// sees it on the next request: the model write moves the content version.
func TestAPageWrittenThroughTheModelFlushesTheContentCache(t *testing.T) {
	client, _ := landingAdmin(t)
	ctx := client.Context()
	if body := client.Get("/sitemap-1.xml").AssertOK().Body; !strings.Contains(body, "/about-us<") {
		t.Fatalf("the live page must be listed first: %s", truncate(body))
	}
	rows, err := model.Query[cms.PageRow]().WhereEq("id", 1).Get(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("page 1: %v %d", err, len(rows))
	}
	if err := model.Update(ctx, &rows[0], db.Values{"status": "draft"}); err != nil {
		t.Fatal(err)
	}
	if body := client.Get("/sitemap-1.xml").AssertOK().Body; strings.Contains(body, "/about-us<") {
		t.Errorf("a draft written through the model must leave the sitemap at once: %s", truncate(body))
	}
}
