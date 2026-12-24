package tests

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop/packages/go/admin"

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

// A seeder writes a layout, a settings group and collection entries the way
// the API does: checked by their forms, shown on the site, refusals named by
// input key.
func TestHostCodeSavesLayoutsSettingsAndEntriesAsTheAPIDoes(t *testing.T) {
	opts := bootstrap.OptionsWith(nil, nil)
	site := opts.Packages[0].(*cms.CMS)
	client := newTestClient(t, opts, testEnv(t), laraveltest.RefreshDatabase)
	seedScenario(t, client, "blog")
	ctx := client.Context()

	if _, err := site.Layouts().Update(ctx, "shell", map[string]any{"copyright": map[string]any{"en": "© Seeded shop"}}); err != nil {
		t.Fatal(err)
	}
	var refused *cms.PageWriteError
	if _, err := site.Layouts().Update(ctx, "shell", map[string]any{"copyrite": "x"}); !errors.As(err, &refused) || refused.Status != 422 {
		t.Errorf("unknown layout key = %v", err)
	}
	if _, err := site.Layouts().Update(ctx, "nope", map[string]any{}); !errors.As(err, &refused) || refused.Status != 404 {
		t.Errorf("unknown layout = %v", err)
	}

	saved, err := site.SaveSettings(ctx, "site", map[string]any{"site_name": "Seeded site"})
	if err != nil || !strings.Contains(asJSON(saved), "Seeded site") {
		t.Fatalf("settings = %v (%v)", saved, err)
	}

	entries := site.Entries()
	made, err := entries.Create(ctx, "socials", map[string]any{"data": map[string]any{"name": "Telegram", "label": "TG", "href": "https://t.me/seeded"}})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := made["id"].(float64)
	if _, err := entries.Create(ctx, "emails", map[string]any{"data": map[string]any{"address": "not-an-email"}}); !errors.As(err, &refused) || len(refused.Errors["data.address"]) == 0 {
		t.Errorf("bad email = %v", err)
	}
	if _, err := entries.Update(ctx, "socials", int64(id), map[string]any{"data": map[string]any{"label": "Tg"}}); err != nil {
		t.Fatal(err)
	}
	list, err := entries.List(ctx, "socials")
	if err != nil || len(list) != 1 || asJSON(list[0]["data"]) != `{"href":"https://t.me/seeded","label":"Tg","name":"Telegram"}` {
		t.Fatalf("list = %v (%v)", list, err)
	}
	if err := entries.Delete(ctx, "socials", int64(id)); err != nil {
		t.Fatal(err)
	}
	if list, err := entries.List(ctx, "socials"); err != nil || len(list) != 0 {
		t.Errorf("list after a delete = %v (%v)", list, err)
	}
	if back, err := entries.Restore(ctx, "socials", int64(id)); err != nil || back["title"] != "Telegram" {
		t.Fatalf("restore = %v (%v)", back, err)
	}
	if _, err := entries.Restore(ctx, "socials", int64(id)); !errors.As(err, &refused) || refused.Status != 404 {
		t.Errorf("restoring a live entry = %v", err)
	}
	// List reads every page of the API's answer.
	for i := range 101 {
		if _, err := entries.Create(ctx, "emails", map[string]any{"data": map[string]any{"address": fmt.Sprintf("m%d@example.test", i)}}); err != nil {
			t.Fatal(err)
		}
	}
	if all, err := entries.List(ctx, "emails"); err != nil || len(all) != 101 {
		t.Errorf("emails listed = %d (%v), want 101", len(all), err)
	}

	staleContent(t, client)
	page := client.Get("/").AssertOK().Body
	for _, want := range []string{"© Seeded shop", "Seeded site", "https://t.me/seeded"} {
		if !strings.Contains(page, want) {
			t.Errorf("the site does not show %q", want)
		}
	}

	if err := entries.Delete(ctx, "socials", int64(id)); err != nil {
		t.Fatal(err)
	}
	if list, _ := entries.List(ctx, "socials"); len(list) != 0 {
		t.Errorf("deleted entry still listed: %v", list)
	}
}

// banner is a layout whose title must be filled in the default language.
type banner struct{}

func (banner) Key() string   { return "banner" }
func (banner) Label() string { return "Banner" }
func (banner) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("title").Translatable().Required()}
}

// Host writes check a translatable field's rules in the site's default
// language, as the admin does: a uk site fills title.uk, not title.en.
func TestHostCodeChecksTranslationsInTheDefaultLanguage(t *testing.T) {
	opts := bootstrap.OptionsWith(func(c *cms.Config) { c.Layouts = append(c.Layouts, banner{}) }, nil)
	site := opts.Packages[0].(*cms.CMS)
	client := newTestClient(t, opts, testEnv(t), laraveltest.RefreshDatabase)
	seedScenario(t, client, "blog")
	ctx := client.Context()
	setLanguage(t, client, "en", db.Values{"is_default": false, "is_admin_active": false, "is_frontend_active": false})
	setLanguage(t, client, "uk", db.Values{"is_default": true, "is_admin_active": true, "is_frontend_active": true})

	if _, err := site.Layouts().Update(ctx, "banner", map[string]any{"title": map[string]any{"uk": "Знижки"}}); err != nil {
		t.Fatalf("a uk title: %v", err)
	}
	var refused *cms.PageWriteError
	if _, err := site.Layouts().Update(ctx, "banner", map[string]any{"title": map[string]any{"uk": "", "en": "Sale"}}); !errors.As(err, &refused) || len(refused.Errors["values.title.uk"]) == 0 {
		t.Errorf("an empty uk title = %v", err)
	}
}
