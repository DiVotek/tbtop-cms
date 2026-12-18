package tests

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

type indexNowBody struct {
	Host        string   `json:"host"`
	Key         string   `json:"key"`
	KeyLocation string   `json:"keyLocation"`
	URLList     []string `json:"urlList"`
}

// indexNowClient is the blog in production with IndexNow on, and the fake
// endpoint answering status.
func indexNowClient(t *testing.T, status int) (*laraveltest.Client, *httpclienttest.Fake) {
	t.Helper()
	client := newTestClient(t, bootstrap.Options(), testEnv(t, "APP_ENV", "production", "APP_URL", "http://example.com"), laraveltest.RefreshDatabase)
	seedScenario(t, client, "blog")
	fake := httpclienttest.New(client).PreventStrayRequests().
		Respond(cms.IndexNowEndpoint, httpclienttest.Status(status))
	res := client.WithToken(goldenToken).PatchJSON(api+"/settings/seo", map[string]any{"values": map[string]any{"seo_indexnow_enabled": true}})
	res.AssertOK()

	return client, fake
}

func indexNowSent(t *testing.T, fake *httpclienttest.Fake) []indexNowBody {
	t.Helper()
	var out []indexNowBody
	for _, req := range fake.Sent() {
		var body indexNowBody
		if err := json.Unmarshal([]byte(req.Body), &body); err != nil {
			t.Fatal(err)
		}
		out = append(out, body)
	}

	return out
}

// A published, changed, renamed or unpublished page is sent in every locale
// it has a path in, with the key the site serves; a draft that stays one
// and a noindex page are not.
func TestIndexNowSubmitsPublicPageChanges(t *testing.T) {
	client, fake := indexNowClient(t, 200)
	as := client.WithToken(goldenToken)

	status(t, as.PatchJSON(api+"/pages/13", map[string]any{"translations": map[string]any{"uk": map[string]any{"name": "Чернетка"}}}), 200)
	status(t, as.PatchJSON(api+"/pages/12", map[string]any{"translations": map[string]any{"en": map[string]any{"name": "Noindex"}}}), 200)
	fake.AssertNothingSent()

	status(t, as.PostJSON(api+"/pages/13/publish", nil), 200)
	sent := indexNowSent(t, fake)
	if len(sent) != 1 {
		t.Fatalf("%d requests, want 1", len(sent))
	}
	got := sent[0]
	want := []string{"http://example.com/blog/draft-post", "http://example.com/uk/bloh/draft-post"}
	if got.Host != "example.com" || len(got.Key) != 32 || got.KeyLocation != "http://example.com/"+got.Key+".txt" || !sameSet(got.URLList, want) {
		t.Errorf("body = %+v", got)
	}
	res := client.Get("/" + got.Key + ".txt").AssertOK()
	if res.Body != got.Key || res.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("key file = %q %q", res.Body, res.Header.Get("Content-Type"))
	}
	client.Get("/0123456789abcdef0123456789abcdef.txt").AssertNotFound()

	status(t, as.PatchJSON(api+"/pages/11", map[string]any{"translations": map[string]any{"en": map[string]any{"slug": "renamed"}}}), 200)
	var urls []string
	for _, body := range indexNowSent(t, fake)[1:] {
		urls = append(urls, body.URLList...)
	}
	for _, u := range []string{"http://example.com/blog/first-post", "http://example.com/blog/renamed", "http://example.com/uk/bloh/pershyy-dopys"} {
		if !slices.Contains(urls, u) {
			t.Errorf("the rename sent %v, missing %s", urls, u)
		}
	}

	before := len(fake.Sent())
	status(t, as.PostJSON(api+"/pages/14/unpublish", nil), 200) // scheduled, never live: nothing to say
	if len(fake.Sent()) != before {
		t.Errorf("a page that was never live was sent")
	}
	status(t, as.PostJSON(api+"/pages/13/unpublish", nil), 200)
	if last := indexNowSent(t, fake); !slices.Contains(last[len(last)-1].URLList, "http://example.com/blog/draft-post") {
		t.Errorf("unpublish sent %v", last[len(last)-1].URLList)
	}
	if n, _ := db.Table("tbtop_indexnow_urls").WhereNull("submitted_at").Count(client.Context()); n != 0 {
		t.Errorf("%d rows still pending", n)
	}
	client.Command("cms:doctor").AssertOutputContains("[OK] IndexNow: The last submission")
}

