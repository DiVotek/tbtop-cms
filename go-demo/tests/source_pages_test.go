package tests

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	"demo/bootstrap"
	"demo/models"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// item is a source-backed page type: one page per demo product, drawn from
// a template whose block reads the product through rc.Source.
type item struct{}

func (item) Key() string                  { return "item" }
func (item) Fields(*admin.S) []admin.Node { return nil }
func (item) Template(*cms.PageRow) []map[string]any {
	return []map[string]any{{"id": "item-card", "kind": "itemCard"}}
}

// Source is the page's product; an archived or deleted one is gone.
func (item) Source(rc *cms.ResolveContext, page *cms.PageRow) (any, bool, error) {
	if page.SourceID == nil {
		return nil, false, nil
	}
	p, err := model.Query[models.Product]().WhereEq("id", *page.SourceID).First(rc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil || p.Archived {
		return nil, false, err
	}

	return product{p}, true, nil
}

// Markdown adds the product to the page's markdown twin.
func (item) Markdown(mc *cms.MarkdownContext) (string, bool) {
	p, ok := mc.Source.(product)

	return "Product: " + p.Name, ok
}

// product is a source that names itself on the editor's Source card.
type product struct{ models.Product }

func (p product) String() string { return p.Name }

// itemCard shows the page's product.
type itemCard struct{}

type itemCardFields struct{}

type itemCardProps struct {
	Name string `json:"name"`
}

func (itemCard) Kind() string               { return "itemCard" }
func (itemCard) Form(*admin.S) []admin.Node { return nil }
func (itemCard) Resolve(rc *cms.ResolveContext, _ itemCardFields) (*itemCardProps, error) {
	p, ok := rc.Source().(product)
	if !ok {
		return nil, nil
	}

	return &itemCardProps{Name: p.Name}, nil
}

// itemsClient is the landing fixture with the item type and two products;
// site is the cms the client runs.
func itemsClient(t *testing.T) (*laraveltest.Client, *cms.CMS) {
	t.Helper()
	opts := bootstrap.OptionsWith(func(c *cms.Config) {
		c.PageTypes = append(c.PageTypes, item{})
		c.Blocks = append(c.Blocks, itemCard{})
	}, nil)

	return itemsClientWith(t, opts)
}

// itemsClientWith is itemsClient on opts.
func itemsClientWith(t *testing.T, opts laravel.Options) (*laraveltest.Client, *cms.CMS) {
	t.Helper()
	site := opts.Packages[0].(*cms.CMS)
	client := newTestClient(t, opts,
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "landing")
	at := "2026-01-01 00:00:00"
	exec(t, client, func() error {
		return db.Table("categories").Insert(client.Context(), db.Values{"id": 1, "name": "Phones", "created_at": at, "updated_at": at})
	})
	for id, name := range []string{"Phone A", "Phone B"} {
		exec(t, client, func() error {
			return db.Table("products").Insert(client.Context(), db.Values{
				"id": id + 1, "name": name, "category_id": 1, "archived": false, "created_at": at, "updated_at": at,
			})
		})
	}

	return client, site
}

func ensure(t *testing.T, client *laraveltest.Client, site *cms.CMS, in cms.EnsureSourcePage) cms.EnsuredSourcePage {
	t.Helper()
	got, err := site.SourcePages().Ensure(client.Context(), in)
	if err != nil {
		t.Fatal(err)
	}

	return got
}

func phoneA(status string) cms.EnsureSourcePage {
	return cms.EnsureSourcePage{
		Type: "item", SourceID: "1", Status: status, Slug: "phone-a",
		Names: func() map[string]string { return map[string]string{"en": "Phone A", "uk": "Телефон А"} },
	}
}

// A source page renders its type's template, whose blocks read the page's
// object; once the object is gone the page answers 404 (PHP PageController).
func TestASourcePageRendersItsObjectAndIsGoneWithIt(t *testing.T) {
	client, site := itemsClient(t)
	got := ensure(t, client, site, phoneA("published"))
	if !got.Created || got.Page.Status != "published" || got.Page.PublishedAt == nil || *got.Page.SourceID != "1" {
		t.Fatalf("ensured = %+v", got)
	}
	if content := column(t, client, "tbtop_pages", "content", "id", got.Page.ID); content != nil {
		t.Errorf("a new source page keeps a null content, for its template: %v", content)
	}

	props := inertiaProps(t, client, "/phone-a")
	if name := props["page"].(map[string]any)["name"]; name != "Phone A" {
		t.Errorf("page.name = %v", name)
	}
	card := props["render"].(map[string]any)["elements"].(map[string]any)["item-card"]
	if !strings.Contains(asJSON(card), `"name":"Phone A"`) {
		t.Errorf("the template block must read the source: %s", asJSON(card))
	}
	if !strings.Contains(asJSON(inertiaProps(t, client, "/uk/phone-a")["page"]), "Телефон А") {
		t.Errorf("the page's name is per locale")
	}
	if md := client.Get("/phone-a.md").AssertOK().Body; !strings.Contains(md, "Product: Phone A") {
		t.Errorf("the markdown twin must read the source:\n%s", md)
	}

	// The object changed: Touch moves the page's sitemap lastmod.
	client.Travel(time.Hour)
	if err := site.SourcePages().Touch(client.Context(), "item", []string{"1"}); err != nil {
		t.Fatal(err)
	}
	if lastmod := "<loc>http://localhost/phone-a</loc><lastmod>" + client.Now().UTC().Format("2006-01-02T15:04:05+00:00"); !strings.Contains(client.Get("/sitemap-1.xml").AssertOK().Body, lastmod) {
		t.Errorf("a touched page keeps its old lastmod")
	}

	exec(t, client, func() error {
		_, err := db.Table("products").WhereEq("id", 1).Update(client.Context(), db.Values{"archived": true})

		return err
	})
	client.Get("/phone-a").AssertStatus(404)
}

// Ensure creates once, then restores and moves the status; Trash frees the
// paths and keeps the texts for the next Ensure. Find sees a trashed page,
// URLs only live ones.
func TestEnsureAndTrashKeepOnePagePerObject(t *testing.T) {
	client, site := itemsClient(t)
	pages := site.SourcePages()
	ctx := client.Context()

	first := ensure(t, client, site, phoneA(""))
	if !first.Created || first.Page.Status != "draft" {
		t.Fatalf("created = %+v", first)
	}
	client.Get("/phone-a").AssertStatus(404)
	if urls, _ := pages.URLs(ctx, "item", []string{"1"}, "en"); len(urls) != 0 {
		t.Errorf("a draft has no URL: %v", urls)
	}

	published := ensure(t, client, site, phoneA("published"))
	if published.Created || !published.StatusChanged || published.Page.ID != first.Page.ID || published.Page.PublishedAt == nil {
		t.Fatalf("published = %+v", published)
	}
	again := ensure(t, client, site, phoneA("published"))
	if again.Created || again.StatusChanged || again.Restored {
		t.Errorf("a second Ensure changes nothing: %+v", again)
	}
	urls, err := pages.URLs(ctx, "item", []string{"1", "2"}, "uk")
	if err != nil || len(urls) != 1 || urls["1"] != "/uk/phone-a" {
		t.Errorf("URLs = %v, %v", urls, err)
	}

	trashed, err := pages.Trash(ctx, again.Page)
	if err != nil || !trashed {
		t.Fatalf("Trash = %v, %v", trashed, err)
	}
	client.Get("/phone-a").AssertStatus(404)
	found, err := pages.Find(ctx, "item", "1")
	if err != nil || found == nil || found.DeletedAt == nil {
		t.Fatalf("Find must see the trashed page: %+v, %v", found, err)
	}
	if ids, _ := pages.SourceIDs(ctx, "item"); len(ids) != 0 {
		t.Errorf("SourceIDs leaves trashed pages out: %v", ids)
	}
	if again, err := pages.Trash(ctx, found); err != nil || again {
		t.Errorf("a trashed page is trashed once: %v, %v", again, err)
	}

	back := ensure(t, client, site, cms.EnsureSourcePage{Type: "item", SourceID: "1", Status: "published"})
	if !back.Restored || back.Created || back.Page.ID != first.Page.ID {
		t.Fatalf("restored = %+v", back)
	}
	if name := inertiaProps(t, client, "/phone-a")["page"].(map[string]any)["name"]; name != "Phone A" {
		t.Errorf("the restored page keeps its texts and path: %v", name)
	}
	if ids, _ := pages.SourceIDs(ctx, "item"); len(ids) != 1 || ids[0] != "1" {
		t.Errorf("SourceIDs = %v", ids)
	}
}

// Ensure writes only source-backed types and pages the tree rules allow.
func TestEnsureRefusesWhatTheCmsWouldNotMake(t *testing.T) {
	client, site := itemsClient(t)
	var refused *cms.SourcePageError

	_, err := site.SourcePages().Ensure(client.Context(), cms.EnsureSourcePage{Type: "page", SourceID: "1"})
	if !errors.As(err, &refused) {
		t.Errorf("a content-only type: %v", err)
	}
	landing := int64(1)
	in := phoneA("")
	in.ParentID = &landing
	_, err = site.SourcePages().Ensure(client.Context(), in)
	if !errors.As(err, &refused) || !strings.Contains(refused.Reason, "cannot contain") {
		t.Errorf("a parent that takes no such child: %v", err)
	}
	if found, _ := site.SourcePages().Find(client.Context(), "item", "1"); found != nil {
		t.Errorf("a refused page is not written: %+v", found)
	}
}

// The admin never makes a source page by hand: the create form and the
// type select leave the type out and refuse it, duplicate is hidden and
// refused, and the editor shows a Source card instead of the block tabs; a
// save keeps the null content that renders the template.
func TestTheAdminLeavesSourcePagesToTheirSource(t *testing.T) {
	client, site := itemsClient(t)
	page := ensure(t, client, site, phoneA("published")).Page
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))
	panel := admintest.New(t, client.Client, "/admin")

	list := panel.Page("cms/pages").AssertOK()
	if body := list.Response().Body; strings.Contains(body, `"value":"item"`) || !strings.Contains(body, `"value":"landing"`) {
		t.Errorf("the create form must offer the other types and not item")
	}
	list.OpenAction("pageCreate").Fill(admintest.Bag{
		"name": map[string]any{"en": "Fake"}, "slug": map[string]any{"en": "fake"}, "type": "item",
	}).CallAction("pageCreateSave").AssertHasErrors("type")

	list.Table("cms_pages").Fetch().AssertCanNotSeeRecords(page.ID)
	items := list.Table("cms_pages").Tab("type_item")
	for _, row := range items.Fetch().Rows() {
		if formatID(row["id"]) != formatID(page.ID) || row["source_backed"] != true {
			t.Errorf("row %v: source_backed = %v", row["id"], row["source_backed"])
		}
	}
	items.CallRowAction("pageDuplicate", page.ID).
		AssertNotified("Pages of type item are created by their source, not by hand.", "error")

	edit := panel.Page("cms/pages/{page}/edit", admintest.Params{"page": page.ID}).AssertOK()
	body := edit.Response().Body
	for _, want := range []string{"Source ID", "Phone A"} {
		if !strings.Contains(body, want) {
			t.Errorf("the Source card lacks %q", want)
		}
	}
	landingBody := panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).AssertOK().Response().Body
	for _, marker := range []string{`"name":"type"`, `"name":"add_block"`} {
		if strings.Contains(body, marker) || !strings.Contains(landingBody, marker) {
			t.Errorf("only a content page has %s: no type select and no block tabs on a source page", marker)
		}
	}
	edit.Form("pageEditor").Fill(admintest.Bag{"heading": map[string]any{"en": "Best phone"}}).Submit().AssertHasNoErrors()
	if heading := column(t, client, "tbtop_pages", "heading", "id", page.ID).(map[string]any)["en"]; heading != "Best phone" {
		t.Errorf("heading = %v", heading)
	}
	if content := column(t, client, "tbtop_pages", "content", "id", page.ID); content != nil {
		t.Errorf("a save must keep the null content: %v", content)
	}

	landing := panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1})
	landing.Form("pageEditor").Fill(admintest.Bag{"type": "item"}).Submit().AssertHasErrors("type")
}

