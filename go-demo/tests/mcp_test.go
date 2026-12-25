package tests

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/mcp"
	"go.laravel.com/laraveltest"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

const mcpPath = "/api/admin/mcp"

// mcpCall runs one MCP tool as bearer: its decoded result text and whether
// the tool answered an error.
func mcpCall(t testing.TB, client *laraveltest.Client, bearer, name string, args map[string]any) (map[string]any, bool) {
	t.Helper()
	res := client.WithToken(bearer).PostJSON(mcpPath, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args},
	})
	if res.Status != 200 {
		t.Fatalf("%s: status %d: %s", name, res.Status, truncate(res.Body))
	}
	var rpc struct {
		Result struct {
			Content []struct{ Text string } `json:"content"`
			IsError bool                    `json:"isError"`
		} `json:"result"`
		Error any `json:"error"`
	}
	if err := json.Unmarshal([]byte(res.Body), &rpc); err != nil || rpc.Error != nil || len(rpc.Result.Content) == 0 {
		t.Fatalf("%s: %s", name, truncate(res.Body))
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(rpc.Result.Content[0].Text), &out); err != nil {
		t.Fatalf("%s: result %s", name, rpc.Result.Content[0].Text)
	}

	return out, rpc.Result.IsError
}

// toolCall runs one cms operation (cms.pages.get) as bearer, the way an
// agent's run script calls it: its answer, or its refusal and true.
func toolCall(t testing.TB, client *laraveltest.Client, bearer, path string, args map[string]any) (map[string]any, bool) {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	got, isErr := mcpCall(t, client, bearer, "run", map[string]any{"code": "const args = " + asJSON(args) + ";\n" +
		"try { return { ok: " + path + "(args) }; } catch (e) { let m = e.message; try { m = JSON.parse(m); } catch {} return { err: m }; }"})
	if isErr {
		t.Fatalf("%s: run failed: %v", path, got)
	}
	result, _ := got["result"].(map[string]any)
	if refusal, refused := result["err"]; refused {
		if m, ok := refusal.(map[string]any); ok {
			return m, true
		}

		return map[string]any{"message": refusal}, true
	}
	if m, ok := result["ok"].(map[string]any); ok {
		return m, false
	}

	return map[string]any{"value": result["ok"]}, false
}

// opNames is the operations under cms that bearer's describe lists.
func opNames(t testing.TB, client *laraveltest.Client, bearer string) string {
	t.Helper()
	got, isErr := mcpCall(t, client, bearer, "run", map[string]any{"code": `
		const out = [];
		const walk = (path) => {
			const text = describe(path);
			for (const m of text.matchAll(/^\/\/ describe\("([^"]+)"\)/gm)) walk(m[1]);
			for (const m of text.matchAll(/function (\w+)\(/g)) out.push(path + "." + m[1]);
		};
		walk("cms");
		return out.join(",");`})
	if isErr {
		t.Fatalf("describe: %v", got)
	}

	return got["result"].(string)
}

