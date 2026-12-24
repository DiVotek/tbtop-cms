package tests

import (
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// software is a host schema type with facts an editor fills in per page,
// kept in seo.software.
type software struct{}

func (software) Key() string    { return "SoftwareApplication" }
func (software) SeoKey() string { return "software" }
func (software) Fields(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("softwareVersion").Label("Version"),
		s.Text("codeRepository").Label("Repository").Rules("nullable", "url:http,https"),
		s.Textarea("summary").Label("Summary").Translatable(),
	}
}

func (software) Build(sc cms.SchemaContext) []any {
	node := sc.BaseNode("SoftwareApplication")
	values, _ := sc.Page.Seo()["software"].(map[string]any)
	node.Set("softwareVersion", values["softwareVersion"])

	return []any{node}
}

// softwareArticle is an article that may publish an Article or a
// SoftwareApplication.
type softwareArticle struct{ cms.ArticleType }

func (softwareArticle) SchemaTypes() []string { return []string{"Article", "SoftwareApplication"} }

func softwareClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) {
			c.PageTypes = []cms.PageType{cms.BasicPage{}, cms.CategoryType{}, softwareArticle{}}
			c.SchemaTypes = append(c.SchemaTypes, software{})
		}, nil),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "blog")

	return client
}

// A schema type's fields are picked and filled through the API, shown in the
// page answer and cms.site.describe, and reach the JSON-LD.
func TestTheAPIWritesASchemaTypesFields(t *testing.T) {
	client := softwareClient(t)
	as := client.WithToken(goldenToken)
	if got := status(t, as.GetJSON(api+"/pages/11"), 200); asJSON(got["schema"]) != `{"type":"Article"}` {
		t.Errorf("schema before = %s", asJSON(got["schema"]))
	}
	page := status(t, as.PatchJSON(api+"/pages/11", map[string]any{"schema": map[string]any{
		"type": "SoftwareApplication", "fields": map[string]any{"softwareVersion": "1.2", "summary": map[string]any{"en": "A cms"}},
	}}), 200)
	if got := asJSON(page["schema"]); got != `{"fields":{"softwareVersion":"1.2","summary":{"en":"A cms"}},"type":"SoftwareApplication"}` {
		t.Errorf("schema = %s", got)
	}
	staleContent(t, client)
	nodes := jsonLdOf(t, client, "/blog/first-post")
	if nodes[2]["@type"] != "SoftwareApplication" || nodes[2]["softwareVersion"] != "1.2" {
		t.Errorf("JSON-LD node = %s", asJSON(nodes[2]))
	}
	// Fields only: the page keeps its schema type and the other values.
	status(t, as.PatchJSON(api+"/pages/11", map[string]any{"schema": map[string]any{"fields": map[string]any{"softwareVersion": "1.3"}}}), 200)
	if got := asJSON(column(t, client, "tbtop_pages", "seo", "id", 11)); !strings.Contains(got, `"software":{"softwareVersion":"1.3","summary":{"en":"A cms"}}`) {
		t.Errorf("stored seo = %s", got)
	}

	errs := asJSON(status(t, as.PatchJSON(api+"/pages/11", map[string]any{"schema": map[string]any{
		"type": "Event", "fields": map[string]any{"nope": 1},
	}}), 422)["errors"])
	if !strings.Contains(errs, "This page may publish only Article or SoftwareApplication; found: Event.") {
		t.Errorf("errors = %s", errs)
	}
	errs = asJSON(status(t, as.PatchJSON(api+"/pages/11", map[string]any{"schema": map[string]any{"fields": map[string]any{"nope": 1}}}), 422)["errors"])
	if !strings.Contains(errs, "schema.fields has no key [nope]") {
		t.Errorf("errors = %s", errs)
	}

	described := status(t, as.GetJSON(api+"/describe"), 200)
	if got := asJSON(described["schema_types"]); !strings.Contains(got, `"key":"SoftwareApplication"`) || !strings.Contains(got, "schema.fields.softwareVersion") {
		t.Errorf("describe schema_types = %s", got)
	}
	if got := asJSON(described["page_types"]); !strings.Contains(got, `"schema_types":["Article","SoftwareApplication"]`) {
		t.Errorf("describe page_types = %s", got)
	}
}

// The editor's SEO tab shows a schema type's fields while it is picked and
// saves them into seo.<SeoKey>.
func TestTheEditorFillsASchemaTypesFields(t *testing.T) {
	client := softwareClient(t)
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))
	panel := admintest.New(t, client.Client, "/admin")
	if body := pageEditor(panel, 11).Response().Body; !strings.Contains(body, "schema_software__softwareVersion") {
		t.Fatal("the SEO tab has no schema fields")
	}
	if body := pageEditor(panel, 10).Response().Body; strings.Contains(body, "schema_software__") {
		t.Error("a category, which cannot publish the type, shows its fields")
	}
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{
		"schema_type": "SoftwareApplication", "schema_software__softwareVersion": "2.0",
		"schema_software__codeRepository": "https://github.com/acme/app",
	}).Submit().AssertHasNoErrors()
	got := asJSON(column(t, client, "tbtop_pages", "seo", "id", 11))
	if !strings.Contains(got, `"schema":{"type":"SoftwareApplication"}`) || !strings.Contains(got, `"softwareVersion":"2.0"`) || !strings.Contains(got, "github.com/acme/app") {
		t.Errorf("stored seo = %s", got)
	}
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"schema_software__codeRepository": "not a url"}).Submit().AssertHasErrors("schema_software__codeRepository")
}

// A SeoKey the cms keeps its own values under fails the start.
type badSoftware struct{ software }

func (badSoftware) SeoKey() string { return "title" }

func TestASchemaSeoKeyOfTheCmsFailsTheStart(t *testing.T) {
	defer func() {
		if r := recover(); r == nil || !strings.Contains(asString(r), "seo.title, where the cms keeps its own") {
			t.Errorf("start error %v", r)
		}
	}()
	cms.New(cms.Config{PageTypes: cms.DefaultPageTypes(), SchemaTypes: append(cms.DefaultSchemaTypes(), badSoftware{})})
}
