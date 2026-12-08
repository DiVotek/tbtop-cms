package tests

import (
	"errors"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// A seeder saves a page in one call per step, as the admin and the API do:
// the slug row, a revision, the blocks checked against their forms, the
// PageRow events; a refused write names the input key and writes nothing,
// and an external_id makes a rerun find the page it made.
func TestHostCodeSavesAPageAsTheAPIDoes(t *testing.T) {
	opts := bootstrap.OptionsWith(nil, nil)
	site := opts.Packages[0].(*cms.CMS)
	client := newTestClient(t, opts, testEnv(t), laraveltest.RefreshDatabase)
	seedScenario(t, client, "blog")
	heard := eventtest.New(client, eventtest.Only(model.Created[cms.PageRow]{}))
	ctx, pages := client.Context(), site.Pages()

	body := map[string]any{"parent_id": 10, "external_id": "seed-hello", "translations": map[string]any{
		"en": map[string]any{"name": "Hello", "slug": "hello-seed"},
		"uk": map[string]any{"name": "Привіт"},
	}}
	made, err := pages.Create(ctx, body)
	if err != nil {
		t.Fatal(err)
	}
	heard.AssertDispatched(func(e model.Created[cms.PageRow]) bool { return e.Model.ID == made.ID })
	if _, err := pages.SetBlocks(ctx, made.ID, []any{map[string]any{"kind": "faq", "data": map[string]any{
		"heading": map[string]any{"en": "Seeded questions"},
		"items":   []any{map[string]any{"question": map[string]any{"en": "Why?"}, "answer": map[string]any{"en": "Seeded."}}},
	}}}); err != nil {
		t.Fatal(err)
	}
	published, err := pages.Publish(ctx, made.ID)
	if err != nil {
		t.Fatal(err)
	}
	url, _ := published.Page["url"].(map[string]any)["en"].(string)
	if !strings.HasSuffix(url, "/hello-seed") {
		t.Fatalf("url = %q", url)
	}
	staleContent(t, client)
	if page := client.Get(strings.TrimPrefix(url, "http://localhost")).AssertOK().Body; !strings.Contains(page, "Seeded.") {
		t.Error("the published page does not show its seeded block")
	}
	if n, err := db.Table("tbtop_page_revisions").WhereEq("page_id", made.ID).Count(ctx); err != nil || n < 1 {
		t.Errorf("%d revisions (%v)", n, err)
	}

	_, err = pages.SetBlocks(ctx, made.ID, []any{map[string]any{"kind": "Nope"}})
	var refused *cms.PageWriteError
	if !errors.As(err, &refused) || refused.Status != 422 || len(refused.Errors["blocks.0.kind"]) == 0 {
		t.Errorf("unknown kind: %v", err)
	}
	again, err := pages.Create(ctx, body)
	if err != nil || again.ID != made.ID {
		t.Errorf("rerun made page %d (%v), want %d", again.ID, err, made.ID)
	}
}
