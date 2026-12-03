package tests

import (
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/laraveltest"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/bootstrap"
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
	client := laraveltest.New(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.Roles = true }, func(p *admin.Panel) { p.Abilities = abilities }),
		laraveltest.Env(map[string]string{
			"APP_ENV": "testing", "DATABASE_URL": "sqlite:storage/testing.sqlite", "APP_URL": "http://localhost",
			"APP_DEBUG": "false", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory",
		}),
		laraveltest.RefreshDatabase,
	)
	var input goldenInput
	readJSON(t, fixtures+"/landing/input.json", &input)
	now, _ := time.Parse(time.RFC3339, input.Now)
	client.TravelTo(now)
	seed(t, client, input)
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
