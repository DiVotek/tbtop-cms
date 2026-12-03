package tests

import (
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
)

// An article picks the service subtype in the editor; once saved, the
// service's own fields show and reach the site as page.fields.
func TestAnArticleTakesASubtypeAndItsFields(t *testing.T) {
	client, panel := blogAdmin(t)
	pageEditor(panel, 11).AssertFieldVisible("subtype").Form("pageEditor").
		Fill(admintest.Bag{"subtype": "service"}).Submit().AssertHasNoErrors()
	if got := column(t, client, "tbtop_pages", "subtype", "id", 11); got != "service" {
		t.Fatalf("subtype = %v", got)
	}

	pageEditor(panel, 11).AssertFieldVisible("field_service__price").Form("pageEditor").
		Fill(admintest.Bag{"field_service__price": "From 100 EUR"}).Submit().AssertHasNoErrors()
	if f := column(t, client, "tbtop_pages", "fields", "id", 11).(map[string]any); f["price"] != "From 100 EUR" {
		t.Errorf("fields = %v", f)
	}
	page := inertiaProps(t, client, "/blog/first-post")
	if got := page["page"].(map[string]any)["fields"].(map[string]any)["price"]; got != "From 100 EUR" {
		t.Errorf("page.fields.price = %v", got)
	}

	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"subtype": "nope"}).Submit().AssertHasErrors("subtype")
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"type": "category", "parent_id": nil}).Submit().
		AssertNotified("This page has the subtype service, which the new type does not have — clear the subtype first.", "error")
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