func toolNames(t testing.TB, client *laraveltest.Client, bearer string) string {
	t.Helper()
	body := client.WithToken(bearer).PostJSON(mcpPath, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}).AssertOK().Body
	var rpc struct {
		Result struct {
			Tools []struct{ Name string } `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &rpc); err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(rpc.Result.Tools))
	for i, tool := range rpc.Result.Tools {
		names[i] = tool.Name
	}

	return strings.Join(names, ",")
}

// The owner's agent signs in to MCP with a cms API token and builds a page
// with the cms tools: describe, create, blocks, check, markdown, publish.
func TestAnAgentBuildsAPageOverMCP(t *testing.T) {
	client := blogClient(t)
	client.PostJSON(mcpPath, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"}).AssertUnauthorized()
	bearer := issue(t, client, "agent@example.test", "")

	if names := opNames(t, client, bearer); !strings.Contains(names, "cms.site.describe") || toolNames(t, client, bearer) != "run" || !strings.Contains(names, "cms.pages.setBlocks") {
		t.Errorf("tools = %s", names)
	}
	site, _ := toolCall(t, client, bearer, "cms.site.describe", nil)
	if !strings.Contains(asJSON(site["page_types"]), `"key":"article"`) || !strings.Contains(asJSON(site["blocks"]), `"kind":"Hero"`) {
		t.Errorf("describe = %v", truncate(asJSON(site)))
	}

	page, isErr := toolCall(t, client, bearer, "cms.pages.create", map[string]any{
		"parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": "Agent post"}},
	})
	if isErr {
		t.Fatalf("create: %v", page)
	}
	id := page["id"]
	bad, isErr := toolCall(t, client, bearer, "cms.pages.setBlocks", map[string]any{"id": id, "blocks": []any{map[string]any{"kind": "Hero"}}})
	if !isErr || !strings.Contains(asJSON(bad), "blocks.0.data.title") {
		t.Errorf("a Hero without title: %v", bad)
	}
	stale, isErr := toolCall(t, client, bearer, "cms.pages.setBlocks", map[string]any{"id": id, "lock_version": 99, "blocks": []any{}})
	if !isErr || !strings.Contains(asJSON(stale), "lock_version is now") {
		t.Errorf("a stale write: %v", stale)
	}
	set, isErr := toolCall(t, client, bearer, "cms.pages.setBlocks", map[string]any{"id": id, "lock_version": page["lock_version"], "blocks": []any{
		map[string]any{"kind": "Hero", "data": map[string]any{"title": map[string]any{"en": "Hello from the agent"}}},
	}})
	if isErr || len(set["blocks"].([]any)) != 1 {
		t.Fatalf("set blocks: %v", set)
	}

	found, _ := toolCall(t, client, bearer, "cms.pages.list", map[string]any{
		"where": map[string]any{"field": "blocks", "op": "contains", "value": "Hello from the agent"}, "fields": []any{"id", "blocks", "seo_missing"}})
	if asJSON(found) != `{"items":[{"blocks":["Hero"],"id":`+asJSON(id)+`,"seo_missing":["en.title","en.description","uk.title","uk.description"]}],"more":false}` {
		t.Errorf("pages with the block's text = %s", asJSON(found))
	}
	if wrong, isErr := toolCall(t, client, bearer, "cms.site.describe", map[string]any{"blocks": []any{"hero"}}); !isErr || !strings.Contains(asJSON(wrong), "No block kind hero") ||
		!strings.Contains(asJSON(wrong), "Hero") {
		t.Errorf("a kind in the wrong case = %v", wrong)
	}
	if hero, _ := toolCall(t, client, bearer, "cms.site.describe", map[string]any{"blocks": []any{"Hero"}}); len(hero["blocks"].([]any)) != 1 ||
		!strings.Contains(asJSON(hero["blocks"]), `"fields"`) {
		t.Errorf("describe of the Hero kind lists %s", asJSON(hero["blocks"]))
	}

	check, _ := toolCall(t, client, bearer, "cms.pages.check", map[string]any{"id": id})
	if check["ok"] != false || !strings.Contains(asJSON(check["issues"]), "translations.uk.name") {
		t.Errorf("check = %v", check)
	}
	md, _ := toolCall(t, client, bearer, "cms.pages.markdown", map[string]any{"id": id})
	if !strings.Contains(md["markdown"].(string), "Hello from the agent") {
		t.Errorf("markdown = %v", md["markdown"])
	}
	refused, isErr := toolCall(t, client, bearer, "cms.pages.publish", map[string]any{"id": id})
	if !isErr || !strings.Contains(asJSON(refused), "translations.uk.name") {
		t.Errorf("publish without a uk name: %v", refused)
	}
	toolCall(t, client, bearer, "cms.pages.update", map[string]any{"id": id, "translations": map[string]any{"uk": map[string]any{"name": "Допис агента"}}})
	published, isErr := toolCall(t, client, bearer, "cms.pages.publish", map[string]any{"id": id})
	if isErr || published["status"] != "published" {
		t.Errorf("publish = %v", published)
	}
	rows := auditRows(t, client)
	if last := rows[len(rows)-1]; last.event() != "published" || last.props()["via"] != "mcp" {
		t.Errorf("audit = %s %v", last.event(), last.props())
	}
}

// A --read token sees only the operations that read; a write is not there
// for it, in a script or over HTTP.
func TestAReadTokenOnMCPOnlyReads(t *testing.T) {
	client := blogClient(t)
	bearer := issue(t, client, "reader@example.test", "--read")

	names := opNames(t, client, bearer)
	if strings.Contains(names, "cms.pages.create") || !strings.Contains(names, "cms.pages.get") {
		t.Errorf("operations = %s", names)
	}
	got, isErr := toolCall(t, client, bearer, "cms.pages.unpublish", map[string]any{"id": 11})
	if !isErr || !strings.Contains(asJSON(got), "not in the registry") {
		t.Errorf("unpublish = %v", got)
	}
	res := client.WithToken(bearer).PostJSON("/api/cms/pages/unpublish", map[string]any{"id": 11})
	if res.Status != 404 { // a reader does not learn a write is there
		t.Errorf("unpublish over HTTP = %d %s", res.Status, res.Body)
	}
	page, isErr := toolCall(t, client, bearer, "cms.pages.get", map[string]any{"id": 11})
	if isErr || page["status"] != "published" {
		t.Errorf("get = %v", page)
	}
}

// describe labels the page's own fields in the panel's language, as the
// page editor does, not in English.
func TestDescribeLabelsPageFieldsInThePanelLocale(t *testing.T) {
	client := newTestClient(t,
		bootstrap.OptionsWith(nil, func(p *admin.Panel) { p.Locale = "uk" }),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "blog")
	bearer := issue(t, client, "agent@example.test", "")
	site, _ := toolCall(t, client, bearer, "cms.site.describe", nil)
	text := asJSON(site["page_fields"])
	if !strings.Contains(text, `"name (Назва): text, required, translatable"`) || !strings.Contains(text, `body (Контент): richtext`) {
		t.Errorf("page fields are not in Ukrainian: %s", truncate(text))
	}
	// The host's own labels too, from its lang/uk.json.
	if text := asJSON(site["blocks"]); !strings.Contains(text, `"label":"Питання та відповіді"`) {
		t.Errorf("the FAQ block is not in Ukrainian: %s", truncate(text))
	}
}

// Config.API.PanelTools brings the admin's generic tools back beside the
// cms's.
func TestPanelToolsAreOptIn(t *testing.T) {
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.API.PanelTools = true }, nil),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "blog")
	bearer := issue(t, client, "agent@example.test", "")
	if names := toolNames(t, client, bearer); names != "search,query,execute,run" {
		t.Errorf("tools = %s", names)
	}
}

// The agent moves a draft to the trash and brings it back; a published
// page must be unpublished first, and a read token can't trash.
func TestAnAgentTrashesAndRestoresAPage(t *testing.T) {
	client := blogClient(t)
	bearer := issue(t, client, "agent@example.test", "")
	page, _ := toolCall(t, client, bearer, "cms.pages.create", map[string]any{
		"parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": "Scratch"}, "uk": map[string]any{"name": "Чернетка"}},
	})
	id := page["id"]
	if got, isErr := toolCall(t, client, bearer, "cms.pages.trash", map[string]any{"id": id}); isErr {
		t.Fatalf("trash = %v", got)
	}
	if got, isErr := toolCall(t, client, bearer, "cms.pages.get", map[string]any{"id": id}); !isErr {
		t.Errorf("a trashed page still reads: %v", got)
	}
	back, isErr := toolCall(t, client, bearer, "cms.pages.restore", map[string]any{"id": id})
	if isErr || back["status"] != "draft" {
		t.Errorf("restore = %v", back)
	}
	if got, isErr := toolCall(t, client, bearer, "cms.pages.restore", map[string]any{"id": id}); !isErr || !strings.Contains(asJSON(got), "not in the trash") && !strings.Contains(asJSON(got), "No page") {
		t.Errorf("restoring a live page = %v", got)
	}
	if got, isErr := toolCall(t, client, bearer, "cms.pages.publish", map[string]any{"id": id}); isErr {
		t.Fatalf("publish = %v", got)
	}
	if got, isErr := toolCall(t, client, bearer, "cms.pages.trash", map[string]any{"id": id}); !isErr || !strings.Contains(asJSON(got), "Unpublish") {
		t.Errorf("trashing a published page = %v", got)
	}
	reader := issue(t, client, "reader@example.test", "--read")
	if names := opNames(t, client, reader); strings.Contains(names, "cms.pages.trash") {
		t.Errorf("a reader sees cms.pages.trash")
	}
}

// A write answers with what the next call needs, not the whole page.
func TestAWriteAnswersCompactly(t *testing.T) {
	client := blogClient(t)
	bearer := issue(t, client, "agent@example.test", "")
	page, _ := toolCall(t, client, bearer, "cms.pages.create", map[string]any{
		"parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": "Short"}},
	})
	if _, whole := page["translations"]; whole || page["lock_version"] == nil || page["id"] == nil {
		t.Errorf("create answered %v", page)
	}
	set, _ := toolCall(t, client, bearer, "cms.pages.setBlocks", map[string]any{"id": page["id"], "blocks": []any{
		map[string]any{"kind": "Hero", "data": map[string]any{"title": map[string]any{"en": "Hi"}}},
	}})
	if blocks := asJSON(set["blocks"]); !strings.Contains(blocks, `"kind":"Hero"`) || strings.Contains(blocks, "data") || len(asJSON(set)) > 600 {
		t.Errorf("set_blocks answered %s", asJSON(set))
	}
	full, _ := toolCall(t, client, bearer, "cms.pages.update", map[string]any{"id": page["id"], "return": "page",
		"translations": map[string]any{"en": map[string]any{"summary": "S"}}})
	if _, whole := full["translations"]; !whole {
		t.Errorf(`return "page" answered %v`, full)
	}
}

// An agent reads and changes settings through the settings pages' own
// fields and rules: unknown keys and rule failures are named, a secret only
// says whether it is set.
func TestAnAgentChangesSettings(t *testing.T) {
	client := blogClient(t)
	bearer := issue(t, client, "agent@example.test", "")
	groups, _ := toolCall(t, client, bearer, "cms.settings.list", map[string]any{})
	if described, _ := toolCall(t, client, bearer, "cms.site.describe", map[string]any{}); !strings.Contains(asJSON(described["settings"]), `"shop"`) {
		t.Errorf("describe settings = %v", described["settings"])
	}
	for _, key := range []string{`"site"`, `"seo"`, `"notifications"`, `"shop"`} {
		if !strings.Contains(asJSON(groups), key) {
			t.Errorf("groups lack %s: %s", key, asJSON(groups))
		}
	}
	shop, _ := toolCall(t, client, bearer, "cms.settings.get", map[string]any{"key": "shop"})
	if fields := asJSON(shop["fields"]); !strings.Contains(fields, "api_key (Payment API key): secret") || !strings.Contains(fields, `"currency: text, required"`) {
		t.Errorf("shop fields = %s", fields)
	}
	if values := asJSON(shop["values"]); !strings.Contains(values, `"currency":"EUR"`) || !strings.Contains(values, `"api_key":false`) {
		t.Errorf("shop values = %s", values)
	}
	bad, isErr := toolCall(t, client, bearer, "cms.settings.set", map[string]any{"key": "shop", "values": map[string]any{"nope": 1}})
	if !isErr || !strings.Contains(asJSON(bad), "values has no key [nope]") {
		t.Errorf("unknown key = %v", bad)
	}
	bad, isErr = toolCall(t, client, bearer, "cms.settings.set", map[string]any{"key": "shop", "values": map[string]any{"currency": ""}})
	if !isErr || !strings.Contains(asJSON(bad), "values.currency") {
		t.Errorf("empty required = %v", bad)
	}
	set, isErr := toolCall(t, client, bearer, "cms.settings.set", map[string]any{"key": "shop", "values": map[string]any{
		"currency": "USD", "api_key": "k-secret", "banner": map[string]any{"en": "Sale"},
	}})
	if values := asJSON(set["values"]); isErr || !strings.Contains(values, `"currency":"USD"`) || !strings.Contains(values, `"api_key":true`) ||
		strings.Contains(values, "k-secret") || !strings.Contains(values, `"Sale"`) {
		t.Errorf("set = %s", asJSON(set))
	}
	// A write leaves the keys it does not name: the secret stays set.
	set, _ = toolCall(t, client, bearer, "cms.settings.set", map[string]any{"key": "site", "values": map[string]any{"site_name": "Agent's site"}})
	if !strings.Contains(asJSON(set), "Agent's site") {
		t.Errorf("site = %s", asJSON(set))
	}
	// A number may be blank: the site then uses its default.
	set, isErr = toolCall(t, client, bearer, "cms.settings.set", map[string]any{"key": "seo", "values": map[string]any{
		"seo_default_description":      map[string]any{"en": "What we do"},
		"seo_sitemap_per_chunk":        nil,
		"seo_not_found_retention_days": nil,
	}})
	if isErr || !strings.Contains(asJSON(set), "What we do") {
		t.Errorf("seo = %s", asJSON(set))
	}
	again := client.WithToken(bearer).GetJSON(cms.APIPrefix + "/settings/shop").AssertOK().Body
	if !strings.Contains(again, `"api_key":true`) || !strings.Contains(again, `"currency":"USD"`) {
		t.Errorf("GET settings/shop = %s", again)
	}
	client.WithToken(bearer).GetJSON(cms.APIPrefix + "/settings/nope").AssertStatus(404)
	reader := issue(t, client, "reader@example.test", "--read")
	if names := opNames(t, client, reader); strings.Contains(names, "cms.settings.set") || !strings.Contains(names, "cms.settings.get") {
		t.Errorf("reader tools = %s", names)
	}
}

// An agent keeps the site's collections: create, change only what it sends
// (at the lock_version it read), list, delete; the entry form's rules hold.
func TestAnAgentKeepsCollections(t *testing.T) {
	client := blogClient(t)
	bearer := issue(t, client, "agent@example.test", "")
	described, _ := toolCall(t, client, bearer, "cms.site.describe", map[string]any{})
	if got := asJSON(described["collections"]); !strings.Contains(got, `"emails"`) || !strings.Contains(got, "address: text, required") || strings.Contains(got, "status") {
		t.Errorf("describe collections = %s", got)
	}
	bad, isErr := toolCall(t, client, bearer, "cms.entries.save", map[string]any{"collection": "emails", "data": map[string]any{"address": "not-an-email"}})
	if !isErr || !strings.Contains(asJSON(bad), "data.address") {
		t.Errorf("bad email = %v", bad)
	}
	bad, isErr = toolCall(t, client, bearer, "cms.entries.save", map[string]any{"collection": "emails", "data": map[string]any{"mail": "a@b.c"}})
	if !isErr || !strings.Contains(asJSON(bad), "data has no key [mail]; it takes: address") {
		t.Errorf("unknown key = %v", bad)
	}
	if bad, isErr = toolCall(t, client, bearer, "cms.entries.list", map[string]any{"collection": "faxes"}); !isErr || !strings.Contains(asJSON(bad), "emails") {
		t.Errorf("unknown collection = %v", bad)
	}
	made, isErr := toolCall(t, client, bearer, "cms.entries.save", map[string]any{"collection": "socials", "data": map[string]any{
		"name": "Telegram", "label": "TG", "href": "https://t.me/acme",
	}})
	if isErr || made["status"] != "published" || made["lock_version"] != float64(0) {
		t.Fatalf("create = %v", made)
	}
	id := made["id"]
	changed, isErr := toolCall(t, client, bearer, "cms.entries.save", map[string]any{"collection": "socials", "id": id, "lock_version": 0,
		"data": map[string]any{"label": "Tg"}, "status": "draft"})
	if isErr || changed["status"] != "draft" {
		t.Fatalf("update = %v", changed)
	}
	if stale, isErr := toolCall(t, client, bearer, "cms.entries.save", map[string]any{"collection": "socials", "id": id, "lock_version": 0,
		"data": map[string]any{"label": "X"}}); !isErr || !strings.Contains(asJSON(stale), "lock_version is now 1") {
		t.Errorf("stale = %v", stale)
	}
	list, _ := toolCall(t, client, bearer, "cms.entries.list", map[string]any{"collection": "socials"})
	if got := asJSON(list["items"]); !strings.Contains(got, `"label":"Tg"`) || !strings.Contains(got, `"href":"https://t.me/acme"`) || !strings.Contains(got, `"draft"`) ||
		!strings.Contains(got, `"updated_at":"`) || list["more"] != false {
		t.Errorf("list = %s", asJSON(list))
	}
	published, _ := toolCall(t, client, bearer, "cms.entries.list", map[string]any{"collection": "socials", "where": map[string]any{"field": "status", "op": "eq", "value": "published"}})
	if asJSON(published["items"]) != "[]" {
		t.Errorf("status=published = %s", asJSON(published))
	}
	later, _ := toolCall(t, client, bearer, "cms.entries.list", map[string]any{"collection": "socials", "where": map[string]any{"field": "updated_at", "op": "gte", "value": "2999-01-01"}})
	if asJSON(later["items"]) != "[]" {
		t.Errorf("updated_at >= 2999 = %s", asJSON(later))
	}
	if gone, isErr := toolCall(t, client, bearer, "cms.entries.delete", map[string]any{"collection": "socials", "id": id}); isErr {
		t.Fatalf("delete = %v", gone)
	}
	client.WithToken(bearer).GetJSON(cms.APIPrefix+"/collections/socials/entries").AssertOK().AssertJSONPath("data", []any{})
	if list, _ := toolCall(t, client, bearer, "cms.entries.list", map[string]any{"collection": "socials"}); asJSON(list["items"]) != "[]" {
		t.Errorf("a trashed entry is listed: %s", asJSON(list))
	}
	if refused, isErr := toolCall(t, client, bearer, "cms.entries.save", map[string]any{"collection": "socials", "id": id, "data": map[string]any{"label": "X"}}); !isErr {
		t.Errorf("a trashed entry was changed: %v", refused)
	}
	// Another collection's restore does not reach it.
	if refused, isErr := toolCall(t, client, bearer, "cms.entries.restore", map[string]any{"collection": "emails", "id": id}); !isErr {
		t.Errorf("restored through another collection: %v", refused)
	}
	if back, isErr := toolCall(t, client, bearer, "cms.entries.restore", map[string]any{"collection": "socials", "id": id}); isErr || back["status"] != "draft" {
		t.Fatalf("restore = %v", back)
	}
	if again, isErr := toolCall(t, client, bearer, "cms.entries.restore", map[string]any{"collection": "socials", "id": id}); !isErr || !strings.Contains(asJSON(again), "is in the trash") {
		t.Errorf("restoring a live entry = %v", again)
	}
}

