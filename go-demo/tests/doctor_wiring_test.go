package tests

import (
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"
	"demo/models"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// The cms puts the daily 404-log and audit-log prunes and the minute
// heartbeat on the host's scheduler (PHP ScheduleWiring); NoNotFoundPrune and
// NoAuditPrune leave the prunes off.
func TestTheCmsSchedulesItsTasks(t *testing.T) {
	client := newClient(t)
	res := client.Command("schedule:list")
	for _, want := range []string{"tbtop-cms:not-found:prune", "tbtop-cms:audit:prune", "tbtop-cms:health:scheduler-heartbeat"} {
		if !strings.Contains(res.Stdout, want) {
			t.Errorf("schedule:list lacks %q:\n%s", want, res.Stdout)
		}
	}

	off := newTestClient(t, bootstrap.OptionsWith(func(c *cms.Config) { c.NoNotFoundPrune, c.NoAuditPrune = true, true }, nil), testEnv(t), laraveltest.RefreshDatabase)
	if res := off.Command("schedule:list"); strings.Contains(res.Stdout, "not-found:prune") || strings.Contains(res.Stdout, "audit:prune") {
		t.Errorf("the prune is still scheduled:\n%s", res.Stdout)
	}
}

// A heartbeat older than five minutes means the scheduler stopped.
func TestDoctorCallsAnOldHeartbeatStale(t *testing.T) {
	client := newClient(t)
	client.Command("schedule:run").AssertSuccessful()
	client.TravelTo(time.Now().Add(7 * time.Minute))
	client.Command("cms:doctor").AssertOutputContains("[WARN] Scheduler heartbeat: The last scheduler heartbeat was 7 minute(s) ago.")
}

// In production doctor wants a real APP_URL.
func TestDoctorChecksAppURLInProduction(t *testing.T) {
	for url, want := range map[string]string{
		"http://localhost":    `[WARN] APP_URL sanity: APP_URL is set to "http://localhost"`,
		"https://example.com": "[OK] APP_URL sanity: APP_URL is set to https://example.com.",
	} {
		env := testEnv(t, "APP_ENV", "production")
		client := newTestClient(t, bootstrap.Options(), env, laraveltest.Env(map[string]string{"APP_URL": url}), laraveltest.RefreshDatabase)
		client.Command("cms:doctor").AssertOutputContains(want)
	}
}

// A stored shell block list the Shell no longer declares renders nowhere.
func TestDoctorNamesOrphanedShellBlocks(t *testing.T) {
	client := newClient(t)
	if err := db.Table("tbtop_layouts").Insert(client.Context(), db.Values{"slot": "shell.sidebar", "content": `[{"id":"a","kind":"faq"}]`}); err != nil {
		t.Fatal(err)
	}
	client.Command("cms:doctor").AssertOutputContains("[WARN] Shell blocks: These shell block lists hold blocks the Shell no longer renders: sidebar.")
}

// With Config.Roles on the cms needs to load an admin to know their
// sections: with no lookup, Config.UserByID's or MCP's, every admin is
// notified and doctor says so.
func TestDoctorWantsAUserLookupForRoles(t *testing.T) {
	for _, lookup := range []bool{false, true} {
		cfg := bootstrap.Config()
		cfg.Roles = true
		if lookup {
			cfg.UserByID = models.UserByID
		}
		site := cms.New(cfg)
		options := bootstrap.Options()
		options.Packages = []laravel.Package{site, admin.New(bootstrap.Panel(site))}
		client := newTestClient(t, options, testEnv(t), laraveltest.RefreshDatabase)
		if warns := strings.Contains(client.Command("cms:doctor").Stdout, "set Config.UserByID"); warns == lookup {
			t.Errorf("with a lookup %v, doctor asks for one: %v", lookup, warns)
		}
	}
}
