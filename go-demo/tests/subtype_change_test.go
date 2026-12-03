package tests

import (
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// A pages field declared with PagesOf offers only pages of those types, and
// saving a picked page under a subtype the field does not accept asks first,
// naming the pages that reference it (PHP Pages::of, PageSubtypeChange).
func TestAPagesFieldOffersItsTypesAndASubtypeChangeNamesItsReferrers(t *testing.T) {
	client, panel := blogAdmin(t)
	addTopic(t, client)
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"subtype": "service", "fields": `{"price":"100 EUR"}`})

		return err
	})
	editor := pageEditor(panel, 11)
	got := status(t, client.PostJSON(editor.URL("selectOptions", "field_service__topics"), map[string]any{"search": ""}), 200)
	if asJSON(got["options"]) != `[{"label":"SEO","value":"60"}]` {
		t.Fatalf("topics search = %v, want the topic only", got)
	}
	editor.Form("pageEditor").Fill(admintest.Bag{"field_service__topics": []any{"60"}}).Submit().AssertHasNoErrors()

	// Neither "no subtype" nor "services" is a topic: both picks would strand
	// the service. A pick the field accepts (none here) asks nothing.
	topic := pageEditor(panel, 60).AssertActionVisible("save").AssertActionVisible("saveSubtype0").AssertActionVisible("saveSubtype1")
	if body := topic.Response().Body; !strings.Contains(body, "(1): First post.") {
		t.Errorf("the confirm does not name the referrer")
	}
	// The page has no referrers: no confirm.
	pageEditor(panel, 10).AssertActionVisible("save").AssertActionHidden("saveSubtype0")
}

// tag is a category subtype kept out of the All tab.
type tag struct{}

func (tag) Key() string                  { return "tag" }
func (tag) Base() string                 { return "category" }
func (tag) ListedInAll() bool            { return false }
func (tag) Fields(*admin.S) []admin.Node { return nil }

// A type not ListedInAll leaves All and its base's tab for a tab of its own.
func TestAnUnlistedSubtypeHasItsOwnTab(t *testing.T) {
	client := laraveltest.New(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.PageTypes = append(c.PageTypes, tag{}) }, nil),
		laraveltest.Env(map[string]string{
			"APP_ENV": "testing", "DATABASE_URL": "sqlite:storage/testing.sqlite", "APP_URL": "http://localhost",
			"APP_DEBUG": "false", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory",
		}),
		laraveltest.RefreshDatabase,
	)
	var input goldenInput
	readJSON(t, fixtures+"/blog/input.json", &input)
	now, _ := time.Parse(time.RFC3339, input.Now)
	client.TravelTo(now)
	seed(t, client, input)
	addTopic(t, client)
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 60).Update(client.Context(), db.Values{"subtype": "tag"})

		return err
	})
	panel := admintest.New(t, client.ActingAs(adminUser(t, client, "admin@example.com")).Client, "/admin")
	table := panel.Page("cms/pages").AssertOK().Table("cms_pages")
	table.Fetch().AssertCanSeeRecords(1, 10, 11).AssertCanNotSeeRecords(60)
	table.Tab("type_category").Fetch().AssertCanSeeRecords(10).AssertCanNotSeeRecords(60)
	table.Tab("type_tag").Fetch().AssertCanSeeRecords(60).AssertCountRecords(1)
}