// An agent edits a layout's own values and an area's blocks, and keeps a
// shared block placed in that area.
func TestAnAgentEditsLayoutsAndSharedBlocks(t *testing.T) {
	client := blogClient(t)
	bearer := issue(t, client, "agent@example.test", "")
	described, _ := toolCall(t, client, bearer, "cms.site.describe", map[string]any{})
	if got := asJSON(described["layouts"]); !strings.Contains(got, `"key":"promo"`) || !strings.Contains(got, `"areas":["banner"]`) || !strings.Contains(got, "copyright") {
		t.Errorf("describe layouts = %s", got)
	}
	if got, isErr := toolCall(t, client, bearer, "cms.layouts.update", map[string]any{"key": "shell", "values": map[string]any{"copyrite": "x"}}); !isErr ||
		!strings.Contains(asJSON(got), "values has no key [copyrite]") {
		t.Errorf("unknown layout key = %v", got)
	}
	shell, isErr := toolCall(t, client, bearer, "cms.layouts.update", map[string]any{"key": "shell", "values": map[string]any{
		"copyright": map[string]any{"en": "© Acme"},
	}})
	if isErr || !strings.Contains(asJSON(shell["values"]), "© Acme") {
		t.Fatalf("update shell = %v", shell)
	}
	// null in an optional translatable field is no value, as in a page block.
	shared, isErr := toolCall(t, client, bearer, "cms.sharedBlocks.save", map[string]any{"kind": "Hero", "name": "Sale banner",
		"data": map[string]any{"title": map[string]any{"en": "Sale"}, "subtitle": nil, "ctaLabel": map[string]any{"en": nil}}})
	if isErr || shared["id"] == nil {
		t.Fatalf("create shared = %v", shared)
	}
	if got, isErr := toolCall(t, client, bearer, "cms.sharedBlocks.save", map[string]any{"kind": "Hero", "name": "No title"}); !isErr || !strings.Contains(asJSON(got), "data.title") {
		t.Errorf("shared without its required title = %v", got)
	}
	area, isErr := toolCall(t, client, bearer, "cms.layouts.setBlocks", map[string]any{"key": "promo", "area": "banner", "blocks": []any{
		map[string]any{"shared": shared["id"]},
	}})
	if isErr || !strings.Contains(asJSON(area), `"shared":`) {
		t.Fatalf("set area = %v", area)
	}
	page, _ := toolCall(t, client, bearer, "cms.pages.get", map[string]any{"id": 11})
	placed, isErr := toolCall(t, client, bearer, "cms.pages.setBlocks", map[string]any{"id": 11, "lock_version": page["lock_version"], "blocks": []any{
		map[string]any{"shared": shared["id"]},
	}})
	if isErr {
		t.Fatalf("place a shared block on a page without its kind = %v", placed)
	}
	if page, _ = toolCall(t, client, bearer, "cms.pages.get", map[string]any{"id": 11}); !strings.Contains(asJSON(page["blocks"]), `"kind":"Hero"`) ||
		!strings.Contains(asJSON(page["blocks"]), `"shared":`) {
		t.Errorf("page blocks = %s", asJSON(page["blocks"]))
	}
	if got, isErr := toolCall(t, client, bearer, "cms.pages.setBlocks", map[string]any{"id": 11, "blocks": []any{map[string]any{"shared": 999}}}); !isErr ||
		!strings.Contains(asJSON(got), "blocks.0.kind") {
		t.Errorf("a missing shared block = %v", got)
	}
	toolCall(t, client, bearer, "cms.pages.setBlocks", map[string]any{"id": 11, "blocks": []any{}})
	if got, isErr := toolCall(t, client, bearer, "cms.layouts.setBlocks", map[string]any{"key": "promo", "area": "footer", "blocks": []any{}}); !isErr || !strings.Contains(asJSON(got), "it has: banner") {
		t.Errorf("unknown area = %v", got)
	}
	changed, isErr := toolCall(t, client, bearer, "cms.sharedBlocks.save", map[string]any{"id": shared["id"], "lock_version": 0,
		"data": map[string]any{"title": map[string]any{"en": "Big sale"}}})
	if isErr || changed["lock_version"] != float64(1) {
		t.Fatalf("update shared = %v", changed)
	}
	one, _ := toolCall(t, client, bearer, "cms.sharedBlocks.get", map[string]any{"id": shared["id"]})
	if one["uses"] != float64(1) || !strings.Contains(asJSON(one["data"]), "Big sale") || one["name"] != "Sale banner" {
		t.Errorf("shared = %v", one)
	}
	if got, isErr := toolCall(t, client, bearer, "cms.sharedBlocks.delete", map[string]any{"id": shared["id"]}); !isErr || !strings.Contains(asJSON(got), "placed in 1") {
		t.Errorf("delete placed = %v", got)
	}
	toolCall(t, client, bearer, "cms.layouts.setBlocks", map[string]any{"key": "promo", "area": "banner", "blocks": []any{}})
	if got, isErr := toolCall(t, client, bearer, "cms.sharedBlocks.delete", map[string]any{"id": shared["id"]}); isErr {
		t.Errorf("delete = %v", got)
	}
	promo := client.WithToken(bearer).GetJSON(cms.APIPrefix + "/layouts/promo").AssertOK().Body
	if !strings.Contains(promo, `"banner":[]`) {
		t.Errorf("GET layouts/promo = %s", promo)
	}
}

