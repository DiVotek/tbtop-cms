package tests

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/bootstrap"
)

// pictureBody is first-post's body: a paragraph, then pictures of a cat
// (twice, the second with its own alt), a PDF and a missing item.
const pictureBody = `{"en":{"root":{"type":"root","children":[` +
	`{"type":"paragraph","children":[{"type":"text","text":"Intro"}]},` +
	`{"type":"image","version":1,"mediaId":1,"src":"/old/cat.jpg","alt":""},` +
	`{"type":"image","version":1,"mediaId":2,"src":"/old/terms.pdf","alt":""},` +
	`{"type":"image","version":1,"mediaId":3,"src":"/old/gone.jpg","alt":""},` +
	`{"type":"image","version":1,"mediaId":1,"src":"/old/cat.jpg","alt":"Close-up"}]}}}`

const catFigure = `<figure><img src="/storage/media/cat.jpg" srcset="/storage/media/cat-320.jpg 320w, /storage/media/cat.jpg 1200w"` +
	` width="1200" height="800" alt="A cat" loading="lazy" decoding="async" data-media-id="1"></figure>`

// picturesClient is the blog with pictureBody on first-post; it records the
// SQL of each GET.
func picturesClient(t *testing.T) (*laraveltest.Client, func(uri string) []string) {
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
	exec(t, client, func() error {
		for _, row := range []db.Values{
			{"id": 1, "name": "cat", "disk": "public", "path": "media/cat.jpg", "mime": "image/jpeg", "size": 10,
				"width": 1200, "height": 800, "alt": "A cat",
				"sizes": `{"w320":{"path":"media/cat-320.jpg","width":320,"height":213}}`},
			{"id": 2, "name": "terms", "disk": "public", "path": "media/terms.pdf", "mime": "application/pdf", "size": 10},
		} {
			if err := db.Table("tbtop_media").Insert(client.Context(), row); err != nil {
				return err
			}
		}
		_, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"body": pictureBody})

		return err
	})
	syncSequences(t, client)
	staleContent(t, client)

	return client, func(uri string) []string {
		mu.Lock()
		queries = nil
		mu.Unlock()
		client.Get(uri)
		mu.Lock()
		defer mu.Unlock()

		return append([]string(nil), queries...)
	}
}

// A picture in a body renders its media item as it is now (URL, srcset,
// size, the item's alt unless the node has one); a missing item or one that
// is not an image is left out. All of the body's items are one query.
func TestBodyPicturesRenderTheirMediaItemsFromOneQuery(t *testing.T) {
	client, visit := picturesClient(t)

	n := 0
	for _, q := range visit("/blog/first-post") {
		if queried(q, "tbtop_media") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d media queries, want 1", n)
	}
	body, _ := inertiaProps(t, client, "/blog/first-post")["page"].(map[string]any)["body"].(string)
	want := "<p>Intro</p>" + catFigure + strings.Replace(catFigure, `alt="A cat"`, `alt="Close-up"`, 1)
	if body != want {
		t.Errorf("body =\n%s\nwant\n%s", body, want)
	}
	md := client.Get("/blog/first-post.md").AssertOK().Body
	for _, part := range []string{"![A cat](http://localhost/storage/media/cat.jpg)", "![Close-up](http://localhost/storage/media/cat.jpg)"} {
		if !strings.Contains(md, part) {
			t.Errorf("markdown lacks %s:\n%s", part, md)
		}
	}
	if strings.Contains(md, "terms.pdf") || strings.Contains(md, "gone.jpg") {
		t.Errorf("markdown shows a missing or non-image item:\n%s", md)
	}
}

