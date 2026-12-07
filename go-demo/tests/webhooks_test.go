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