// An agent moving a site adds its redirects and changes only its own; a
// redirect is checked as the admin checks one.
func TestAnAgentMovesRedirects(t *testing.T) {
	client := blogClient(t)
	bearer := issue(t, client, "agent@example.test", "")
	made, isErr := toolCall(t, client, bearer, "cms.redirects.save", map[string]any{"from_path": "/how-we-work", "to_path": "/blog/first-post", "locale": "en"})
	if isErr || made["status_code"] != float64(301) || made["is_own"] != true {
		t.Fatalf("save = %v", made)
	}
	loop, isErr := toolCall(t, client, bearer, "cms.redirects.save", map[string]any{"from_path": "/how-we-work", "to_path": "/blog/first-post", "locale": "en"})
	if !isErr || !strings.Contains(asJSON(loop), "from_path") {
		t.Errorf("a duplicate from_path: %v", loop)
	}
	changed, isErr := toolCall(t, client, bearer, "cms.redirects.save", map[string]any{"id": made["id"], "from_path": "/services",
		"to_path": "/blog/first-post", "locale": "en", "status_code": 302})
	if isErr || changed["from_path"] != "services" || changed["status_code"] != float64(302) || changed["id"] != made["id"] {
		t.Errorf("change = %v", changed)
	}
	list, _ := toolCall(t, client, bearer, "cms.redirects.list", map[string]any{"where": map[string]any{"field": "locale", "op": "eq", "value": "en"}})
	if got := asJSON(list["items"]); !strings.Contains(got, `"from_path":"services"`) || strings.Contains(got, "how-we-work") {
		t.Errorf("list = %s", got)
	}
	draft, _ := toolCall(t, client, bearer, "cms.pages.create", map[string]any{"parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": "Soon", "slug": "soon"}}})
	if early, isErr := toolCall(t, client, bearer, "cms.redirects.save", map[string]any{"from_path": "/old-soon", "to_path": "/blog/soon", "locale": "en"}); !isErr ||
		!strings.Contains(asJSON(early), "Publish page "+asJSON(draft["id"])+" first") {
		t.Errorf("a redirect to a draft: %v", early)
	}
	theirs, isErr := toolCall(t, client, bearer, "cms.redirects.save", map[string]any{"id": 1, "from_path": "/x", "to_path": "/blog/first-post", "locale": "en"})
	if !isErr || !strings.Contains(asJSON(theirs), "cannot be changed through this token") {
		t.Errorf("an admin's redirect: %v", theirs)
	}
	if _, isErr := toolCall(t, client, bearer, "cms.redirects.delete", map[string]any{"id": made["id"]}); isErr {
		t.Error("delete refused")
	}
	reader := issue(t, client, "reader@example.test", "--read")
	if names := opNames(t, client, reader); !strings.Contains(names, "cms.redirects.list") || strings.Contains(names, "cms.redirects.save") || strings.Contains(names, "cms.redirects.delete") {
		t.Errorf("reader tools = %s", names)
	}
}