// An object has one page: (type, source_id) is unique, a trashed page
// included, and Ensures racing for a missing page all end on the one that
// won the insert.
func TestAnObjectHasOnePage(t *testing.T) {
	client, site := itemsClient(t)
	ctx := client.Context()

	const racers = 8
	results := make([]cms.EnsuredSourcePage, racers)
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Go(func() { results[i], errs[i] = site.SourcePages().Ensure(db.Concurrent(ctx), phoneA("published")) })
	}
	wg.Wait()
	created := 0
	for i := range racers {
		if errs[i] != nil {
			t.Fatalf("Ensure %d: %v", i, errs[i])
		}
		if results[i].Page.ID != results[0].Page.ID {
			t.Errorf("Ensure %d wrote page %d beside %d", i, results[i].Page.ID, results[0].Page.ID)
		}
		if results[i].Created {
			created++
		}
	}
	if created != 1 {
		t.Errorf("%d Ensures say they created the page", created)
	}

	if _, err := site.SourcePages().Trash(ctx, results[0].Page); err != nil {
		t.Fatal(err)
	}
	at := "2026-01-01 00:00:00"
	err := db.Table("tbtop_pages").Insert(ctx, db.Values{
		"type": "item", "source_id": "1", "status": "draft", "is_indexable": true, "is_system": false,
		"sort_order": 0, "lock_version": 0, "name": `{"en":"Phone A"}`, "created_at": at, "updated_at": at,
	})
	if !db.IsUniqueViolation(err) {
		t.Errorf("a second page of a trashed object must be refused: %v", err)
	}
}

