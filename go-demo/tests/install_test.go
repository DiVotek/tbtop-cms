package tests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// TestMain stops a test binary that a command started again as the app
// (`feature.test migrate --force`): go test passes only -test.* flags, so a
// first argument that is not a flag is a command. Without this, such a child
// runs every test again and each one can start another child.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		fmt.Fprintf(os.Stderr, "the test binary was started as a command: %v\n", os.Args[1:])
		os.Exit(3)
	}
	os.Exit(m.Run())
}

// cms:install without --skip-migrations under go test starts no child
// process: the test binary would take `migrate` for an argument and run all
// the tests again, each calling cms:install. RefreshDatabase has migrated.
func TestInstallUnderGoTestStartsNoChildProcess(t *testing.T) {
	client := newClient(t)
	client.Command("cms:install").AssertSuccessful().
		AssertErrorOutputContains("Skipped the migrations under go test").
		AssertErrorOutputContains("Seeded languages: en; created system pages: home, error_4xx, error_5xx.")
}

// homeKind is a page subtype a host models its home page as.
type homeKind struct{}

func (homeKind) Key() string   { return "home" }
func (homeKind) Label() string { return "Home" }
func (homeKind) Base() string  { return "page" }
func (homeKind) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("badge").Label("Badge")}
}

func withHomeSubtype(c *cms.Config) {
	c.PageTypes = append(c.PageTypes, homeKind{})
	c.SystemPages = append(c.SystemPages, cms.SystemPage{Key: "home", Name: "Home", Subtype: "home"})
}

// A system page declared with a subtype is created with it, so the
// subtype's fields are writable over MCP; install fills a missing subtype
// on an existing page once and keeps one an editor set.
func TestASystemPageCarriesItsSubtype(t *testing.T) {
	client := newTestClient(t, bootstrap.OptionsWith(withHomeSubtype, nil), testEnv(t), laraveltest.RefreshDatabase)
	client.Command("cms:install --skip-migrations").AssertSuccessful()
	if got := column(t, client, "tbtop_pages", "subtype", "system_key", "home"); got != "home" {
		t.Fatalf("home subtype = %v", got)
	}
	id := column(t, client, "tbtop_pages", "id", "system_key", "home")
	bearer := issue(t, client, "agent@example.test", "")
	if got, isErr := toolCall(t, client, bearer, "cms.pages.update", map[string]any{"id": id, "fields": map[string]any{"badge": "New"}}); isErr {
		t.Fatalf("badge refused: %v", got)
	}
	if f := column(t, client, "tbtop_pages", "fields", "system_key", "home").(map[string]any); f["badge"] != "New" {
		t.Errorf("fields = %v", f)
	}

	// A home page created before the subtype was declared.
	setHomeSubtype(t, client, nil)
	client.Command("cms:install --skip-migrations").AssertSuccessful().
		AssertErrorOutputContains("Set the declared subtype on system pages: home.")
	if got := column(t, client, "tbtop_pages", "subtype", "system_key", "home"); got != "home" {
		t.Fatalf("home subtype after install = %v", got)
	}
	setHomeSubtype(t, client, "campaign")
	client.Command("cms:system-pages").AssertSuccessful().AssertErrorOutputMissing("Set the declared subtype")
	if got := column(t, client, "tbtop_pages", "subtype", "system_key", "home"); got != "campaign" {
		t.Errorf("an editor's subtype was replaced: %v", got)
	}
}

func setHomeSubtype(t *testing.T, client *laraveltest.Client, subtype any) {
	t.Helper()
	if _, err := db.Table("tbtop_pages").WhereEq("system_key", "home").Update(client.Context(), db.Values{"subtype": subtype}); err != nil {
		t.Fatal(err)
	}
}

// Install on a database whose default language is not the configured one
// adds the configured default as non-default and says so: the site keeps one
// default. A re-run changes nothing.
func TestInstallKeepsTheDatabasesDefaultLanguage(t *testing.T) {
	client := newClient(t)
	client.Command("cms:install --skip-migrations").AssertSuccessful()
	if got := column(t, client, "tbtop_languages", "is_default", "locale", "en"); !truthy(got) {
		t.Fatalf("a fresh install's en is_default = %v", got)
	}
	// A copy of a database whose default is uk, under a config whose default is en.
	if _, err := db.Table("tbtop_languages").WhereEq("locale", "en").Update(client.Context(), db.Values{"locale": "uk", "name": "Українська"}); err != nil {
		t.Fatal(err)
	}
	client.Command("cms:install --skip-migrations").AssertSuccessful().
		AssertErrorOutputContains("Seeded languages: en;").
		AssertErrorOutputContains("Added en as a non-default language: uk is the default already.")
	if got := column(t, client, "tbtop_languages", "is_default", "locale", "en"); truthy(got) {
		t.Errorf("en is_default = %v", got)
	}
	if n, err := db.Table("tbtop_languages").WhereEq("is_default", true).Count(client.Context()); err != nil || n != 1 {
		t.Errorf("%d defaults (%v), want 1", n, err)
	}
	client.Command("cms:install --skip-migrations").AssertSuccessful().
		AssertErrorOutputContains("Languages and system pages already exist.").
		AssertErrorOutputMissing("non-default")
}

func truthy(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case int64:
		return b != 0
	}

	return false
}