// Nothing is sent, and the key file is gone, while the site is closed to
// search engines or outside production; a host's own URL goes out with the
// key like a page's.
func TestIndexNowWaitsForAnOpenProductionSite(t *testing.T) {
	client, fake := indexNowClient(t, 202)
	ctx := client.Context()
	if err := cms.From(ctx).IndexNow(ctx, "/shop/plaid", "https://example.com/x"); err != nil {
		t.Fatal(err)
	}
	sent := indexNowSent(t, fake)
	if len(sent) != 2 || !sameSet(append(sent[0].URLList, sent[1].URLList...), []string{"http://example.com/shop/plaid", "https://example.com/x"}) {
		t.Fatalf("sent = %+v", sent)
	}
	key := sent[0].Key

	status(t, client.WithToken(goldenToken).PatchJSON(api+"/settings/seo", map[string]any{"values": map[string]any{"seo_indexing_enabled": false}}), 200)
	publishDraft(t, client)
	if len(fake.Sent()) != 2 {
		t.Errorf("sent while indexing is off")
	}
	client.Get("/" + key + ".txt").AssertNotFound()

	staging := newClient(t)
	seedScenario(t, staging, "blog")
	none := httpclienttest.New(staging).PreventStrayRequests()
	status(t, staging.WithToken(goldenToken).PatchJSON(api+"/settings/seo", map[string]any{"values": map[string]any{"seo_indexnow_enabled": true}}), 200)
	publishDraft(t, staging)
	none.AssertNothingSent()
}

// A page whose publish time goes by is sent by the scheduler, with no write;
// an editor's redirect sends its from address in its locale.
func TestIndexNowSendsScheduledPagesAndRedirects(t *testing.T) {
	client, fake := indexNowClient(t, 200)
	last := func() []string {
		sent := indexNowSent(t, fake)
		if len(sent) == 0 {
			return nil
		}

		return sent[len(sent)-1].URLList
	}

	status(t, client.WithToken(goldenToken).PostJSON(api+"/redirects", map[string]any{"from_path": "/old-promo", "to_path": "/bloh/pershyy-dopys", "locale": "uk"}), 201)
	if got := last(); !sameSet(got, []string{"http://example.com/uk/old-promo"}) {
		t.Errorf("the redirect sent %v", got)
	}

	client.TravelTo(time.Date(2026, 2, 1, 9, 0, 30, 0, time.UTC)) // the future post goes live at 09:00
	client.Command("schedule:run").AssertSuccessful()
	if got := last(); !sameSet(got, []string{"http://example.com/blog/future-post", "http://example.com/uk/bloh/future-post"}) {
		t.Errorf("the scheduled page sent %v", got)
	}
	before := len(fake.Sent())
	client.TravelTo(time.Date(2026, 2, 1, 9, 2, 0, 0, time.UTC))
	client.Command("schedule:run").AssertSuccessful()
	if len(fake.Sent()) != before {
		t.Errorf("a later run sent the page again: %v", last())
	}
}

// A refusal is kept for the settings page and doctor; the save still works.
func TestIndexNowRefusalIsReported(t *testing.T) {
	client, _ := indexNowClient(t, 403)
	publishDraft(t, client)
	client.Command("cms:doctor").AssertOutputContains("[WARN] IndexNow: The last submission")
	panel := admintest.New(t, client.ActingAs(adminUser(t, client, "owner@example.com")).Client, "/admin")
	if body := panel.Page("cms/seo-settings").AssertOK().Response().Body; !strings.Contains(body, "refused, HTTP 403") || !strings.Contains(body, ".txt") {
		t.Errorf("the Indexing tab does not show the refusal and the key file")
	}
}

// publishDraft publishes the blog's draft, named in both locales.
func publishDraft(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	as := client.WithToken(goldenToken)
	status(t, as.PatchJSON(api+"/pages/13", map[string]any{"translations": map[string]any{"uk": map[string]any{"name": "Чернетка"}}}), 200)
	status(t, as.PostJSON(api+"/pages/13/publish", nil), 200)
}

func sameSet(got, want []string) bool {
	return len(got) == len(want) && !slices.ContainsFunc(want, func(w string) bool { return !slices.Contains(got, w) })
}