// shelf is a source-backed type that nests under itself, as a catalog
// category under its parent.
type shelf struct{ item }

func (shelf) Key() string               { return "shelf" }
func (shelf) AllowedChildren() []string { return []string{"shelf"} }
func (shelf) RequiresParent() bool      { return false }
func (shelf) MaxDepth() int             { return 3 }

// Move follows an object leaving its parent: the page and its subtree get
// their new paths with the same slugs, and the old parent can then be
// trashed. A place the tree rules refuse is a SourcePageError.
func TestMoveTakesASourcePageAndItsPathsOutOfItsParent(t *testing.T) {
	opts := bootstrap.OptionsWith(func(c *cms.Config) {
		c.PageTypes = append(c.PageTypes, item{}, shelf{})
		c.Blocks = append(c.Blocks, itemCard{})
	}, nil)
	site := opts.Packages[0].(*cms.CMS)
	client, _ := itemsClientWith(t, opts)
	ctx := client.Context()
	pages := site.SourcePages()
	names := func(name string) func() map[string]string {
		return func() map[string]string { return map[string]string{"en": name} }
	}
	parent := ensure(t, client, site, cms.EnsureSourcePage{Type: "shelf", SourceID: "1", Status: "published", Slug: "phones", Names: names("Phones")})
	child := ensure(t, client, site, cms.EnsureSourcePage{Type: "shelf", SourceID: "2", Status: "published", Slug: "cheap", Names: names("Cheap"), ParentID: &parent.Page.ID})
	if urls, _ := pages.URLs(ctx, "shelf", []string{"2"}, "en"); urls["2"] != "/phones/cheap" {
		t.Fatalf("child URL = %v", urls)
	}
	if _, err := pages.Trash(ctx, parent.Page); err == nil {
		t.Fatal("a page with a live child is not trashed")
	}
	if kids, err := pages.Children(ctx, parent.Page.ID, "shelf"); err != nil || len(kids) != 1 || kids[0].ID != child.Page.ID {
		t.Fatalf("Children before the move = %+v, %v", kids, err)
	}

	if err := pages.Move(ctx, child.Page, nil); err != nil {
		t.Fatal(err)
	}
	if urls, _ := pages.URLs(ctx, "shelf", []string{"2"}, "en"); urls["2"] != "/cheap" {
		t.Fatalf("moved URL = %v", urls)
	}
	client.WithoutRedirects().Get("/phones/cheap").AssertRedirect("http://localhost/cheap")
	if kids, err := pages.Children(ctx, parent.Page.ID, ""); err != nil || len(kids) != 0 {
		t.Fatalf("Children after the move = %+v, %v", kids, err)
	}
	if trashed, err := pages.Trash(ctx, parent.Page); err != nil || !trashed {
		t.Fatalf("Trash after the move = %v, %v", trashed, err)
	}

	var refused *cms.SourcePageError
	landing := int64(1)
	moved, _ := pages.Find(ctx, "shelf", "2")
	if err := pages.Move(ctx, moved, &landing); !errors.As(err, &refused) {
		t.Errorf("a parent that takes no such child: %v", err)
	}
}

