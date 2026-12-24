package tests

import (
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/bootstrap"
	"demo/models"
)

// editorAdmin is the landing scenario with Config.Roles on and a panel that
// grants a cms admin only the abilities listed.
func editorAdmin(t *testing.T, granted ...string) *admintest.Panel {
	t.Helper()

	return admintest.New(t, editorClient(t, granted...).Client, "/admin")
}

// editorClient is editorAdmin's signed-in client, for calls outside a page.
func editorClient(t *testing.T, granted ...string) *laraveltest.Client {
	t.Helper()
	abilities := admin.Abilities{}
	for _, a := range granted {
		abilities[a] = func(any, ...any) bool { return true }
	}
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.Roles = true }, func(p *admin.Panel) { p.Abilities = abilities }),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "landing")
	return client.ActingAs(adminUser(t, client, "editor@example.com"))
}

// With Config.Roles on, an editor who holds only the pages ability edits
// pages, but the inbox, settings and design sections answer 403 and leave
// the nav, the header and the dashboard, and a block cannot be made shared
// (PHP CmsAbilities).
func TestRolesLimitAnEditorToTheSectionsTheyMayUse(t *testing.T) {
	panel := editorAdmin(t, cms.AbilityPages)

	editor := pageEditor(panel, 1).AssertActionHidden("shareBlock_" + hero)
	body := editor.Response().Body
	for _, gone := range []string{"/admin/cms/submissions", "/admin/cms/shared-blocks", "/admin/cms/redirects", "/admin/cms/site-settings"} {
		if strings.Contains(body, `"`+gone+`"`) {
			t.Errorf("the nav or header still links %s", gone)
		}
	}
	if dash := panel.Page("dashboard").AssertOK().Response().Body; strings.Contains(dash, "dashboardLatestSubmissions") {
		t.Error("the dashboard still lists the submissions")
	}
	for _, path := range []string{"cms/submissions", "cms/shared-blocks", "cms/redirects", "cms/site-settings", "cms/layouts"} {
		panel.Page(path).AssertForbidden()
	}
}

// Granted the design ability too, the editor shares blocks and opens the
// shared blocks, and still not the inbox.
func TestTheDesignAbilityOpensSharedBlocks(t *testing.T) {
	panel := editorAdmin(t, cms.AbilityPages, cms.AbilityDesign)

	pageEditor(panel, 1).AssertActionVisible("shareBlock_" + hero).
		CallAction("shareBlock_" + hero).AssertNotified("Shared: edit it on its own page from now on.")
	panel.Page("cms/shared-blocks").AssertOK()
	panel.Page("cms/submissions").AssertForbidden()
}

// Without Config.Roles every cms admin sees every section, whatever the
// panel's abilities say.
func TestWithoutRolesEveryCmsAdminSeesEverySection(t *testing.T) {
	_, panel := landingAdmin(t)
	for _, path := range []string{"cms/submissions", "cms/shared-blocks", "cms/redirects", "cms/site-settings"} {
		panel.Page(path).AssertOK()
	}
	if !strings.Contains(panel.Page("dashboard").AssertOK().Response().Body, "dashboardLatestSubmissions") {
		t.Error("the dashboard lacks the submissions")
	}
}

// With Config.Roles on, a notification about a section goes only to the
// admins who may open it, on every channel an admin has: the bell, their
// account's mail (their own pick included) and their own Telegram. A shared
// address and a group belong to no admin and keep getting it.
func TestANotificationSkipsAnAdminWithoutItsSection(t *testing.T) {
	for name, configure := range map[string]func(*cms.Config){
		"Config.UserByID":      func(c *cms.Config) { c.UserByID = models.UserByID },
		"the MCP server's own": func(*cms.Config) {},
	} {
		t.Run(name, func(t *testing.T) {
			abilities := admin.Abilities{}
			for _, a := range cms.Abilities {
				abilities[a] = func(user any, _ ...any) bool { return user.(*models.User).Email == "admin@example.com" }
			}
			abilities[cms.AbilityPages] = func(any, ...any) bool { return true }
			client := newTestClient(t,
				bootstrap.OptionsWith(func(c *cms.Config) {
					c.Roles = true
					configure(c)
				}, func(p *admin.Panel) { p.Abilities = abilities }),
				testEnv(t),
				laraveltest.RefreshDatabase,
			)
			seedScenario(t, client, "blog")
			ctx := client.Context()
			owner, editor := adminUser(t, client, "admin@example.com"), adminUser(t, client, "editor@example.com")
			sealed, err := crypt.EncryptString(ctx, "123:secret")
			if err != nil {
				t.Fatal(err)
			}
			setSetting(t, client, "notifications.telegram.bot_token", `"`+sealed+`"`)
			setSetting(t, client, "notifications.telegram.chat_ids", `["-100"]`)
			setSetting(t, client, "notifications.form.submission.channels", `["bell","mail","telegram"]`)
			setSetting(t, client, "notifications.mail.recipients", `[{"email":"ops@example.test","types":["form.submission"]}]`)
			staleContent(t, client)
			for chat, u := range map[string]int64{"1": owner.ID, "2": editor.ID} {
				if err := db.Table("tbtop_telegram_links").Insert(ctx, db.Values{"user_id": u, "chat_id": chat}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.Table("tbtop_user_profiles").WhereEq("user_id", editor.ID).Update(ctx, db.Values{
				"notifications": `{"form.submission":["bell","mail","telegram"]}`,
			}); err != nil {
				t.Fatal(err)
			}
			mails := mailtest.New(client)
			chats := httpclienttest.New(client).PreventStrayRequests().
				Respond("https://api.telegram.org/*", httpclienttest.JSON(map[string]any{"ok": true}))

			client.Post(contactForm, ada)

			if got := column(t, client, "tbtop_form_submissions", "status", "id", 1); got != "handled" {
				t.Errorf("status = %v, want handled (error %v)", got, column(t, client, "tbtop_form_submissions", "error", "id", 1))
			}
			for id, want := range map[int64]int64{owner.ID: 1, editor.ID: 0} {
				if n, _ := db.Table("notifications").WhereEq("notifiable_id", id).Count(ctx); int64(n) != want {
					t.Errorf("admin %d has %d bell entries, want %d", id, n, want)
				}
			}
			for address, want := range map[string]int{"admin@example.com": 1, "editor@example.com": 0, "ops@example.test": 1} {
				if got := len(mailsTo(mails, address)); got != want {
					t.Errorf("%d mails to %s, want %d", got, address, want)
				}
			}
			for chat, want := range map[string]int{"1": 1, "2": 0, "-100": 1} {
				got := 0
				for _, req := range chats.Sent() {
					if strings.Contains(string(req.Body), `"chat_id":"`+chat+`"`) {
						got++
					}
				}
				if got != want {
					t.Errorf("%d messages to chat %s, want %d", got, chat, want)
				}
			}

			// The profile offers only the types the admin may get.
			if body := admintest.New(t, client.ActingAs(editor).Client, "/admin").Page("profile").AssertOK().Response().Body; strings.Contains(body, "channels_form_submission") {
				t.Error("the editor's profile still offers form submissions")
			}
			admintest.New(t, client.ActingAs(owner).Client, "/admin").Page("profile").AssertOK().
				AssertFieldValue("channels_form_submission", []any{"bell", "mail", "telegram"})
		})
	}
}