// The organization identity is the settings group "identity": an agent
// writes the address and opening hours by the admin form's rules, and the
// site's JSON-LD shows them.
func TestAnAgentWritesTheIdentity(t *testing.T) {
	client := blogClient(t)
	bearer := issue(t, client, "agent@example.test", "")
	if described, _ := toolCall(t, client, bearer, "cms.site.describe", map[string]any{}); !strings.Contains(asJSON(described["settings"]), `"identity"`) {
		t.Errorf("describe settings = %v", described["settings"])
	}
	bad, isErr := toolCall(t, client, bearer, "cms.settings.set", map[string]any{"key": "identity", "values": map[string]any{
		"identity_type": "local_business", "identity_opening_hours": []any{map[string]any{"days": []any{"Monday"}, "opens": "9am"}},
	}})
	if errs := asJSON(bad); !isErr || !strings.Contains(errs, "identity_street") || !strings.Contains(errs, "identity_opening_hours.0.opens") ||
		!strings.Contains(errs, "identity_opening_hours.0.closes") {
		t.Errorf("a local business without an address, bad hours: %s", errs)
	}
	set, isErr := toolCall(t, client, bearer, "cms.settings.set", map[string]any{"key": "identity", "values": map[string]any{
		"identity_type": "local_business", "identity_subtype": "ProfessionalService", "identity_legal_name": "Divotek LLC",
		"identity_street": map[string]any{"en": "1 Main St", "uk": "вул. Головна, 1"}, "identity_locality": map[string]any{"en": "Kyiv"},
		"identity_country": "UA", "identity_latitude": 50.45, "identity_longitude": 30.52,
		"identity_opening_hours": []any{map[string]any{"days": []any{"Monday", "Friday"}, "opens": "09:00", "closes": "18:00"}},
	}})
	if isErr {
		t.Fatalf("set = %s", asJSON(set))
	}
	if got := column(t, client, "tbtop_settings", "value", "key", "seo.identity.legal_name"); got != "Divotek LLC" {
		t.Errorf("seo.identity.legal_name = %v", got)
	}
	raw := asJSON(inertiaProps(t, client, "/"))
	for _, want := range []string{`"@type":"ProfessionalService"`, `"legalName":"Divotek LLC"`, `"streetAddress":"1 Main St"`, `"opens":"09:00"`, `"latitude":50.45`} {
		if !strings.Contains(raw, want) {
			t.Errorf("the site lacks %s: %s", want, truncate(raw))
		}
	}
	reader := issue(t, client, "reader@example.test", "--read")
	if got, isErr := toolCall(t, client, reader, "cms.settings.get", map[string]any{"key": "identity"}); isErr || !strings.Contains(asJSON(got["values"]), "Divotek LLC") {
		t.Errorf("reader get = %v", got)
	}
}

