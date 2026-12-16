package tests

import (
	"context"
	"html/template"
	"io/fs"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"demo/bootstrap"
	"demo/resources"
	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/notification"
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

// Settings → Notifications names the built-in channels in the admin's
// language.
func TestTheChannelsAreNamedInTheAdminsLanguage(t *testing.T) {
	client, panel := blogAdmin(t)
	if _, err := db.Table("tbtop_user_profiles").Update(client.Context(), db.Values{"locale": "uk"}); err != nil {
		t.Fatal(err)
	}
	body := panel.Page("cms/notification-settings").AssertOK().Response().Body
	if !strings.Contains(body, `"label":"Дзвіночок"`) || strings.Contains(body, `"label":"Bell"`) {
		t.Errorf("the bell channel is not named in Ukrainian: %s", truncate(body))
	}
}

// By default a submission rings the bell of every admin, each a row of
// Laravel's notifications table in the admin's own language (PHP sends one
// per admin through the database channel).
func TestASubmissionRingsTheBellOfEveryAdmin(t *testing.T) {
	client, _ := blogAdmin(t)
	editor := adminUser(t, client, "editor@example.com")
	if _, err := db.Table("tbtop_user_profiles").WhereEq("user_id", editor.ID).Update(client.Context(), db.Values{"locale": "uk"}); err != nil {
		t.Fatal(err)
	}
	client.Post(contactForm, ada)

	if got := column(t, client, "tbtop_form_submissions", "status", "id", 1); got != "handled" {
		t.Errorf("status = %v, want handled (error %v)", got, column(t, client, "tbtop_form_submissions", "error", "id", 1))
	}
	admins, _ := db.Table("tbtop_user_profiles").Count(client.Context())
	if n, _ := db.Table("notifications").Count(client.Context()); admins < 2 || n != admins {
		t.Fatalf("%d notifications, want one per admin (%d)", n, admins)
	}
	owner := user(t, client, "admin@example.com")
	data := column(t, client, "notifications", "data", "notifiable_id", owner.ID).(map[string]any)
	if data["title"] != "New form submission" || data["body"] != "Ada\nada@example.test\nPage: Home" {
		t.Errorf("owner's entry = %v", data)
	}
	if got := column(t, client, "notifications", "notifiable_type", "notifiable_id", owner.ID); got != `App\Models\User` {
		t.Errorf("notifiable_type = %v", got)
	}
	uk := column(t, client, "notifications", "data", "notifiable_id", editor.ID).(map[string]any)
	if uk["title"] != "Нова заявка з форми" || !strings.Contains(uk["body"].(string), "Сторінка: ") {
		t.Errorf("the uk admin's entry = %v", uk)
	}

	list := client.GetJSON("/admin/api/notifications").AssertOK().Body
	if !strings.Contains(list, "New form submission") || !strings.Contains(list, "/admin/cms/submissions/1") || strings.Contains(list, "Нова заявка") {
		t.Errorf("the owner's bell = %s", truncate(list))
	}
	editorList := client.ActingAs(editor).GetJSON("/admin/api/notifications").AssertOK().Body
	if !strings.Contains(editorList, "Нова заявка з форми") || !strings.Contains(editorList, "Переглянути заявку") {
		t.Errorf("the editor's bell = %s", truncate(editorList))
	}
}

// A mail address belongs to no admin: it reads the panel's default language.
func TestAMailReadsThePanelLanguage(t *testing.T) {
	client, panel := blogAdmin(t)
	mails := mailtest.New(client)
	saveNotificationSettings(panel, admintest.Bag{
		"channels_form_submission": []any{"mail"},
		"mail_recipients":          []any{"ops@example.test"},
	})
	client.Post(contactForm, ada)
	emails := mails.Emails()
	if len(emails) != 1 || emails[0].Subject != "New form submission" || !strings.Contains(emails[0].HTML, "<strong>Submitted:</strong>") {
		t.Errorf("mails = %+v", emails)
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
		Respond("https://api.telegram.org/*/getMe", httpclienttest.JSON(map[string]any{"ok": true})).
		Respond("https://api.telegram.org/*/setWebhook", httpclienttest.JSON(map[string]any{"ok": true})).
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
	admins, _ := db.Table("tbtop_user_profiles").Count(client.Context())
	if n, _ := db.Table("notifications").Count(client.Context()); n != 2*admins {
		t.Errorf("%d bell entries, want %d (the submit and the retry, each admin)", n, 2*admins)
	}
}

// A retry runs a handler that failed after its save again; it still fails.
func TestARetryRunsAFailedHandlerAgain(t *testing.T) {
	client, panel := blogAdmin(t)
	post(client, "cb1", url.Values{"phone": {"000"}})
	panel.Page("cms/submissions/{submission}", admintest.Params{"submission": 1}).
		CallAction("retrySubmission").AssertNotified("Retry failed: the CRM is down", "error")
	if n, _ := db.Table("notifications").Count(client.Context()); n != 0 {
		t.Errorf("the team was told about a submission the block did not take")
	}
}

// A saved bot token is kept when the field is left alone and removed by Clear.
func TestTheBotTokenIsKeptOrCleared(t *testing.T) {
	client, panel := blogAdmin(t)
	httpclienttest.New(client).PreventStrayRequests().
		Respond("https://api.telegram.org/*", httpclienttest.JSON(map[string]any{"ok": true}))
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
	if plain, err := cms.Secret(client.Context(), "shop.api_key"); err != nil || plain != "sk_live_1" {
		t.Errorf("cms.Secret = %q, %v", plain, err)
	}
	if plain, err := cms.Secret(client.Context(), "shop.missing"); err != nil || plain != "" {
		t.Errorf("cms.Secret of an unset key = %q, %v", plain, err)
	}
}

// A host notification reaches the same team as a submission: every admin's
// bell in their own language, the staff addresses and the Telegram chats in
// the panel's; AdminURL is the absolute link into the panel.
func TestStaffRecipientsAreTheSubmissionsTeam(t *testing.T) {
	client, _ := blogAdmin(t)
	editor := adminUser(t, client, "editor@example.com")
	ctx := client.Context()
	if _, err := db.Table("tbtop_user_profiles").WhereEq("user_id", editor.ID).Update(ctx, db.Values{"locale": "uk"}); err != nil {
		t.Fatal(err)
	}
	setSetting(t, client, "notifications.mail.recipients", `"ops@example.test, not an address"`)
	setSetting(t, client, "notifications.telegram.bot_token", `"sealed"`)
	setSetting(t, client, "notifications.telegram.chat_ids", `"-100123"`)
	staleContent(t, client)

	site := cms.From(ctx)
	staff, err := site.StaffRecipients(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range staff {
		if r.Audience != cms.AudienceStaff {
			t.Errorf("%+v is not staff", r)
		}
		switch {
		case r.Bell == strconv.FormatInt(editor.ID, 10):
			got = append(got, "bell:editor:"+r.Locale)
		case r.Bell != "":
			got = append(got, "bell:"+r.Locale)
		case r.Email != "":
			got = append(got, "mail:"+r.Email+":"+r.Locale)
		case r.ChatID != "":
			got = append(got, "telegram:"+r.ChatID+":"+r.Locale)
		}
	}
	if want := "bell:en,bell:en,bell:editor:uk,mail:ops@example.test:en,telegram:-100123:en"; strings.Join(got, ",") != want {
		t.Errorf("StaffRecipients = %s, want %s", strings.Join(got, ","), want)
	}
	if got := site.AdminURL("/shop/orders/42"); got != "http://localhost/admin/shop/orders/42" {
		t.Errorf("AdminURL = %s", got)
	}
}

// The header carries the bell, the inbox with its unread count, the
// view-site link and the profile menu, as PHP CmsChrome.
func TestTheHeaderHasTheBellAndTheInbox(t *testing.T) {
	client, panel := landingAdmin(t)
	insertSubmission(t, client, 1, `{"name":"Ada"}`, "1")
	body := panel.Page("cms/pages").AssertOK().Response().Body
	for _, want := range []string{`"kind":"notifications"`, `"name":"inbox"`, `"/admin/cms/submissions"`, `"name":"view-site"`, `"kind":"userMenu"`} {
		if !strings.Contains(body, want) {
			t.Errorf("header lacks %s", want)
		}
	}
}

// A host restyles a built-in notification with its own copy of the view at
// resources/views/vendor/tbtop-cms/…: the copy reads the documented payload
// (ids included) and the functions the host adds through ViewFuncs.
func TestAHostOverridesANotificationView(t *testing.T) {
	options := bootstrap.Options()
	app, err := fs.ReadFile(resources.Views, "app.html")
	if err != nil {
		t.Fatal(err)
	}
	options.Views = fstest.MapFS{
		"app.html": {Data: app},
		"vendor/tbtop-cms/notifications/form-submission/mail.html": {Data: []byte(
			`<h1>{{shopName}}</h1><p>#{{.SubmissionID}} on page {{.PageID}}: {{.LeadName}}</p>` +
				`<p>{{cmsT .ReaderLocale "notifications.mail.fields.page"}}</p>`)},
	}
	options.ViewFuncs = func(context.Context) template.FuncMap {
		return template.FuncMap{"shopName": func() string { return "Plaid & Co" }}
	}
	client := newTestClient(t, options, testEnv(t, "DATABASE_URL", "sqlite:storage/testing.sqlite"), laraveltest.RefreshDatabase)
	seedScenario(t, client, "blog")
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))
	panel := admintest.New(t, client.Client, "/admin")
	mails := mailtest.New(client)
	saveNotificationSettings(panel, admintest.Bag{
		"channels_form_submission": []any{"mail", "bell"},
		"mail_recipients":          []any{"ops@example.test"},
	})
	client.Post(contactForm, ada)

	emails := mails.Emails()
	if len(emails) != 1 || emails[0].HTML != "<h1>Plaid &amp; Co</h1><p>#1 on page 1: Ada</p><p>Page</p>" {
		t.Errorf("mails = %+v", emails)
	}
	owner := user(t, client, "admin@example.com")
	data := column(t, client, "notifications", "data", "notifiable_id", owner.ID).(map[string]any)
	if data["body"] != "Ada\nada@example.test\nPage: Home" {
		t.Errorf("the bell keeps the built-in short view: %v", data)
	}
}

// orderShipped is a host notification on the cms's channels.
type orderShipped struct {
	Number   string
	Channels []string
}

func (n orderShipped) Messages(to cms.Recipient) (notification.Messages, error) {
	return cms.Messages(n.Channels,
		mail.Message{Subject: "Order " + n.Number + " shipped", HTML: "<p>On its way.</p>"},
		cms.Short{
			Title: "Order " + n.Number + " shipped", Body: "<b>Order " + n.Number + " shipped</b>\nTo " + to.Locale,
			Action: &cms.NotificationAction{Label: "Open", URL: "http://localhost/admin/shop/orders/" + n.Number},
		}), nil
}

// A host sends its own notification with laravel-go to the cms's team:
// mail through the app's mailer, the bell through the cms's channel, only
// on the channels it enables.
func TestAHostNotificationGoesOutOnTheCmsChannels(t *testing.T) {
	client, _ := blogAdmin(t)
	mails := mailtest.New(client)
	setSetting(t, client, "notifications.mail.recipients", `"ops@example.test"`)
	ctx := client.Context()
	site := cms.From(ctx)
	staff, err := site.StaffRecipients(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := notification.Send(ctx, orderShipped{Number: "42", Channels: []string{"bell", "mail"}}, staff...); err != nil {
		t.Fatal(err)
	}

	if emails := mails.Emails(); len(emails) != 1 || emails[0].To[0].Email != "ops@example.test" || emails[0].Subject != "Order 42 shipped" {
		t.Errorf("mails = %+v", emails)
	}
	owner := user(t, client, "admin@example.com")
	data := column(t, client, "notifications", "data", "notifiable_id", owner.ID).(map[string]any)
	if data["title"] != "Order 42 shipped" || data["body"] != "To en" {
		t.Errorf("the owner's bell = %v", data)
	}

	before, _ := db.Table("notifications").Count(ctx)
	if err := notification.Send(ctx, orderShipped{Number: "43", Channels: []string{"mail"}}, staff...); err != nil {
		t.Fatal(err)
	}
	if after, _ := db.Table("notifications").Count(ctx); after != before {
		t.Errorf("the bell rang on a channel the type did not enable")
	}
}

// leadArrived is a host's own form.submission: the bell only, its own words.
type leadArrived struct{ cms.FormSubmissionNotification }

func (n leadArrived) Messages(to cms.Recipient) (notification.Messages, error) {
	p := n.Payloads[to.Locale]

	return cms.Messages([]string{"bell"}, mail.Message{}, cms.Short{
		Title: "Lead #" + strconv.FormatInt(p.SubmissionID, 10), Body: p.LeadName + " wrote",
	}), nil
}

// A host replaces a built-in notification with its own class: each send of
// the key goes out as the host's, built from the built-in's data.
func TestAHostReplacesTheSubmissionNotification(t *testing.T) {
	options := bootstrap.OptionsWith(func(c *cms.Config) {
		c.Notifications.FormSubmission = func(n cms.FormSubmissionNotification) notification.Notification[cms.Recipient] {
			return leadArrived{n}
		}
	}, nil)
	client := newTestClient(t, options, testEnv(t, "DATABASE_URL", "sqlite:storage/testing.sqlite"), laraveltest.RefreshDatabase)
	seedScenario(t, client, "blog")
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))
	mails := mailtest.New(client)
	saveNotificationSettings(admintest.New(t, client.Client, "/admin"), admintest.Bag{
		"channels_form_submission": []any{"mail", "bell"},
		"mail_recipients":          []any{"ops@example.test"},
	})
	client.Post(contactForm, ada)

	if emails := mails.Emails(); len(emails) != 0 {
		t.Errorf("the built-in mail went out: %+v", emails)
	}
	owner := user(t, client, "admin@example.com")
	data := column(t, client, "notifications", "data", "notifiable_id", owner.ID).(map[string]any)
	if data["title"] != "Lead #1" || data["body"] != "Ada wrote" {
		t.Errorf("the owner's bell = %v", data)
	}
	if got := column(t, client, "tbtop_form_submissions", "status", "id", 1); got != "handled" {
		t.Errorf("status = %v", got)
	}
}
