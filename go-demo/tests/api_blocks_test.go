package tests

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// A page answer lists its blocks in order and carries its version as ETag.
func TestThePageAnswerCarriesItsBlocksAndVersion(t *testing.T) {
	client := blogClient(t)
	res := client.WithToken(goldenToken).GetJSON(api + "/pages/1")
	got := status(t, res, 200)
	if res.Header.Get("ETag") != `"`+asJSON(got["lock_version"])+`"` {
		t.Errorf("ETag %q, lock_version %v", res.Header.Get("ETag"), got["lock_version"])
	}
	blocks := got["blocks"].([]any)
	if len(blocks) != 2 {
		t.Fatalf("blocks = %v", blocks)
	}
	hero := blocks[0].(map[string]any)
	if hero["kind"] != "Hero" || hero["active"] != true || asJSON(hero["data"].(map[string]any)["title"]) != `{"en":"Acme blog","uk":"Блог Акме"}` {
		t.Errorf("hero = %v", hero)
	}

	kinds := status(t, client.WithToken(goldenToken).GetJSON(api+"/blocks"), 200)["data"].([]any)
	first := kinds[0].(map[string]any)
	if first["kind"] != "Hero" || !strings.Contains(asJSON(first["fields"]), `"key":"title"`) {
		t.Errorf("first kind = %v", first)
	}
}

// PUT blocks replaces the list: held blocks keep their id and take new
// values over the old ones, an item without id is a new block.
func TestPuttingBlocksReplacesThePagesList(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	got := status(t, as.PutJSON(api+"/pages/1/blocks", map[string]any{"blocks": []any{
		map[string]any{"id": "01JGOLDEN00000000000FORM01", "active": false},
		map[string]any{"kind": "faq", "data": map[string]any{
			"heading": map[string]any{"en": "Questions"},
			"items":   []any{map[string]any{"question": map[string]any{"en": "Why?"}, "answer": map[string]any{"en": "Because."}}},
		}},
		map[string]any{"id": "01JGOLDEN00000000000HERO02", "data": map[string]any{"title": map[string]any{"en": "Fresh start"}}},
	}}), 200)
	blocks := got["blocks"].([]any)
	if len(blocks) != 3 {
		t.Fatalf("blocks = %v", blocks)
	}
	form, faq, hero := blocks[0].(map[string]any), blocks[1].(map[string]any), blocks[2].(map[string]any)
	if form["kind"] != "ContactForm" || form["active"] != false {
		t.Errorf("form = %v", form)
	}
	if faq["kind"] != "faq" || faq["id"] == "" || asJSON(faq["data"].(map[string]any)["heading"]) != `{"en":"Questions"}` {
		t.Errorf("faq = %v", faq)
	}
	if asJSON(hero["data"].(map[string]any)["title"]) != `{"en":"Fresh start","uk":"Блог Акме"}` {
		t.Errorf("hero title = %v", hero["data"])
	}
	if body := client.Get("/").AssertOK().Body; !strings.Contains(body, "Fresh start") || !strings.Contains(body, "Because.") {
		t.Errorf("the home page does not show the new blocks")
	}
	rows := auditRows(t, client)
	if last := rows[len(rows)-1]; last.event() != "updated" || last.props()["via"] != "api" {
		t.Errorf("audit = %s %v", last.event(), last.props())
	}
}

