package tests

import (
	"net/url"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
)

const contactForm = "/_cms/forms/en/1/01JGOLDEN00000000000FORM01"

var ada = url.Values{"name": {"Ada"}, "email": {"ada@example.test"}, "message": {"Hello <there>"}}

// blogAdmin is the blog with its forms, behind the admin panel.
func blogAdmin(t *testing.T) (*laraveltest.Client, *admintest.Panel) {
	t.Helper()
	client := formClient(t)
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))

	return client, admintest.New(t, client.Client, "/admin")
}

func saveNotificationSettings(panel *admintest.Panel, bag admintest.Bag) {
	panel.Page("cms/notification-settings").AssertOK().Form("notificationSettings").Fill(bag).
		Submit().AssertHasNoErrors().AssertNotified("Settings saved.")
}

// By default a submission rings the bell of every admin.
func TestASubmissionRingsTheBell(t *testing.T) {
	client, _ := blogAdmin(t)
	client.Post(contactForm, ada)

	if got := column(t, client, "tbtop_form_submissions", "status", "id", 1); got != "handled" {
		t.Errorf("status = %v, want handled", got)
	}
	if got := column(t, client, "tbtop_bell_notifications", "title"); got != "New form submission" {
		t.Errorf("bell title = %v", got)
	}
	body := column(t, client, "tbtop_bell_notifications", "body").(string)
	if body != "Ada\nada@example.test\nPage: Home" {
		t.Errorf("bell body = %q", body)
	}
	if got := column(t, client, "tbtop_notification_log", "status", "channel", "bell"); got != "sent" {
		t.Errorf("log status = %v", got)
	}
	list := client.GetJSON("/admin/api/notifications").AssertOK().Body
	if !strings.Contains(list, "New form submission") || !strings.Contains(list, "/admin/cms/submissions/1") {
		t.Errorf("the bell lacks the submission: %s", truncate(list))
	}
}

// Mail and Telegram go out when configured; the token is stored encrypted.
func TestASubmissionIsMailedAndSentToTelegram(t *testing.T) {
	client, panel := blogAdmin(t)
	mails := mailtest.New(client)
	http := httpclienttest.New(client).PreventStrayRequests().
		Respond("https://api.telegram.org/*", httpclienttest.JSON(map[string]any{"ok": true}))
	saveNotificationSettings(panel, admintest.Bag{
		"channels_form_submission": []any{"mail", "telegram"},
		"mail_recipients":          []any{"ops@example.test", "not-an-email"},
		"telegram_bot_token":       "123:secret",
		"telegram_chat_ids":        []any{"42 # Ops"},
	})
	if token := column(t, client, "tbtop_settings", "value", "key", "notifications.telegram.bot_token"); strings.Contains(token.(string), "123:secret") {
		t.Errorf("the bot token is stored in clear: %v", token)
	}
	panel.Page("cms/notification-settings").AssertFieldValue("telegram_bot_token", nil)

	client.Post(contactForm, ada)

	if got := column(t, client, "tbtop_form_submissions", "status", "id", 1); got != "handled" {
		t.Errorf("status = %v, want handled (error %v)", got, column(t, client, "tbtop_form_submissions", "error", "id", 1))
	}
	emails := mails.Emails()
	if len(emails) != 1 || emails[0].To[0].Email != "ops@example.test" || !strings.Contains(emails[0].HTML, "Hello &lt;there&gt;") {
		t.Errorf("mails = %+v", emails)
	}
	http.AssertSent(func(req *httpclienttest.Request) bool {
		return strings.Contains(req.URL, "/bot123:secret/sendMessage") && strings.Contains(string(req.Body), `"chat_id":"42"`)
	})
}