// A package's operations (Config.API.Ops) answer only a token whose user
// still has cms access, over HTTP and in a script, as the cms's own do.
func TestAPackagesOperationsRefuseAUserWithoutCMSAccess(t *testing.T) {
	client := newClientOn(t, "storage/testing.sqlite", func(cfg *cms.Config) {
		cfg.API.Ops = append(cfg.API.Ops, func(o *mcp.Ops) {
			o.Prefix("shop").Read("ping", "Answer pong.", func(*web.Request, struct{}) (string, error) { return "pong", nil })
		})
	})
	issue(t, client, "owner@example.com", "") // the first admin is the owner, who cannot be revoked
	bearer := issue(t, client, "editor@example.com", "")
	client.WithToken(bearer).PostJSON("/api/shop/ping", map[string]any{}).AssertOK()
	if got, isErr := toolCall(t, client, bearer, "shop.ping", nil); isErr || got["value"] != "pong" {
		t.Fatalf("ping = %v", got)
	}

	client.Command("cms:admin:revoke editor@example.com").AssertSuccessful()
	res := client.WithToken(bearer).PostJSON("/api/shop/ping", map[string]any{})
	if res.Status != 403 || !strings.Contains(res.Body, "no access to the CMS") {
		t.Errorf("ping over HTTP = %d %s", res.Status, res.Body)
	}
	if got, isErr := toolCall(t, client, bearer, "shop.ping", nil); !isErr || !strings.Contains(asJSON(got), "no access to the CMS") {
		t.Errorf("ping in a script = %v", got)
	}
}