// Sending back the blocks a page holds writes nothing: its version and
// updated_at (the schema's dateModified) stay.
func TestResendingTheSameBlocksLeavesThePageAsItWas(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	page := status(t, as.GetJSON(api+"/pages/1"), 200)
	before := column(t, client, "tbtop_pages", "updated_at", "id", 1)
	client.TravelTo(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	got := status(t, as.PutJSON(api+"/pages/1/blocks", map[string]any{"blocks": page["blocks"]}), 200)
	if got["lock_version"] != page["lock_version"] {
		t.Errorf("lock_version %v, was %v", got["lock_version"], page["lock_version"])
	}
	if after := column(t, client, "tbtop_pages", "updated_at", "id", 1); asJSON(after) != asJSON(before) {
		t.Errorf("updated_at moved: %v, was %v", after, before)
	}
	status(t, as.PutJSON(api+"/pages/1/blocks", map[string]any{"blocks": []any{}}), 200)
	if after := column(t, client, "tbtop_pages", "updated_at", "id", 1); asJSON(after) == asJSON(before) {
		t.Errorf("a real change kept updated_at %v", after)
	}
}

// A translated text is the only thing that changes in a held block: it is
// stored all the same.
func TestATranslationAloneIsStoredInAHeldBlock(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	page := status(t, as.GetJSON(api+"/pages/1"), 200)
	list := page["blocks"].([]any)
	for i, raw := range list {
		if block := raw.(map[string]any); block["id"] == "01JGOLDEN00000000000HERO02" {
			list[i] = map[string]any{"id": block["id"], "data": map[string]any{"title": map[string]any{"en": "Fresh start"}}}
		}
	}
	status(t, as.PutJSON(api+"/pages/1/blocks", map[string]any{"blocks": list}), 200)
	if body := client.Get("/").AssertOK().Body; !strings.Contains(body, "Fresh start") {
		t.Errorf("the home page does not show the new title")
	}
}

// A wrong list is a 422 naming the item, and nothing is written.
func TestAWrongBlockListIs422(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	got := status(t, as.PutJSON(api+"/pages/1/blocks", map[string]any{"blocks": []any{
		map[string]any{"kind": "Nope"},
		map[string]any{"id": "missing"},
		map[string]any{"kind": "Hero", "data": map[string]any{"subtitle": map[string]any{"en": "no title"}}},
		map[string]any{"kind": "Hero", "active": false},
		map[string]any{"id": "01JGOLDEN00000000000HERO02", "kind": "faq"},
		map[string]any{"kind": "faq", "data": map[string]any{"color": "red"}, "extra": 1},
		map[string]any{"kind": "faq", "data": map[string]any{"items": []any{map[string]any{"bogus": 1}, map[string]any{"question": 5}}}},
	}}), 422)
	errs := got["errors"].(map[string]any)
	for key, want := range map[string]string{
		"blocks.0.kind":                  "Block kind [Nope] is not registered.",
		"blocks.1.id":                    "The list has no block [missing]; leave id out for a new block.",
		"blocks.2.data.title":            "The blocks.2.data.title field is required.",
		"blocks.4.kind":                  "A block keeps its kind: leave id out to add a block of another kind.",
		"blocks.5.data.color":            "blocks.5.data has no key [color]; it takes: heading, items.",
		"blocks.5.extra":                 "The API does not accept blocks.5.extra.",
		"blocks.6.data.items.0.bogus":    "blocks.6.data.items.0 has no key [bogus]; it takes: question, answer.",
		"blocks.6.data.items.1.question": "The blocks.6.data.items.1.question field must be a string.",
	} {
		if list, _ := errs[key].([]any); len(list) == 0 || list[0] != want {
			t.Errorf("%s: %v, want %q", key, errs[key], want)
		}
	}
	if _, ok := errs["blocks.3.data.title"]; ok {
		t.Errorf("an inactive block needs no title: %v", errs)
	}
	if n := len(status(t, as.GetJSON(api+"/pages/1"), 200)["blocks"].([]any)); n != 2 {
		t.Errorf("%d blocks after a refused write, want the 2 seeded", n)
	}
}

// A write sent with an old If-Match is refused with 412, so an agent never
// overwrites an edit it has not seen.
func TestAWriteWithAStaleVersionIs412(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	etag := as.GetJSON(api + "/pages/11").Header.Get("ETag")

	status(t, as.WithHeader("If-Match", etag).PatchJSON(api+"/pages/11", map[string]any{
		"translations": map[string]any{"en": map[string]any{"heading": "First"}},
	}), 200)
	stale := status(t, as.WithHeader("If-Match", etag).PatchJSON(api+"/pages/11", map[string]any{
		"translations": map[string]any{"en": map[string]any{"heading": "Second"}},
	}), 412)
	if stale["lock_version"] == nil {
		t.Errorf("412 = %v", stale)
	}
	status(t, as.WithHeader("If-Match", etag).PutJSON(api+"/pages/11/blocks", map[string]any{"blocks": []any{}}), 412)
	status(t, as.WithHeader("If-Match", etag).PostJSON(api+"/pages/11/unpublish", nil), 412)
	status(t, as.WithHeader("If-Match", "nonsense").PatchJSON(api+"/pages/11", map[string]any{}), 400)
	if got := column(t, client, "tbtop_pages", "heading", "id", 11); !strings.Contains(asJSON(got), "First") {
		t.Errorf("heading = %v, want the first write kept", got)
	}

	fresh := as.GetJSON(api + "/pages/11").Header.Get("ETag")
	status(t, as.WithHeader("If-Match", fresh).PutJSON(api+"/pages/11/blocks", map[string]any{"blocks": []any{
		map[string]any{"kind": "Hero", "data": map[string]any{"title": map[string]any{"en": "Hi"}}},
	}}), 200)
}

// A POST with an external_id that a page holds answers with that page, so
// a client that resends after a lost answer makes no second page.
func TestAnExternalIDMakesCreateIdempotent(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	body := map[string]any{"type": "page", "external_id": "wp-42", "translations": map[string]any{"en": map[string]any{"name": "Imported"}}}

	first := status(t, as.PostJSON(api+"/pages", body), 201)
	again := status(t, as.PostJSON(api+"/pages", body), 200)
	if first["id"] != again["id"] || again["external_id"] != "wp-42" {
		t.Errorf("first %v, again %v", first["id"], again["id"])
	}
	if n, _ := db.Table("tbtop_pages").Count(client.Context()); n != 7 {
		t.Errorf("%d pages, want 6 seeded + 1", n)
	}
	found := status(t, as.GetJSON(api+"/pages?external_id=wp-42"), 200)["data"].([]any)
	if len(found) != 1 {
		t.Errorf("found %v", found)
	}
	taken := status(t, as.PatchJSON(api+"/pages/11", map[string]any{"external_id": "wp-42"}), 422)
	if !strings.Contains(asJSON(taken), "The external id has already been taken.") {
		t.Errorf("taken = %v", taken)
	}
	status(t, as.PatchJSON(api+"/pages/11", map[string]any{"external_id": "wp-7"}), 200)
}

// photo is a test block with a media field.
type photo struct{}

func (photo) Kind() string { return "Photo" }
func (photo) Form(s *admin.S) []admin.Node {
	return []admin.Node{s.Media("picture").Label("Picture")}
}

// A media value takes {url, alt}: the file is imported into the library and
// its id stored, on the page and in a block.
func TestAMediaValueTakesAURL(t *testing.T) {
	fetch := fakeFetch(map[string][]byte{
		"https://cdn.example.com/cat.png": pngImage(t),
		"https://cdn.example.com/page":    []byte("<html>"),
	})
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.Blocks = append(c.Blocks, photo{}) },
			func(p *admin.Panel) { p.Media = &admin.Media{Fetch: fetch} }),
		testEnv(t),
		laraveltest.RefreshDatabase,
		laraveltest.FakeDisk("public"),
	)
	seedScenario(t, client, "blog")
	as := client.WithToken(goldenToken)

	page := status(t, as.PatchJSON(api+"/pages/11", map[string]any{
		"image": map[string]any{"url": "https://cdn.example.com/cat.png", "alt": "A cat"},
	}), 200)
	if _, isID := page["image"].(float64); !isID {
		t.Errorf("image = %v", page["image"])
	}
	client.AssertDatabaseHas("tbtop_media", map[string]any{"alt": "A cat"})

	got := status(t, as.PutJSON(api+"/pages/11/blocks", map[string]any{"blocks": []any{
		map[string]any{"kind": "Photo", "data": map[string]any{"picture": map[string]any{"url": "https://cdn.example.com/cat.png"}}},
	}}), 200)
	picture := got["blocks"].([]any)[0].(map[string]any)["data"].(map[string]any)["picture"]
	if _, isID := picture.(float64); !isID {
		t.Errorf("picture = %v", picture)
	}

	refused := status(t, as.PutJSON(api+"/pages/11/blocks", map[string]any{"blocks": []any{
		map[string]any{"kind": "Photo", "data": map[string]any{"picture": map[string]any{"url": "https://cdn.example.com/page"}}},
	}}), 422)
	if !strings.Contains(asJSON(refused["errors"]), `"blocks.0.data.picture":["This file type is not allowed."]`) {
		t.Errorf("refused = %v", refused)
	}
}

