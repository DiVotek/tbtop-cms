package tests

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// A publish through the API reaches a webhook that takes page.published,
// signed the Standard Webhooks way; one that takes only forms hears nothing.
func TestAPublishIsSentToItsWebhook(t *testing.T) {
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.Webhooks = true }, nil),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "blog")
	hooks := httpclienttest.New(client).PreventStrayRequests().
		Respond("https://hooks.example.com/*", httpclienttest.JSON(map[string]any{"ok": true}))

	out := client.Command("cms:webhook:add https://hooks.example.com/cms --events=page.published").AssertSuccessful().Stdout
	lines := strings.Split(strings.TrimSpace(out), "\n")
	secret := strings.TrimSpace(lines[len(lines)-1])
	if !strings.HasPrefix(secret, "whsec_") {
		t.Fatalf("secret = %q", secret)
	}
	client.Command("cms:webhook:add https://hooks.example.com/forms --events=form.submitted").AssertSuccessful()
	client.Command("cms:webhook:add https://hooks.example.com/x --events=page.nope").AssertFailed()
	client.Command("cms:webhook:add http://127.0.0.1:8080/hook").AssertFailed()
	client.Command("cms:webhook:add http://localhost/hook").AssertFailed()

	status(t, client.WithToken(goldenToken).PatchJSON(api+"/pages/13", map[string]any{
		"translations": map[string]any{"uk": map[string]any{"name": "Чернетка"}},
	}), 200)
	hooks.AssertNothingSent()
	status(t, client.WithToken(goldenToken).PostJSON(api+"/pages/13/publish", nil), 200)

	sent := hooks.Sent()
	if len(sent) != 1 || sent[0].URL != "https://hooks.example.com/cms" {
		t.Fatalf("sent = %v", len(sent))
	}
	req := sent[0]
	var body struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(req.Body), &body); err != nil || body.Type != "page.published" || body.Data["id"] != float64(13) {
		t.Errorf("body = %s", req.Body)
	}
	ts, _ := strconv.ParseInt(req.Header.Get("webhook-timestamp"), 10, 64)
	want, err := cms.SignWebhook(secret, req.Header.Get("webhook-id"), ts, []byte(req.Body))
	if err != nil || req.Header.Get("webhook-signature") != want {
		t.Errorf("signature %q, want %q (%v)", req.Header.Get("webhook-signature"), want, err)
	}
	n, _ := db.Table("tbtop_webhook_deliveries").WhereEq("status", "delivered").Count(client.Context())
	if n != 1 {
		t.Errorf("%d delivered rows, want 1", n)
	}
}

// A partner that answers 500 is the partner's trouble: on the sync queue the
// visitor still sees their form sent, the team hears of it, the next webhook
// gets its event and the delivery keeps the error; an editor's save goes
// through too.
func TestAFailingWebhookFailsNeitherTheFormNorTheSave(t *testing.T) {
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.Webhooks = true }, nil),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "blog")
	admin := adminUser(t, client, "admin@example.com")
	hooks := httpclienttest.New(client).PreventStrayRequests().
		Respond("https://down.example.com/*", httpclienttest.Status(500)).
		Respond("https://up.example.com/*", httpclienttest.JSON(map[string]any{"ok": true}))
	client.Command("cms:webhook:add https://down.example.com/hook").AssertSuccessful()
	client.Command("cms:webhook:add https://up.example.com/hook").AssertSuccessful()

	client.From("http://example.com/").Post(contactForm, ada).AssertRedirectBackWithoutErrors()
	if got := column(t, client, "tbtop_form_submissions", "status", "id", 1); got != "handled" {
		t.Errorf("submission status = %v, want handled", got)
	}
	if n, _ := db.Table("notifications").WhereEq("notifiable_id", admin.ID).Count(client.Context()); n != 1 {
		t.Errorf("the team heard of the submission %d times, want once", n)
	}
	hooks.AssertSentCount(2)

	status(t, client.WithToken(goldenToken).PatchJSON(api+"/pages/13", map[string]any{
		"translations": map[string]any{"uk": map[string]any{"name": "Чернетка"}},
	}), 200)
	hooks.AssertSentCount(4)

	for id, want := range map[int]string{1: "failed", 2: "delivered"} {
		n, _ := db.Table("tbtop_webhook_deliveries").WhereEq("webhook_id", id).WhereEq("status", want).Count(client.Context())
		if n != 2 {
			t.Errorf("webhook %d has %d %s deliveries, want 2", id, n, want)
		}
	}
	if got := column(t, client, "tbtop_webhook_deliveries", "error", "webhook_id", 1); got != "HTTP 500" {
		t.Errorf("the delivery's error = %v, want HTTP 500", got)
	}
}
