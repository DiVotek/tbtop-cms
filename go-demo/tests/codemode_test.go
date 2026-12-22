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
		bootstrap.OptionsWith(func(c *cms.Config) { c.API.CodeMode = true; c.API.PerMinute = -1; c.API.CodeTimeout = 2 * time.Second }, nil),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "blog")

	return client
}

// cms_run builds pages in one call: the cms tools are functions, a refusal
// throws, and only what the script returns comes back.
func TestCodeModeBuildsPagesInOneCall(t *testing.T) {
	client := codeClient(t)
	bearer := issue(t, client, "agent@example.test", "")

	got, isErr := toolCall(t, client, bearer, "cms_run", map[string]any{"code": `
		const made = [];
		for (const name of ["One", "Two", "Three"]) {
			const p = cms.createPage({ parent_id: 10, translations: { en: { name } } });
			cms.setBlocks({ id: p.id, blocks: [{ kind: "Hero", data: { title: { en: name + " hero" } } }] });
			made.push(p.id);
		}
		let refused = "";
		try { cms.setBlocks({ id: made[0], blocks: [{ kind: "Hero" }] }); } catch (e) { refused = e.message; }
		console.log("made", made.length);
		return { made, refused, check: cms.checkPage({ id: made[0] }).ok };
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

	broken, isErr := toolCall(t, client, bearer, "cms_run", map[string]any{"code": "console.log('before'); return cms.cms_list_pages()"})
	if text := asJSON(broken); !isErr || !strings.Contains(text, "Did you mean cms.listPages?") || !strings.Contains(text, "createPage, deleteEntry") || !strings.Contains(text, "before") {
		t.Errorf("broken = %v", broken)
	}
	loop, isErr := toolCall(t, client, bearer, "cms_run", map[string]any{"code": "while (true) {}"})
	if !isErr || !strings.Contains(asJSON(loop), "2s") {
		t.Errorf("an endless loop = %v", loop)
	}
	// The heap is capped per run: a script that keeps allocating stops at the
	// limit, even inside a try, instead of growing the process.
	hog, isErr := toolCall(t, client, bearer, "cms_run", map[string]any{"code": `
		const a = []; try { for (let i = 0; ; i++) a.push({ i, s: "v" + i }); } catch (e) { return "caught"; }
	`})
	if !isErr || !strings.Contains(asJSON(hog), "64 MiB") {
		t.Errorf("a memory hog = %v", hog)
	}
	reader := issue(t, client, "reader@example.test", "--read")
	if names := toolNames(t, client, reader); strings.Contains(names, "cms_run") {
		t.Errorf("a read token sees cms_run: %s", names)
	}
	if denied, isErr := toolCall(t, client, reader, "cms_run", map[string]any{"code": "return 1"}); !isErr {
		t.Errorf("a read token ran cms_run: %v", denied)
	}

	big, _ := toolCall(t, client, bearer, "cms_run", map[string]any{"code": `
		for (let i = 0; i < 2000; i++) console.log("x".repeat(100));
		return "y".repeat(200000);
	`})
	if cut := big["result"].(map[string]any); cut["truncated"] != true || cut["bytes"] != float64(200002) {
		t.Errorf("a big result = %v", cut["bytes"])
	}
	if logs := big["logs"].([]any); len(logs) > 170 || !strings.Contains(asJSON(logs[len(logs)-1]), "logs cut") {
		t.Errorf("logs not cut: %d lines", len(logs))
	}
}

// The same work, ten pages with a block each and a check, through tool
// calls one by one and through one cms_run.
func BenchmarkTenPagesByToolCalls(b *testing.B) {
	client := codeClient(b)
	bearer := issue(b, client, "agent@example.test", "")
	bytes, trips := 0, 0
	b.ResetTimer()
	for b.Loop() {
		for i := range 10 {
			trips += 3
			page, _ := toolCall(b, client, bearer, "cms_create_page", map[string]any{
				"parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": fmt.Sprintf("P%d", i)}},
			})
			set, _ := toolCall(b, client, bearer, "cms_set_blocks", map[string]any{"id": page["id"], "blocks": []any{
				map[string]any{"kind": "Hero", "data": map[string]any{"title": map[string]any{"en": "Hi"}}},
			}})
			check, _ := toolCall(b, client, bearer, "cms_check_page", map[string]any{"id": page["id"]})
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
		got, _ := toolCall(b, client, bearer, "cms_run", map[string]any{"code": `
			const out = [];
			for (let i = 0; i < 10; i++) {
				const p = cms.createPage({ parent_id: 10, translations: { en: { name: "P" + i } } });
				cms.setBlocks({ id: p.id, blocks: [{ kind: "Hero", data: { title: { en: "Hi" } } }] });
				out.push({ id: p.id, ok: cms.checkPage({ id: p.id }).ok });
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
		toolCall(b, client, bearer, "cms_run", map[string]any{"code": "return 1"})
	}
}