// describe, check and markdown answer over HTTP as over MCP.
func TestTheAgentReadsOverHTTP(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	site := status(t, as.GetJSON(api+"/describe"), 200)
	if !strings.Contains(asJSON(site["pages"]), `"type":"article"`) {
		t.Errorf("describe = %v", site["pages"])
	}
	check := status(t, as.GetJSON(api+"/pages/13/check"), 200)
	if check["ok"] != false || !strings.Contains(asJSON(check["issues"]), `"translations.uk.name"`) {
		t.Errorf("check = %v", check)
	}
	md := status(t, as.GetJSON(api+"/pages/13/markdown?locale=en"), 200)
	if !strings.Contains(md["markdown"].(string), "Draft post") {
		t.Errorf("markdown = %v", md["markdown"])
	}
	status(t, as.GetJSON(api+"/pages/13/markdown?locale=xx"), 422)
}

// A subtype's fields are writable through the API: POST with subtype (or
// type set to the subtype), PATCH on a page that has it, and describe lists
// them under the base type.
func TestTheAPIWritesSubtypeFields(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	made := status(t, as.PostJSON(api+"/pages", map[string]any{
		"type": "article", "subtype": "service", "parent_id": 10,
		"translations": map[string]any{"en": map[string]any{"name": "Audit"}},
		"fields":       map[string]any{"price": "From 100 EUR"},
	}), 201)
	if made["subtype"] != "service" || asJSON(made["fields"]) != `{"price":"From 100 EUR"}` {
		t.Errorf("made = %v %v", made["subtype"], made["fields"])
	}
	short := status(t, as.PostJSON(api+"/pages", map[string]any{
		"type": "service", "parent_id": 10,
		"translations": map[string]any{"en": map[string]any{"name": "Review"}},
		"fields":       map[string]any{"price": "50 EUR"},
	}), 201)
	if short["type"] != "article" || short["subtype"] != "service" {
		t.Errorf("type service = %v / %v", short["type"], short["subtype"])
	}
	patched := status(t, as.PatchJSON(api+fmt.Sprintf("/pages/%v", made["id"]), map[string]any{"fields": map[string]any{"price": "From 120 EUR"}}), 200)
	if asJSON(patched["fields"]) != `{"price":"From 120 EUR"}` {
		t.Errorf("patched = %v", patched["fields"])
	}
	bad := status(t, as.PostJSON(api+"/pages", map[string]any{
		"type": "article", "subtype": "nope", "parent_id": 10,
		"translations": map[string]any{"en": map[string]any{"name": "X"}},
	}), 422)
	if _, ok := bad["errors"].(map[string]any)["subtype"]; !ok {
		t.Errorf("an unknown subtype = %v", bad)
	}
	site := status(t, as.GetJSON(api+"/describe"), 200)
	subtypes := ""
	for _, item := range site["page_types"].([]any) {
		typ := item.(map[string]any)
		if typ["key"] == "service" {
			t.Errorf("describe lists the subtype as a type of its own")
		}
		if typ["key"] == "article" {
			subtypes = asJSON(typ["subtypes"])
		}
	}
	if !strings.Contains(subtypes, `"key":"service"`) || !strings.Contains(subtypes, `"fields.price: text, required"`) {
		t.Errorf("article subtypes = %s", subtypes)
	}
}

// A repeater the API can't check whole still lists its row's fields.
func TestDescribeListsTheRowFieldsOfEveryRepeater(t *testing.T) {
	client := blogClient(t)
	site := status(t, client.WithToken(goldenToken).GetJSON(api+"/describe?blocks=productGrid"), 200)
	for _, b := range site["blocks"].([]any) {
		block := b.(map[string]any)
		if block["kind"] != "productGrid" {
			continue
		}
		if text := asJSON(block["fields"]); !strings.Contains(text, `rows: json of {title: text, translatable; products: json, required}`) {
			t.Errorf("productGrid fields = %s", text)
		}

		return
	}
	t.Fatal("no productGrid block")
}
