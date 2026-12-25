package tests

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"demo/bootstrap"
	"demo/host"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"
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

// shellLayout is a header that reads a page link and a logo; before runs first and
// may fail it.
type shellLayout struct {
	before func(rc *cms.ResolveContext) error
}

func (shellLayout) Key() string   { return "shell" }
func (shellLayout) Label() string { return "Shell" }
func (shellLayout) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Media("logo"), cms.Field[cms.Pages](s, "menu")}
}

type shellFields struct {
	Logo any `json:"logo"`
	Menu any `json:"menu"`
}

type shellData struct {
	Logo string   `json:"logo"`
	Menu []string `json:"menu"`
}

func (l shellLayout) ResolveData(rc *cms.ResolveContext, in shellFields) (shellData, error) {
	if l.before != nil {
		if err := l.before(rc); err != nil {
			return shellData{}, err
		}
	}
	out := shellData{Menu: []string{}}
	out.Logo, _ = rc.MediaURL(in.Logo)
	if url, ok := rc.PageURL(1); ok {
		out.Menu = append(out.Menu, url)
	}

	return out, nil
}

func shellOf(props map[string]any) string {
	return asJSON(props["cms"].(map[string]any)["shell"])
}

// flakyReviews resolves an entry through fail.
type flakyReviews struct {
	host.Reviews
	fail func() error
}

func (c flakyReviews) ResolveEntry(_ *cms.ResolveContext, in reviewFields) (map[string]any, error) {
	return map[string]any{"author": in.Author}, c.fail()
}

// What failed to resolve, or was left by its visitor half way, is not kept for
// the next visitor.
func TestAFailedResolveIsNotCached(t *testing.T) {
	once := func(fail func(rc *cms.ResolveContext) error) func(rc *cms.ResolveContext) error {
		var done bool

		return func(rc *cms.ResolveContext) error {
			if done {
				return nil
			}
			done = true

			return fail(rc)
		}
	}
	lost := func(*cms.ResolveContext) error { return errors.New("one lost connection") }
	for _, name := range []string{"an error", "a visitor who left"} {
		t.Run(name, func(t *testing.T) {
			left, leave := context.WithCancel(context.Background())
			defer leave()
			fail := lost
			if name == "a visitor who left" {
				fail = func(rc *cms.ResolveContext) error {
					leave()
					<-rc.Done()

					return nil
				}
			}
			client := newClientOn(t, "storage/testing.sqlite", func(c *cms.Config) { c.Layouts = append(c.Layouts, shellLayout{before: once(fail)}) })
			seedScenario(t, client, "landing")
			first := client.WithContext(func(parent context.Context) context.Context {
				out, stop := context.WithCancel(parent)
				context.AfterFunc(left, stop)

				return out
			})
			func() {
				// The answer to a visitor who left does not matter.
				defer func() { _ = recover() }()
				first.WithHeader("X-Inertia", "true").Get("/about-us")
			}()
			if got := shellOf(inertiaProps(t, client, "/about-us")); !strings.Contains(got, "/about-us") {
				t.Errorf("the next visitor's shell lacks its menu: %s", got)
			}
		})
	}
	t.Run("a collection entry", func(t *testing.T) {
		fail := once(lost)
		client := newClientOn(t, "storage/testing.sqlite", func(c *cms.Config) {
			c.Collections = []cms.Collection{flakyReviews{fail: func() error { return fail(nil) }}}
		})
		seedScenario(t, client, "landing")
		insertEntry(t, client, "reviews", "published", 1, map[string]any{"author": "Ada"})
		placeTestimonials(t, client, map[string]any{"mode": "all"})
		pickedAuthors(t, client)
		if got := strings.Join(pickedAuthors(t, client), ","); got != "Ada" {
			t.Errorf("the second visit shows %q, want Ada", got)
		}
	})
}

