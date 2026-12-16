package tests

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
)

// telegramBot saves a bot token with Telegram faked: sendMessage answers
// with send. It returns the fake and the webhook secret the cms registered.
func telegramBot(t *testing.T, client *laraveltest.Client, panel *admintest.Panel, send httpclienttest.Answer, chats ...any) (*httpclienttest.Fake, string) {
	t.Helper()
	http := httpclienttest.New(client).PreventStrayRequests().
		Respond("https://api.telegram.org/*/getMe", httpclienttest.JSON(map[string]any{"ok": true, "result": map[string]any{"username": "site_bot"}})).
		Respond("https://api.telegram.org/*/setWebhook", httpclienttest.JSON(map[string]any{"ok": true})).
		Respond("https://api.telegram.org/*/sendMessage", send)
	saveNotificationSettings(panel, admintest.Bag{"telegram_bot_token": "123:secret", "telegram_chat_ids": chats})
	secret := ""
	for _, req := range http.Sent() {
		if strings.HasSuffix(req.URL, "/setWebhook") {
			var body struct {
				URL    string `json:"url"`
				Secret string `json:"secret_token"`
			}
			_ = json.Unmarshal(req.Body, &body)
			if !strings.HasSuffix(body.URL, "/_cms/telegram/webhook") {
				t.Errorf("webhook url = %q", body.URL)
			}
			secret = body.Secret
		}
	}
	if secret == "" {
		t.Fatal("no webhook was registered")
	}

	return http, secret
}

// botSays posts a private message from chat to the webhook.
func botSays(client *laraveltest.Client, secret string, chat int64, text string) int {
	update := map[string]any{"update_id": 1, "message": map[string]any{
		"message_id": 1, "text": text, "chat": map[string]any{"id": chat, "type": "private"},
	}}

	return client.WithHeader("X-Telegram-Bot-Api-Secret-Token", secret).PostJSON("/_cms/telegram/webhook", update).Status
}

// linkedChat is the first admin's linked chat, "" when none.
func linkedChat(t *testing.T, client *laraveltest.Client) string {
	t.Helper()
	// column reads the value as JSON: a numeric id comes back a number.
	if v := column(t, client, "tbtop_telegram_links", "chat_id", "id", 1); v != nil {
		return fmt.Sprint(v)
	}

	return ""
}

func sentTo(http *httpclienttest.Fake, chat string) int {
	n := 0
	for _, req := range http.Sent() {
		if strings.HasSuffix(req.URL, "/sendMessage") && strings.Contains(string(req.Body), `"chat_id":"`+chat+`"`) {
			n++
		}
	}

	return n
}

// An admin links their own chat from the profile with a single-use link; it
// gets every staff type until they untick Telegram on their Notifications
// tab, a group only the types ticked for Telegram, and /stop unlinks it.
func TestAnAdminLinksTheirOwnTelegram(t *testing.T) {
	client, panel := blogAdmin(t)
	http, secret := telegramBot(t, client, panel, httpclienttest.JSON(map[string]any{"ok": true}), "-100500")

	if got := botSays(client, "wrong", 777, "/start x"); got != 403 {
		t.Fatalf("a wrong secret got %d, want 403", got)
	}
	panel.Page("profile").AssertOK()
	token, _ := column(t, client, "tbtop_telegram_links", "link_token", "id", 1).(string)
	if token == "" {
		t.Fatal("the profile made no link token")
	}
	botSays(client, secret, 777, "/start "+token)
	if got := linkedChat(t, client); got != "777" {
		t.Fatalf("chat = %q, want 777", got)
	}
	botSays(client, secret, 888, "/start "+token)
	if got := linkedChat(t, client); got != "777" {
		t.Fatalf("a used link moved the chat to %q", got)
	}

	// The form's Telegram box is not ticked: the admin's chat gets it, the group not.
	client.Post(contactForm, ada)
	if sentTo(http, "777") != 2 || sentTo(http, "-100500") != 0 {
		t.Errorf("sent to 777 %d (want the link reply and the form), to the group %d", sentTo(http, "777"), sentTo(http, "-100500"))
	}

	panel.Page("profile").AssertOK().Form("notifications").Fill(admintest.Bag{"channels_form_submission": []any{"bell"}}).Submit().AssertHasNoErrors()
	client.Post(contactForm, ada)
	if got := sentTo(http, "777"); got != 2 {
		t.Errorf("a type the admin unpicked still went to their chat (%d sends)", got)
	}

	botSays(client, secret, 777, "/stop")
	if got := linkedChat(t, client); got != "" {
		t.Errorf("/stop left the chat linked: %q", got)
	}
}

// A chat Telegram calls unreachable is marked blocked and skipped, until it
// writes to the bot again.
func TestABlockedTelegramIsSkippedUntilItWritesAgain(t *testing.T) {
	client, panel := blogAdmin(t)
	http, secret := telegramBot(t, client, panel, httpclienttest.JSON(map[string]any{
		"ok": false, "error_code": 403, "description": "Forbidden: bot was blocked by the user",
	}))
	panel.Page("profile").AssertOK()
	token, _ := column(t, client, "tbtop_telegram_links", "link_token", "id", 1).(string)
	botSays(client, secret, 777, "/start "+token)

	client.Post(contactForm, ada)
	if column(t, client, "tbtop_telegram_links", "blocked_at", "id", 1) == nil {
		t.Fatal("an unreachable chat was not marked blocked")
	}
	before := sentTo(http, "777")
	client.Post(contactForm, ada)
	if got := sentTo(http, "777"); got != before {
		t.Errorf("a blocked chat was sent to again")
	}

	botSays(client, secret, 777, "hi")
	if got := column(t, client, "tbtop_telegram_links", "blocked_at", "id", 1); got != nil {
		t.Errorf("a message from the chat left it blocked: %v", got)
	}
}