// A repeater's rows are written whole: an agent changes one FAQ question by
// changing it in the page it read and sending the blocks back, which keeps
// the other locales; rows sent with one locale are all the block keeps.
func TestAnAgentChangesOneRepeaterRowOfAReadPage(t *testing.T) {
	client := blogClient(t)
	bearer := issue(t, client, "agent@example.test", "")
	row := func(n string) map[string]any {
		return map[string]any{"question": map[string]any{"en": "Q" + n, "uk": "П" + n}, "answer": map[string]any{"en": "A" + n, "uk": "В" + n}}
	}
	page, _ := toolCall(t, client, bearer, "cms.pages.create", map[string]any{"parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": "FAQ"}},
		"blocks": []any{
			map[string]any{"kind": "faq", "data": map[string]any{"items": []any{row("1"), row("2")}}},
			map[string]any{"kind": "Hero", "data": map[string]any{"title": map[string]any{"en": "Hello", "uk": "Привіт"}}},
		}})
	if asJSON(page["blocks"]) == "[]" || len(page["blocks"].([]any)) != 2 {
		t.Fatalf("created with blocks = %v", page)
	}
	hero := page["blocks"].([]any)[1].(map[string]any)["id"]
	edited, isErr := toolCall(t, client, bearer, "cms.pages.updateBlock", map[string]any{"id": page["id"], "block": hero, "lock_version": page["lock_version"],
		"data": map[string]any{"title": map[string]any{"uk": "Вітаємо"}}})
	if isErr || asJSON(edited["changes"]) != `[{"now":"Вітаємо","path":"data.title.uk","was":"Привіт"}]` || len(edited["blocks"].([]any)) != 2 {
		t.Errorf("one block's title in uk = %v", asJSON(edited))
	}
	if again, _ := toolCall(t, client, bearer, "cms.pages.updateBlock", map[string]any{"id": page["id"], "block": hero, "data": map[string]any{"title": map[string]any{"uk": "Вітаємо"}}}); asJSON(again["changes"]) != "[]" {
		t.Errorf("the same value again = %v", asJSON(again))
	}
	if none, isErr := toolCall(t, client, bearer, "cms.pages.updateBlock", map[string]any{"id": page["id"], "block": "nope", "data": map[string]any{}}); !isErr || !strings.Contains(asJSON(none), "no block nope") {
		t.Errorf("a block the page lacks = %v", none)
	}
	if read, _ := toolCall(t, client, bearer, "cms.pages.get", map[string]any{"id": page["id"]}); !strings.Contains(asJSON(read["blocks"]), `"title":{"en":"Hello","uk":"Вітаємо"}`) {
		t.Errorf("blocks after one block's change = %s", asJSON(read["blocks"]))
	}
	got, isErr := mcpCall(t, client, bearer, "run", map[string]any{"code": `
		const p = cms.pages.get({id: ` + asJSON(page["id"]) + `});
		const items = p.blocks[0].data.items;
		items[1].answer.uk = "Нова відповідь";
		const w = cms.pages.updateBlock({id: p.id, block: p.blocks[0].id, lock_version: p.lock_version, data: {items}});
		return [w.changes, cms.pages.get({id: p.id}).blocks[0].data.items];`})
	if want := `[[{"now":"Нова відповідь","path":"data.items.1.answer.uk","was":"В2"}],[{"answer":{"en":"A1","uk":"В1"},"question":{"en":"Q1","uk":"П1"}},{"answer":{"en":"A2","uk":"Нова відповідь"},"question":{"en":"Q2","uk":"П2"}}]]`; isErr || asJSON(got["result"]) != want {
		t.Errorf("rows after a read-change-write = %v", asJSON(got))
	}
	read, _ := toolCall(t, client, bearer, "cms.pages.get", map[string]any{"id": page["id"]})
	block := read["blocks"].([]any)[0].(map[string]any)
	toolCall(t, client, bearer, "cms.pages.setBlocks", map[string]any{"id": page["id"], "blocks": []any{
		map[string]any{"id": block["id"], "data": map[string]any{"items": []any{map[string]any{"question": map[string]any{"uk": "Нове"}}}}},
	}})
	if read, _ = toolCall(t, client, bearer, "cms.pages.get", map[string]any{"id": page["id"]}); asJSON(read["blocks"].([]any)[0].(map[string]any)["data"]) != `{"items":[{"question":{"uk":"Нове"}}]}` {
		t.Errorf("rows sent with one locale = %s", asJSON(read["blocks"]))
	}
	if text := describeText(t, client, bearer, "cms.pages.setBlocks"); !strings.Contains(text, "a repeater's rows are replaced whole") {
		t.Errorf("describe does not say a repeater is written whole:\n%s", text)
	}
}

// describeText is describe(path) as bearer's script reads it.
func describeText(t testing.TB, client *laraveltest.Client, bearer, path string) string {
	t.Helper()
	got, isErr := mcpCall(t, client, bearer, "run", map[string]any{"code": "return describe(" + asJSON(path) + ")"})
	if isErr {
		t.Fatalf("describe(%s): %v", path, got)
	}

	return got["result"].(string)
}

