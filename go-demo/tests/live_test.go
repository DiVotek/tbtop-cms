package tests

import (
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

const latestPosts = `import { f } from "@tbtop/live";
import { useState } from "react";

export const fields = {
  title: f.text().label("Title").translatable().required(),
  limit: f.number().label("How many").default(3),
};

export function loader({ props, cms }) {
  return { posts: cms.pages({ type: "article", limit: props.limit ?? 3 }) };
}

type Post = { id: string; name: string; url: string };

export default function LatestPosts({ title, posts }: { title: string; posts: Post[] }) {
  const [open, setOpen] = useState(false);
  return (
    <section>
      <h2 onClick={() => setOpen(!open)}>{title}</h2>
      {posts.map((p) => <a key={p.id} href={p.url}>{p.name}</a>)}
    </section>
  );
}
`

// An agent writes a block as code through MCP: a broken module comes back
// with its line, a good one compiles, publishes and renders with its
// loader's data, and the browser gets its module by hash.
func TestLiveComponentFromMCPToThePage(t *testing.T) {
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.Live = true; c.API.PerMinute = -1 }, nil),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "blog")
	bearer := issue(t, client, "agent@example.test", "")

	broken, isErr := toolCall(t, client, bearer, "cms_put_component", map[string]any{"name": "LatestPosts", "source": "export default function X() { return <div> }"})
	if !isErr || !strings.Contains(asJSON(broken), "LatestPosts:1:4") {
		t.Errorf("a broken module = %v", broken)
	}
	foreign, isErr := toolCall(t, client, bearer, "cms_put_component", map[string]any{"name": "LatestPosts", "source": `import x from "lodash"; export default () => x`})
	if !isErr || !strings.Contains(asJSON(foreign), `import \"lodash\" is not available`) {
		t.Errorf("a foreign import = %v", foreign)
	}
	if hero, isErr := toolCall(t, client, bearer, "cms_put_component", map[string]any{"name": "Hero", "source": latestPosts}); !isErr {
		t.Errorf("a live component took the host's Hero: %v", hero)
	}

	put, isErr := toolCall(t, client, bearer, "cms_put_component", map[string]any{"name": "LatestPosts", "source": latestPosts})
	if isErr || put["loader"] != true || !strings.Contains(asJSON(put["fields"]), `{"label":"Title","name":"title","required":true,"translatable":true,"type":"text"}`) {
		t.Fatalf("put = %v", put)
	}
	if _, isErr := toolCall(t, client, bearer, "cms_publish_component", map[string]any{"name": "LatestPosts"}); isErr {
		t.Fatal("publish refused")
	}
	site, _ := toolCall(t, client, bearer, "cms_describe", map[string]any{"blocks": []any{"LatestPosts"}})
	if !strings.Contains(asJSON(site["blocks"]), `"kind":"LatestPosts"`) {
		t.Errorf("describe misses the live block: %v", truncate(asJSON(site["blocks"])))
	}

	page, _ := toolCall(t, client, bearer, "cms_create_page", map[string]any{"parent_id": 10, "translations": map[string]any{
		"en": map[string]any{"name": "Live"}, "uk": map[string]any{"name": "Наживо"}}})
	if bad, isErr := toolCall(t, client, bearer, "cms_set_blocks", map[string]any{"id": page["id"], "blocks": []any{map[string]any{"kind": "LatestPosts"}}}); !isErr {
		t.Errorf("a LatestPosts without its required title was saved: %v", bad)
	}
	if set, isErr := toolCall(t, client, bearer, "cms_set_blocks", map[string]any{"id": page["id"], "lock_version": page["lock_version"], "blocks": []any{
		map[string]any{"kind": "LatestPosts", "data": map[string]any{"title": map[string]any{"en": "Latest", "uk": "Нове"}, "limit": 2}},
	}}); isErr {
		t.Fatalf("set blocks: %v", set)
	}
	published, isErr := toolCall(t, client, bearer, "cms_publish_page", map[string]any{"id": page["id"]})
	if isErr {
		t.Fatalf("publish page: %v", published)
	}
	link, _ := url.Parse(published["url"].(map[string]any)["en"].(string))

	elements := inertiaProps(t, client, link.Path)["render"].(map[string]any)["elements"].(map[string]any)
	var live map[string]any
	for _, el := range elements {
		if e := el.(map[string]any); e["type"] == "LiveComponent" {
			live = e["props"].(map[string]any)
		}
	}
	if live == nil || live["kind"] != "LatestPosts" {
		t.Fatalf("no LiveComponent element: %v", asJSON(elements))
	}
	props := live["props"].(map[string]any)
	if props["title"] != "Latest" || len(props["posts"].([]any)) != 2 {
		t.Errorf("props = %v", asJSON(props))
	}

	module := client.Get(live["src"].(string))
	if module.Status != 200 || !strings.Contains(module.Header.Get("Content-Type"), "javascript") ||
		!strings.Contains(module.Body, "__tbtopLive") || strings.Contains(module.Body, "from\"react\"") {
		t.Errorf("module %d %s: %s", module.Status, module.Header.Get("Content-Type"), truncate(module.Body))
	}
	if client.Get("/_cms/ui/0000000000000000.js").Status != 404 {
		t.Error("an unknown hash is served")
	}
}