// A cached collection never outlives the next scheduled publish: an entry's
// link to a page resolves again once the page is live.
func TestACachedCollectionFollowsAScheduledPublish(t *testing.T) {
	client, _ := landingAdmin(t)
	insertEntry(t, client, "reviews", "published", 1, map[string]any{"author": "Ada", "services": []any{"1"}})
	placeTestimonials(t, client, map[string]any{"mode": "related"})
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(client.Context(), db.Values{"published_at": client.Now().Add(20 * time.Minute)})

		return err
	})
	staleContent(t, client)
	// Another page reads the collection into the cache first.
	exec(t, client, func() error {
		return db.Table("tbtop_pages").Insert(client.Context(), db.Values{
			"id": 500, "type": "page", "status": "published", "name": `{"en":"Other"}`, "is_indexable": true, "is_system": false,
			"sort_order": 9, "lock_version": 0, "content": `[{"id":"x1","kind":"testimonials","active":true,"data":{"reviews":{"mode":"all"}}}]`,
			"created_at": "2026-01-01 00:00:00", "updated_at": "2026-01-01 00:00:00",
		})
	})
	exec(t, client, func() error {
		return db.Table("tbtop_page_slugs").Insert(client.Context(), db.Values{"page_id": 500, "locale": "en", "slug": "other", "path": "other", "created_at": "2026-01-01 00:00:00", "updated_at": "2026-01-01 00:00:00"})
	})
	client.Get("/other").AssertOK()
	client.Travel(30 * time.Minute)
	if got := strings.Join(pickedAuthors(t, client), ","); got != "Ada" {
		t.Errorf("the page went live 10 minutes ago, its related reviews are %q, want Ada", got)
	}
}

// A replaced file's address changes everywhere at once, the cached layouts too.
func TestAReplacedFileLeavesTheCachedLayout(t *testing.T) {
	opts := bootstrap.OptionsWith(func(c *cms.Config) { c.Layouts = append(c.Layouts, shellLayout{}) }, nil)
	client := newTestClient(t, opts, testEnv(t), laraveltest.RefreshDatabase, laraveltest.FakeDisk("public"))
	seedScenario(t, client, "landing")
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))
	panel := admintest.New(t, client.Client, "/admin")
	shot := func(side int) webtest.File {
		var b bytes.Buffer
		_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, side, side)))

		return webtest.File{Field: "file", Name: "logo.png", Content: b.Bytes()}
	}
	up := status(t, client.WithHeader("Accept", "application/json").Upload("/admin/api/media/upload", nil, shot(20)), 201)
	id := asJSON(up["id"])
	panel.Page("cms/layouts/{layout}", admintest.Params{"layout": "shell"}).AssertOK().Form("layoutFields").
		Fill(admintest.Bag{"logo": id}).Submit().AssertHasNoErrors()
	inertiaProps(t, client, "/about-us")
	status(t, client.WithHeader("Accept", "application/json").Upload("/admin/api/media/"+id+"/replace", nil, shot(30)), 200)
	path := column(t, client, "tbtop_media", "path", "id", up["id"]).(string)
	after := shellOf(inertiaProps(t, client, "/about-us"))
	if !strings.Contains(after, path) {
		t.Errorf("the shell shows the deleted file: %s", after)
	}
}

// brokenPut is a cache store that reads but cannot write (full, read-only).
type brokenPut struct{ *cache.MemoryStore }

func (brokenPut) Put(context.Context, string, []byte, time.Duration) error {
	return errors.New("OOM command not allowed")
}

// A cache that cannot write is read past, as a miss.
func TestACacheThatCannotWriteLeavesTheSiteUp(t *testing.T) {
	opts := bootstrap.OptionsWith(func(c *cms.Config) { c.Cache.Store = "full" }, nil)
	opts.CacheStores = map[string]cache.Store{"full": brokenPut{cache.NewMemoryStore()}}
	client := newTestClient(t, opts, testEnv(t), laraveltest.RefreshDatabase)
	seedScenario(t, client, "landing")
	if res := client.Get("/about-us"); res.Status != 200 {
		t.Errorf("GET /about-us = %d, want 200 from the database", res.Status)
	}
}
