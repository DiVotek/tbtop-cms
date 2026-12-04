package tests

import (
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// heroPage replaces the stock "page" type: the cms registers none itself, so
// a host lists its own under the stock key (PHP: a subclass bound over
// PageType) and keeps the stock behaviour it embeds.
type heroPage struct{ cms.BasicPage }

func (heroPage) Label() string { return "Page" }
func (heroPage) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("hero_label").Translatable()}
}

// faqArticle is the stock Article plus a FAQPage node from the article's
// own faq field, and the page's summary as its description.
type faqArticle struct{ cms.ArticleSchema }

func (a faqArticle) Build(sc cms.SchemaContext) []any {
	nodes := a.ArticleSchema.Build(sc)
	if q, ok := sc.Fields["faq_question"].(string); ok && q != "" {
		nodes = append(nodes, cms.Obj("@context", "https://schema.org", "@type", "FAQPage", "mainEntity", []any{
			cms.Obj("@type", "Question", "name", q, "acceptedAnswer", cms.Obj("@type", "Answer", "text", sc.Fields["faq_answer"])),
		}))
	}

	return nodes
}

// faqArticleType is the stock article with the faq fields.
type faqArticleType struct{ cms.ArticleType }

func (faqArticleType) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("faq_question"), s.Text("faq_answer")}
}

func hostTypesClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := laraveltest.New(t,
		bootstrap.OptionsWith(func(c *cms.Config) {
			c.PageTypes = []cms.PageType{heroPage{}, cms.CategoryType{}, faqArticleType{}}
			c.SchemaTypes = cms.ReplaceSchemaType(c.SchemaTypes, faqArticle{"Article"})
		}, nil),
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

	return client
}

func setSetting(t *testing.T, client *laraveltest.Client, key, jsonValue string) {
	t.Helper()
	if _, err := db.Table("tbtop_settings").WhereEq("key", key).Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("tbtop_settings").Insert(client.Context(), db.Values{"key": key, "value": jsonValue}); err != nil {
		t.Fatal(err)
	}
}

func jsonLdOf(t *testing.T, client *laraveltest.Client, uri string) []map[string]any {
	t.Helper()
	seo := inertiaProps(t, client, uri)["seo"].(map[string]any)
	var out []map[string]any
	for _, node := range seo["jsonLd"].([]any) {
		out = append(out, node.(map[string]any))
	}

	return out
}

// The host's own "page" type takes the stock key, which the cms no longer
// registers itself: its fields reach page.fields of home.
func TestAHostPageTypeReplacesTheStockOne(t *testing.T) {
	client := hostTypesClient(t)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(client.Context(), db.Values{"fields": `{"hero_label":{"en":"About us"}}`}); err != nil {
		t.Fatal(err)
	}
	staleContent(t, client)
	page := inertiaProps(t, client, "/")["page"].(map[string]any)
	if got := asJSON(page["fields"]); got != `{"hero_label":"About us"}` {
		t.Errorf("home page.fields = %s", got)
	}
}

// A host schema type with a stock key replaces it: the article publishes the
// stock Article node, then its FAQPage. The identity's @id is the base URL
// and #identity, with no slash between (PHP url('/').'#identity').
func TestAHostSchemaTypeAddsNodesAndTheIdentityIdHasNoSlash(t *testing.T) {
	client := hostTypesClient(t)
	setSetting(t, client, "seo.identity.type", `"organization"`)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{
		"fields": `{"faq_question":{"en":"Is it free?"},"faq_answer":{"en":"Yes."}}`,
	}); err != nil {
		t.Fatal(err)
	}
	staleContent(t, client)

	nodes := jsonLdOf(t, client, "/blog/first-post")
	var types []string
	for _, n := range nodes {
		types = append(types, asString(n["@type"]))
	}
	if got := strings.Join(types, ","); got != "WebSite,BreadcrumbList,Article,FAQPage,Organization" {
		t.Fatalf("jsonLd types = %s", got)
	}
	if got := asJSON(nodes[3]["mainEntity"]); got != `[{"@type":"Question","acceptedAnswer":{"@type":"Answer","text":"Yes."},"name":"Is it free?"}]` {
		t.Errorf("FAQPage = %s", got)
	}
	author := nodes[2]["author"].(map[string]any)
	if nodes[4]["@id"] != "http://localhost#identity" || author["@id"] != "http://localhost#identity" {
		t.Errorf("identity @id = %v, author @id = %v", nodes[4]["@id"], author["@id"])
	}
}

// The demo's Service schema type publishes a service with its price.
func TestAServicePublishesItsPriceAsAnOffer(t *testing.T) {
	client := blogClient(t)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{
		"subtype": "service", "fields": `{"price":"100"}`,
	}); err != nil {
		t.Fatal(err)
	}
	staleContent(t, client)
	nodes := jsonLdOf(t, client, "/blog/first-post")
	service := nodes[2]
	if service["@type"] != "Service" || asJSON(service["offers"]) != `{"@type":"Offer","price":"100","priceCurrency":"EUR","url":"http://localhost/blog/first-post"}` {
		t.Errorf("service node = %s", asJSON(service))
	}

	// The currency is the shop setting, read for the request.
	setSetting(t, client, "shop.currency", `"UAH"`)
	staleContent(t, client)
	if got := asJSON(jsonLdOf(t, client, "/blog/first-post")[2]["offers"]); !strings.Contains(got, `"priceCurrency":"UAH"`) {
		t.Errorf("offers after the setting changed = %s", got)
	}
}

// A link in the markdown twin is absolute, as PHP Markdown::url makes it: the
// twin is read away from the site.
func TestMarkdownTwinLinksAreAbsolute(t *testing.T) {
	client := blogClient(t)
	body := `{"en":{"root":{"type":"root","children":[{"type":"paragraph","children":[` +
		`{"type":"link","url":"/kejsy/acme/","children":[{"type":"text","text":"a case"}]},` +
		`{"type":"text","text":" and "},` +
		`{"type":"link","url":"https://example.com/x","children":[{"type":"text","text":"another"}]},` +
		`{"type":"text","text":" and "},` +
		`{"type":"link","url":"mailto:hi@example.com","children":[{"type":"text","text":"mail"}]}` +
		`]}]}}}`
	if _, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"body": body}); err != nil {
		t.Fatal(err)
	}
	staleContent(t, client)
	md := client.Get("/blog/first-post.md").AssertOK().Body
	want := "[a case](http://localhost/kejsy/acme) and [another](https://example.com/x) and [mail](mailto:hi@example.com)"
	if !strings.Contains(md, want) {
		t.Errorf("the markdown twin lacks %s:\n%s", want, md)
	}
}