// The API gives a body's pictures as img naming their media item, and that
// HTML written back keeps them; an img with no media item is refused.
func TestTheAPIReadsAndWritesBodyPicturesByMediaID(t *testing.T) {
	client, _ := picturesClient(t)
	as := client.WithToken(goldenToken)

	page := status(t, as.GetJSON(api+"/pages/11"), 200)
	body := page["translations"].(map[string]any)["en"].(map[string]any)["body"].(string)
	if !strings.Contains(body, `<img src="/old/cat.jpg" alt="" loading="lazy" decoding="async" data-media-id="1">`) {
		t.Fatalf("API body = %s", body)
	}
	status(t, as.PatchJSON(api+"/pages/11", map[string]any{
		"translations": map[string]any{"en": map[string]any{"body": `<p>New <img data-media-id="1" alt="Sleepy"> text</p>`}},
	}), 200)
	stored := asJSON(column(t, client, "tbtop_pages", "body", "id", 11))
	if s := stored; !strings.Contains(s, `"type":"image"`) || !strings.Contains(s, `"alt":"Sleepy"`) || !strings.Contains(s, `"mediaId":1`) {
		t.Fatalf("stored body = %v", stored)
	}
	// The admin editor (Lexical) refuses a state without these fields.
	for _, field := range lexicalFields {
		if !strings.Contains(stored, field) {
			t.Errorf("stored body lacks %s: %s", field, stored)
		}
	}
	staleContent(t, client)
	got, _ := inertiaProps(t, client, "/blog/first-post")["page"].(map[string]any)["body"].(string)
	if want := "<p>New </p>" + strings.Replace(catFigure, `alt="A cat"`, `alt="Sleepy"`, 1) + "<p> text</p>"; got != want {
		t.Errorf("body after write =\n%s\nwant\n%s", got, want)
	}

	refused := status(t, as.PatchJSON(api+"/pages/11", map[string]any{
		"translations": map[string]any{"en": map[string]any{"body": `<p><img src="https://example.com/x.png"></p>`}},
	}), 422)
	if !strings.Contains(asJSON(refused), "An img must name its media library item in data-media-id") {
		t.Errorf("refusal = %v", refused)
	}
}

// The page editor's Body inserts pictures from the media library.
func TestThePageBodyInsertsPicturesFromTheMediaLibrary(t *testing.T) {
	_, panel := landingAdmin(t)
	body := panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).AssertOK().Response().Body
	i := strings.Index(body, `"name":"body"`)
	if i < 0 {
		t.Fatal("the editor has no body field")
	}
	field := body[max(0, i-400):min(len(body), i+400)]
	if !strings.Contains(field, `"images":true`) {
		t.Errorf("body field without images: %s", field)
	}
}

// What Lexical's parseEditorState needs of a stored state, and its
// exportJSON writes.
var lexicalFields = []string{
	`"root":{"children":`, `"type":"root"`, `"direction":"ltr","format":"","indent":0,"textFormat":0,"textStyle":"","type":"paragraph","version":1`,
	`"detail":0,"format":0,"mode":"normal","style":"","text":"New ","type":"text","version":1`,
}

// Rich text the API wrote as HTML before it filled in Lexical's fields is
// completed by a migration, so the editor opens it.
func TestTheMigrationCompletesRichTextTheAPIWroteWithoutLexicalFields(t *testing.T) {
	options := bootstrap.OptionsWith(nil, nil)
	site := options.Packages[0].(*cms.CMS)
	client := newTestClient(t, options, testEnv(t), laraveltest.RefreshDatabase)
	seedScenario(t, client, "blog")
	var repair func(context.Context) error
	for _, m := range site.Migrations() {
		if m.Name == "2026_12_18_000002_repair_api_richtext_states" {
			repair = m.Run
		}
	}
	if repair == nil {
		t.Fatal("the migration is not listed")
	}
	legacy := `{"en":{"root":{"children":[{"type":"paragraph","children":[{"type":"text","text":"New ","format":0}]},` +
		`{"type":"image","version":1,"mediaId":1,"src":"","alt":"Sleepy"}]}}}`
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"body": legacy, "lock_version": 7})

		return err
	})
	exec(t, client, func() error { return repair(client.Context()) })

	stored := asJSON(column(t, client, "tbtop_pages", "body", "id", 11))
	for _, field := range append(lexicalFields, `"alt":"Sleepy"`, `"mediaId":1`) {
		if !strings.Contains(stored, field) {
			t.Errorf("repaired body lacks %s: %s", field, stored)
		}
	}
	if v := column(t, client, "tbtop_pages", "lock_version", "id", 11); asJSON(v) != "7" {
		t.Errorf("lock_version = %v, want 7 (a repair is no edit)", v)
	}
}
