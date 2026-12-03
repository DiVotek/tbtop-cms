package tests

import (
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// An article picks the service subtype in the editor: the service's fields
// are on the page before the pick (hidden until then, PHP
// PageEditTypeFields), required only once it is picked, so picking the
// subtype and filling its fields is one save; they reach the site as
// page.fields.
func TestAnArticleTakesASubtypeAndItsFields(t *testing.T) {
	client, panel := blogAdmin(t)
	editor := pageEditor(panel, 11).AssertFieldVisible("subtype").AssertFieldVisible("field_service__price")
	// A hidden section's required field does not block a save without it.
	editor.Form("pageEditor").Fill(admintest.Bag{"subtype": ""}).Submit().AssertHasNoErrors()
	editor.Form("pageEditor").Fill(admintest.Bag{"subtype": "service"}).Submit().AssertHasErrors("field_service__price")
	if got := column(t, client, "tbtop_pages", "subtype", "id", 11); got != nil {
		t.Fatalf("a refused save stored subtype %v", got)
	}

	pageEditor(panel, 11).Form("pageEditor").
		Fill(admintest.Bag{"subtype": "service", "field_service__price": "From 100 EUR"}).Submit().AssertHasNoErrors()
	if got := column(t, client, "tbtop_pages", "subtype", "id", 11); got != "service" {
		t.Fatalf("subtype = %v", got)
	}
	if f := column(t, client, "tbtop_pages", "fields", "id", 11).(map[string]any); f["price"] != "From 100 EUR" {
		t.Errorf("fields = %v", f)
	}
	page := inertiaProps(t, client, "/blog/first-post")
	if got := page["page"].(map[string]any)["fields"].(map[string]any)["price"]; got != "From 100 EUR" {
		t.Errorf("page.fields.price = %v", got)
	}

	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"subtype": "nope"}).Submit().AssertHasErrors("subtype")
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"type": "category", "parent_id": nil}).Submit().
		AssertError("type", "This page has the subtype service, which the new type does not have — clear the subtype first.")
}

// A new article under a "Services" category is a service unless picked otherwise.
func TestANewArticleTakesItsCategorysChildSubtype(t *testing.T) {
	client, panel := blogAdmin(t)
	create := func(bag admintest.Bag) {
		panel.Page("cms/pages").OpenAction("pageCreate").Fill(bag).CallAction("pageCreateSave").AssertNotified("Page created")
	}
	create(admintest.Bag{
		"name": map[string]any{"en": "Services"}, "slug": map[string]any{"en": "services"},
		"type": "category", "subtype_category": "services",
	})
	if got := column(t, client, "tbtop_pages", "subtype", "id", 15); got != "services" {
		t.Fatalf("category subtype = %v", got)
	}
	create(admintest.Bag{
		"name": map[string]any{"en": "Audit"}, "slug": map[string]any{"en": "audit"}, "type": "article", "parent_id": "15",
	})
	if got := column(t, client, "tbtop_pages", "subtype", "id", 16); got != "service" {
		t.Errorf("article subtype = %v, want service", got)
	}
}

// event is a host base type whose venue is required.
type event struct{}

func (event) Key() string { return "event" }
func (event) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("venue").Label("Venue").Required(), s.Text("host").Label("Host")}
}

// webinar is an event subtype that declares venue again, optional (a link).
type webinar struct{}

func (webinar) Key() string  { return "webinar" }
func (webinar) Base() string { return "event" }
func (webinar) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("venue").Label("Link")}
}

// conference is an event subtype with a required select of its own.
type conference struct{}

func (conference) Key() string  { return "conference" }
func (conference) Base() string { return "event" }
func (conference) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Select("track").Label("Track").Options(admin.Opt("tech", "Tech"), admin.Opt("design", "Design")).Required()}
}

// A base field a subtype declares again yields to it while that subtype is
// picked: the base's required no longer applies and the subtype's input is
// what the page stores (PHP PageEditTypeFields::baseField).
func TestABaseFieldYieldsToTheSubtypeThatDeclaresItAgain(t *testing.T) {
	client := laraveltest.New(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.PageTypes = append(c.PageTypes, event{}, webinar{}, conference{}) }, nil),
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
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))
	panel := admintest.New(t, client.Client, "/admin")
	panel.Page("cms/pages").OpenAction("pageCreate").Fill(admintest.Bag{
		"name": map[string]any{"en": "Launch"}, "slug": map[string]any{"en": "launch"}, "type": "event",
	}).CallAction("pageCreateSave").AssertNotified("Page created")
	const id = 15

	editor := pageEditor(panel, id).AssertFieldVisible("field_venue").AssertFieldVisible("field_webinar__venue")
	editor.Form("pageEditor").Fill(admintest.Bag{"field_venue": ""}).Submit().AssertHasErrors("field_venue")
	editor.Form("pageEditor").Fill(admintest.Bag{
		"subtype": "webinar", "field_venue": "", "field_webinar__venue": "https://meet.example/launch", "field_host": "Ann",
	}).Submit().AssertHasNoErrors()
	f, _ := column(t, client, "tbtop_pages", "fields", "id", id).(map[string]any)
	if f["venue"] != "https://meet.example/launch" || f["host"] != "Ann" {
		t.Errorf("fields = %v", f)
	}

	// Another subtype's hidden select sends null: neither its required nor
	// its option list holds the save back.
	pageEditor(panel, id).Form("pageEditor").Fill(admintest.Bag{
		"subtype": "webinar", "field_webinar__venue": "https://meet.example/launch", "field_conference__track": nil,
	}).Submit().AssertHasNoErrors()
	conf := pageEditor(panel, id).Form("pageEditor")
	conf.Fill(admintest.Bag{"subtype": "conference", "field_venue": "Hall A", "field_conference__track": nil}).Submit().
		AssertHasErrors("field_conference__track")
	conf.Fill(admintest.Bag{"subtype": "conference", "field_venue": "Hall A", "field_conference__track": "keynote"}).Submit().
		AssertHasErrors("field_conference__track")
	conf.Fill(admintest.Bag{"subtype": "conference", "field_venue": "Hall A", "field_conference__track": "tech"}).Submit().
		AssertHasNoErrors()
}