// A database that already holds two pages of one object (from before the
// unique index) stops the migration with their ids instead of picking one.
func TestTheUniqueSourceIndexNamesTheDuplicatesItFinds(t *testing.T) {
	ddlCommits(t)
	client, site := itemsClient(t)
	ctx := client.Context()
	var migrate func(context.Context) error
	for _, m := range site.Migrations() {
		if m.Name == "2026_12_04_000001_unique_source_page_per_object" {
			migrate = m.Run
		}
	}
	if migrate == nil {
		t.Fatal("the migration is not listed")
	}
	exec(t, client, func() error {
		return schema.Alter(ctx, "tbtop_pages", func(b *schema.Blueprint) { b.DropUnique("tbtop_pages_type_source_id_unique") })
	})
	at := "2026-01-01 00:00:00"
	for range 2 {
		exec(t, client, func() error {
			return db.Table("tbtop_pages").Insert(ctx, db.Values{
				"type": "item", "source_id": "1", "status": "draft", "is_indexable": true, "is_system": false,
				"sort_order": 0, "lock_version": 0, "name": `{"en":"Phone A"}`, "created_at": at, "updated_at": at,
			})
		})
	}
	if err := migrate(ctx); err == nil || !strings.Contains(err.Error(), `item "1": pages [`) {
		t.Errorf("migrate = %v", err)
	}
	exec(t, client, func() error {
		ids, err := db.Table("tbtop_pages").WhereEq("source_id", "1").OrderBy("id").Pluck[int64](ctx, "id")
		if err != nil {
			return err
		}
		_, err = db.Table("tbtop_pages").WhereEq("id", ids[len(ids)-1]).Update(ctx, db.Values{"source_id": nil})

		return err
	})
	if err := migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, _ := schema.HasUnique(ctx, "tbtop_pages", "type", "source_id"); !ok {
		t.Error("the unique index is missing")
	}
}