// A channel that fails marks the row failed; once fixed, a retry delivers it.
func TestAFailedDeliveryIsRetriedFromTheInbox(t *testing.T) {
	client, panel := blogAdmin(t)
	httpclienttest.New(client).PreventStrayRequests().
		Respond("https://api.telegram.org/*", httpclienttest.JSON(map[string]any{"ok": false, "description": "chat not found"}))
	saveNotificationSettings(panel, admintest.Bag{
		"channels_form_submission": []any{"bell", "mail", "telegram"},
		"telegram_bot_token":       "123:secret",
		"telegram_chat_ids":        []any{"42"},
	})
	client.Post(contactForm, ada)
	want := "Mail notifications are enabled but no recipients are configured. | Telegram delivery failed: chat 42: Telegram API error (sendMessage): chat not found"
	if got := column(t, client, "tbtop_form_submissions", "error", "id", 1); got != want {
		t.Errorf("error = %v", got)
	}

	saveNotificationSettings(panel, admintest.Bag{"channels_form_submission": []any{"bell"}})
	page := panel.Page("cms/submissions/{submission}", admintest.Params{"submission": 1}).AssertOK()
	page.CallAction("retrySubmission").AssertNotified("Submission retried successfully")
	if got := column(t, client, "tbtop_form_submissions", "status", "id", 1); got != "handled" {
		t.Errorf("status = %v, want handled", got)
	}
	panel.Page("cms/submissions/{submission}", admintest.Params{"submission": 1}).AssertActionHidden("retrySubmission")
	if n, _ := db.Table("tbtop_bell_notifications").Count(client.Context()); n != 2 {
		t.Errorf("%d bell entries, want 2 (the submit and the retry)", n)
	}
}

// A retry runs a handler that failed after its save again; it still fails.
func TestARetryRunsAFailedHandlerAgain(t *testing.T) {
	client, panel := blogAdmin(t)
	post(client, "cb1", url.Values{"phone": {"000"}})
	panel.Page("cms/submissions/{submission}", admintest.Params{"submission": 1}).
		CallAction("retrySubmission").AssertNotified("Retry failed: the CRM is down", "error")
	if n, _ := db.Table("tbtop_bell_notifications").Count(client.Context()); n != 0 {
		t.Errorf("the team was told about a submission the block did not take")
	}
}

// A saved bot token is kept when the field is left alone and removed by Clear.
func TestTheBotTokenIsKeptOrCleared(t *testing.T) {
	client, panel := blogAdmin(t)
	stored := func() int {
		n, _ := db.Table("tbtop_settings").WhereEq("key", "notifications.telegram.bot_token").Count(client.Context())

		return n
	}
	saveNotificationSettings(panel, admintest.Bag{"telegram_bot_token": "123:secret"})
	sealed := column(t, client, "tbtop_settings", "value", "key", "notifications.telegram.bot_token")

	saveNotificationSettings(panel, admintest.Bag{"telegram_chat_ids": []any{"42"}})
	if got := column(t, client, "tbtop_settings", "value", "key", "notifications.telegram.bot_token"); got != sealed {
		t.Errorf("a save without the token changed it: %v", got)
	}

	saveNotificationSettings(panel, admintest.Bag{"telegram_bot_token": nil})
	if n := stored(); n != 0 {
		t.Errorf("Clear left the bot token saved")
	}
}

// A host group's secret password is stored encrypted, like the bot token.
func TestAGroupSecretIsStoredEncrypted(t *testing.T) {
	client, panel := blogAdmin(t)
	panel.Page("cms/settings/shop").Form("settingsGroup").Fill(admintest.Bag{"api_key": "sk_live_1"}).
		Submit().AssertHasNoErrors()
	sealed, _ := column(t, client, "tbtop_settings", "value", "key", "shop.api_key").(string)
	if sealed == "" || strings.Contains(sealed, "sk_live_1") {
		t.Fatalf("shop.api_key = %q, want it encrypted", sealed)
	}
	if plain, err := crypt.DecryptString(client.Context(), sealed); err != nil || plain != "sk_live_1" {
		t.Errorf("decrypted = %q, %v", plain, err)
	}
	panel.Page("cms/settings/shop").AssertFieldValue("api_key", nil)
}
