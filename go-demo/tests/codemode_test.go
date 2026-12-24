package tests

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

func codeClient(t testing.TB) *laraveltest.Client {
	t.Helper()
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.API.PerMinute = -1; c.API.CodeTimeout = 2 * time.Second }, nil),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "blog")

	return client
}

// run builds pages in one call: the cms operations are functions at their
// paths, a refusal throws, a wrong name names the nearest ones, and only
// what the script returns comes back.
func TestCodeModeBuildsPagesInOneCall(t *testing.T) {
	client := codeClient(t)
	bearer := issue(t, client, "agent@example.test", "")

	got, isErr := mcpCall(t, client, bearer, "run", map[string]any{"code": `
		const made = [];
		for (const name of ["One", "Two", "Three"]) {
			const p = cms.pages.create({ parent_id: 10, translations: { en: { name } } });
			cms.pages.setBlocks({ id: p.id, blocks: [{ kind: "Hero", data: { title: { en: name + " hero" } } }] });
			made.push(p.id);
		}
		let refused = "";
		try { cms.pages.setBlocks({ id: made[0], blocks: [{ kind: "Hero" }] }); } catch (e) { refused = e.message; }
		console.log("made", made.length);
		return { made, refused, check: cms.pages.check({ id: made[0] }).ok };
	`})
	if isErr {
		t.Fatalf("run = %v", got)
	}
	result := got["result"].(map[string]any)
	if len(result["made"].([]any)) != 3 || !strings.Contains(result["refused"].(string), "blocks.0.data.title") || result["check"] != false {
		t.Errorf("result = %v", result)
	}
	if asJSON(got["logs"]) != `["made 3"]` || got["calls"] != float64(8) {
		t.Errorf("logs %v, calls %v", got["logs"], got["calls"])
	}

	broken, isErr := mcpCall(t, client, bearer, "run", map[string]any{"code": "console.log('before'); return cms.pages.lst()"})
	if text := asJSON(broken); !isErr || !strings.Contains(text, "cms.pages has: cms.pages.list") || !strings.Contains(text, "before") {
		t.Errorf("broken = %v", broken)
	}
	loop, isErr := mcpCall(t, client, bearer, "run", map[string]any{"code": "while (true) {}"})
	if !isErr || !strings.Contains(asJSON(loop), "out of time") {
		t.Errorf("an endless loop = %v", loop)
	}
	// The heap is capped per run: a script that keeps allocating stops at the
	// limit, even inside a try, instead of growing the process.
	hog, isErr := mcpCall(t, client, bearer, "run", map[string]any{"code": `
		const a = []; try { for (let i = 0; ; i++) a.push({ i, s: "v" + i }); } catch (e) { return "caught"; }
	`})
	if !isErr || !strings.Contains(asJSON(hog), "64 MiB") {
		t.Errorf("a memory hog = %v", hog)
	}
	reader := issue(t, client, "reader@example.test", "--read")
	if names := opNames(t, client, reader); strings.Contains(names, "cms.pages.create") {
		t.Errorf("a read token sees a write: %s", names)
	}
	if denied, isErr := mcpCall(t, client, reader, "run", map[string]any{"code": "return cms.pages.create({translations: {en: {name: 'x'}}})"}); !isErr {
		t.Errorf("a read token wrote: %v", denied)
	}
}

// describe prints one level of the cms at a time, as TypeScript.
func TestDescribeWalksTheCMS(t *testing.T) {
	client := codeClient(t)
	bearer := issue(t, client, "agent@example.test", "")
	got, _ := mcpCall(t, client, bearer, "run", map[string]any{"code": `return [describe(), describe("cms"), describe("cms.pages.setBlocks"), describe("cms.pages")]`})
	levels := got["result"].([]any)
	if !strings.Contains(levels[0].(string), `describe("cms")`) || !strings.Contains(levels[1].(string), `describe("cms.pages"): Pages`) {
		t.Errorf("levels = %v", levels[:2])
	}
	if pages := levels[2].(string); !strings.Contains(pages, "function setBlocks(args: {") || !strings.Contains(pages, "lock_version?: number;") {
		t.Errorf("cms.pages.setBlocks = %s", truncate(pages))
	}
	if pages := levels[3].(string); !strings.Contains(pages, "function setBlocks(") || !strings.Contains(pages, "function list(") {
		t.Errorf("cms.pages = %s", truncate(pages))
	}
}

// The same work, ten pages with a block each and a check, through tool
// calls one by one and through one run.
func BenchmarkTenPagesByToolCalls(b *testing.B) {
	client := codeClient(b)
	bearer := issue(b, client, "agent@example.test", "")
	bytes, trips := 0, 0
	b.ResetTimer()
	for b.Loop() {
		for i := range 10 {
			trips += 3
			page, _ := toolCall(b, client, bearer, "cms.pages.create", map[string]any{
				"parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": fmt.Sprintf("P%d", i)}},
			})
			set, _ := toolCall(b, client, bearer, "cms.pages.setBlocks", map[string]any{"id": page["id"], "blocks": []any{
				map[string]any{"kind": "Hero", "data": map[string]any{"title": map[string]any{"en": "Hi"}}},
			}})
			check, _ := toolCall(b, client, bearer, "cms.pages.check", map[string]any{"id": page["id"]})
			bytes += len(asJSON(page)) + len(asJSON(set)) + len(asJSON(check))
		}
	}
	b.ReportMetric(float64(bytes)/float64(b.N), "result-bytes/op")
	b.ReportMetric(float64(trips)/float64(b.N), "round-trips/op")
}

func BenchmarkTenPagesByCodeMode(b *testing.B) {
	client := codeClient(b)
	bearer := issue(b, client, "agent@example.test", "")
	bytes := 0
	b.ResetTimer()
	for b.Loop() {
		got, _ := mcpCall(b, client, bearer, "run", map[string]any{"code": `
			const out = [];
			for (let i = 0; i < 10; i++) {
				const p = cms.pages.create({ parent_id: 10, translations: { en: { name: "P" + i } } });
				cms.pages.setBlocks({ id: p.id, blocks: [{ kind: "Hero", data: { title: { en: "Hi" } } }] });
				out.push({ id: p.id, ok: cms.pages.check({ id: p.id }).ok });
			}
			return out;
		`})
		bytes += len(asJSON(got))
	}
	b.ReportMetric(float64(bytes)/float64(b.N), "result-bytes/op")
	b.ReportMetric(1, "round-trips/op")
}

// The sandbox alone: a fresh VM running an empty script.
func BenchmarkCodeModeEmptyRun(b *testing.B) {
	client := codeClient(b)
	bearer := issue(b, client, "agent@example.test", "")
	b.ResetTimer()
	for b.Loop() {
		mcpCall(b, client, bearer, "run", map[string]any{"code": "return 1"})
	}
}