// sku is an item whose page takes its default-language slug from its
// object ([cms.SourceSlugged]), as a shop's product page does.
type sku struct{ item }

func (sku) Key() string          { return "sku" }
func (sku) SlugFromSource() bool { return true }

// skuClient is itemsClient with the sku type too.
func skuClient(t *testing.T) (*laraveltest.Client, *cms.CMS) {
	t.Helper()
	opts := bootstrap.OptionsWith(func(c *cms.Config) {
		c.PageTypes = append(c.PageTypes, item{}, sku{})
		c.Blocks = append(c.Blocks, itemCard{})
	}, nil)

	return itemsClientWith(t, opts)
}

// A source-slugged page has its object's slug in the default language and
// its name's in the others; SetSlug moves the default one and leaves a 301,
// and the editor's save keeps it, while it edits the other languages.
func TestASourceSluggedPageTakesItsAddressFromItsObject(t *testing.T) {
	client, site := skuClient(t)
	ctx := client.Context()
	in := phoneA("published")
	in.Type, in.Slug = "sku", "a-100"
	page := ensure(t, client, site, in).Page
	client.Get("/a-100").AssertOK()
	urls, err := site.SourcePages().URLs(ctx, "sku", []string{"1"}, "uk")
	if err != nil || urls["1"] == "/uk/a-100" || urls["1"] == "" {
		t.Errorf("the other languages take their slug from the name: %v, %v", urls, err)
	}

	noErr(t, site.SourcePages().SetSlug(ctx, page, "a-200"))
	client.Get("/a-200").AssertOK()
	client.Get("/a-100").AssertRedirect("/a-200")
	if slug, err := site.SourcePages().Slug(ctx, page, "en"); err != nil || slug != "a-200" {
		t.Errorf("Slug = %q, %v", slug, err)
	}

	client = client.ActingAs(adminUser(t, client, "admin@example.com"))
	panel := admintest.New(t, client.Client, "/admin")
	panel.Page("cms/pages/{page}/edit", admintest.Params{"page": page.ID}).Form("pageEditor").
		Fill(admintest.Bag{"slug": map[string]any{"en": "by-hand", "uk": "vruchnu"}}).Submit().AssertHasNoErrors()
	client.Get("/a-200").AssertOK()
	client.Get("/uk/vruchnu").AssertOK()
}

// RedirectTo leads a retired source page to the page that shows its object
// now, with a query; the redirect follows that page when it moves, in one
// hop, and none is left leading a page's path to itself.
func TestARetiredSourcePageLeadsToItsObjectsPage(t *testing.T) {
	client, site := itemsClient(t)
	ctx := client.Context()
	pages := site.SourcePages()
	a := ensure(t, client, site, phoneA("published")).Page
	inB := phoneA("published")
	inB.SourceID, inB.Slug = "2", "phone-b"
	b := ensure(t, client, site, inB).Page

	_, err := pages.Trash(ctx, b)
	noErr(t, err)
	b, _ = pages.Find(ctx, "item", "2")
	noErr(t, pages.RedirectTo(ctx, b, a, "variant=b"))
	client.Get("/phone-b").AssertRedirect("/phone-a?variant=b")

	noErr(t, pages.SetSlug(ctx, a, "phone-a2"))
	client.Get("/phone-b").AssertRedirect("/phone-a2?variant=b")

	// The other way round before b comes back: a's page now leads to b's
	// path, and b's own redirect to a would send it to itself.
	_, err = pages.Trash(ctx, a)
	noErr(t, err)
	a, _ = pages.Find(ctx, "item", "1")
	noErr(t, pages.RedirectTo(ctx, a, b, ""))
	client.Get("/phone-b").AssertStatus(404)
	ensure(t, client, site, inB)
	client.Get("/phone-b").AssertOK()
	client.Get("/phone-a2").AssertRedirect("/phone-b")
}

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