// Each answer a script reads next has the keys its describe types say: a
// key the type leaves out would be one the agent cannot know of.
func TestTheCmsAnswersHaveTheKeysDescribeTypes(t *testing.T) {
	client := blogClient(t)
	bearer := issue(t, client, "agent@example.test", "--submissions")
	shared, _ := toolCall(t, client, bearer, "cms.sharedBlocks.save", map[string]any{"kind": "Hero", "name": "S", "data": map[string]any{"title": map[string]any{"en": "x"}}})
	entry, _ := toolCall(t, client, bearer, "cms.entries.save", map[string]any{"collection": "socials", "data": map[string]any{"name": "Telegram", "label": "TG", "href": "https://t.me/a"}})
	calls := []struct {
		path string
		args map[string]any
	}{
		{"cms.pages.get", map[string]any{"id": 1}},
		{"cms.pages.get", map[string]any{"id": 10}},
		{"cms.pages.list", map[string]any{"limit": 1}},
		{"cms.pages.check", map[string]any{"id": 11}},
		{"cms.pages.markdown", map[string]any{"id": 11}},
		{"cms.pages.update", map[string]any{"id": 11, "is_indexable": true}},
		{"cms.settings.list", nil},
		{"cms.settings.get", map[string]any{"key": "site"}},
		{"cms.entries.list", map[string]any{"collection": "socials"}},
		{"cms.entries.save", map[string]any{"collection": "socials", "id": entry["id"], "data": map[string]any{"label": "Tg"}}},
		{"cms.layouts.get", map[string]any{"key": "promo"}},
		{"cms.layouts.setBlocks", map[string]any{"key": "promo", "area": "banner", "blocks": []any{}}},
		{"cms.sharedBlocks.list", nil},
		{"cms.sharedBlocks.get", map[string]any{"id": shared["id"]}},
		{"cms.media.list", nil},
		{"cms.redirects.list", nil},
		{"cms.submissions.list", map[string]any{"form": "ContactForm"}},
	}
	for _, c := range calls {
		code := "return " + c.path + "(" + asJSON(c.args) + ")"
		if c.args == nil {
			code = "return " + c.path + "()"
		}
		got, isErr := mcpCall(t, client, bearer, "run", map[string]any{"code": code})
		if isErr {
			t.Fatalf("%s: %v", c.path, got)
		}
		text := describeText(t, client, bearer, c.path)
		for _, key := range answerKeys(got["result"]) {
			if !strings.Contains(text, "\n  "+key+":") && !strings.Contains(text, "\n  "+key+"?:") {
				t.Errorf("%s answers %s, which its describe types leave out", c.path, key)
			}
		}
	}
}

// answerKeys are the keys of an answer, of its list's items and of the
// objects of those that hold objects (a page's blocks), one level down.
func answerKeys(v any) []string {
	var keys []string
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		switch v := v.(type) {
		case []any:
			for _, item := range v {
				walk(item, depth)
			}
		case map[string]any:
			for key, inner := range v {
				keys = append(keys, key)
				if depth < 2 && (key == "items" || key == "blocks" || key == "issues") {
					walk(inner, depth+1)
				}
			}
		}
	}
	walk(v, 0)

	return keys
}

// An operation of the host is signed in, logged and limited as the cms's own:
// cms.Audit names the token's user and the channel, a script counts as one
// request, and over the limit the answer is a 429.
func TestAHostOperationIsLoggedAndLimited(t *testing.T) {
	client := newClientOn(t, "storage/testing.sqlite", func(c *cms.Config) {
		c.AuditTypes = []cms.AuditType{{Key: "invoice", Events: []string{"refunded"}}}
		c.API.PerMinute = 5
		c.API.Ops = append(c.API.Ops, func(o *mcp.Ops) {
			o.Prefix("billing").Write("refund", "Refund.", func(r *web.Request, _ struct{}) (string, error) {
				return "ok", cms.Audit(r.Context(), cms.AuditEntry{Type: "invoice", ID: "1", Event: "refunded", Label: "Invoice 1"})
			})
		})
	})
	seedScenario(t, client, "blog")
	bearer := issue(t, client, "owner@example.com", "")
	vias := func() string {
		var out []string
		for _, r := range auditRows(t, client) {
			if r.event() == "refunded" {
				out = append(out, asString(r.props()["via"]))
			}
		}

		return strings.Join(out, " ")
	}
	client.WithToken(bearer).PostJSON("/api/billing/refund", map[string]any{}).AssertOK()
	toolCall(t, client, bearer, "billing.refund", nil)
	if got := vias(); got != "api mcp" {
		t.Errorf("logged via %q, want api mcp", got)
	}

	client.Travel(2 * time.Minute)
	script := `for (let i = 0; i < 20; i++) { cms.redirects.list({limit: 1}); billing.refund(); } return "done"`
	if got, isErr := mcpCall(t, client, bearer, "run", map[string]any{"code": script}); isErr || got["result"] != "done" {
		t.Errorf("one script of 40 calls: %v", got)
	}
	for _, path := range []string{"/api/billing/refund", "/api/cms/redirects/list", "/api/cms/v1/locales", mcpPath} {
		client.Travel(2 * time.Minute)
		as := client.WithToken(bearer)
		send := func() *webtest.Response {
			if strings.Contains(path, "/v1/") {
				return as.GetJSON(path)
			}

			return as.PostJSON(path, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
		}
		for i := range 5 {
			if res := send(); res.Status == 429 || res.Status >= 500 {
				t.Fatalf("%s number %d = %d", path, i+1, res.Status)
			}
		}
		if res := send(); res.Status != 429 || res.Header.Get("Retry-After") == "" {
			t.Errorf("%s over the limit = %d, Retry-After %q, want 429", path, res.Status, res.Header.Get("Retry-After"))
		}
	}
}
