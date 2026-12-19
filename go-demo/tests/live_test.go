package tests

import (
	"net"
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
  intro: f.richtext().translatable(),
  cover: f.media(),
  more: f.link(),
  features: f.repeater({ name: f.text().translatable().required(), color: f.color() }).max(6),
};

export function loader({ props, cms }) {
  return { posts: cms.pages({ type: "article", limit: props.limit ?? 3 }) };
}

type Post = { id: string; name: string; url: string };

export default function LatestPosts({ title, posts }: { title: string; posts: Post[] }) {
  const [open, setOpen] = useState(false);
  return (
    <section className="rounded-xl bg-brand p-6 md:grid-cols-3">
      <h2 className={open ? "text-white" : "text-brand"} onClick={() => setOpen(!open)}>{title}</h2>
      {posts.map((p) => <a key={p.id} href={p.url}>{p.name}</a>)}
    </section>
  );
}
`

// An agent writes a block as code through MCP: a broken module comes back
// with its line, a good one compiles, publishes and renders with its
// loader's data, on the server (the cms is the Inertia SSR server) and in
// the browser, which gets its module by hash.
func TestLiveComponentFromMCPToThePage(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ssrURL := "http://" + ln.Addr().String()
	_ = ln.Close()
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) {
			c.Live = true
			c.LiveCSS = `@import "tailwindcss/theme" layer(theme); @import "tailwindcss/utilities" layer(utilities); @theme { --color-brand: #6d28d9; }`
			c.API.PerMinute = -1
		}, nil),
		testEnv(t, "INERTIA_SSR", "true", "INERTIA_SSR_URL", ssrURL),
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
	if isErr || put["loader"] != true || !strings.Contains(asJSON(put["fields"]), `{"label":"Title","name":"title","required":true,"translatable":true,"type":"text"}`) ||
		!strings.Contains(asJSON(put["fields"]), `{"fields":[{"name":"name","required":true,"translatable":true,"type":"text"},{"name":"color","type":"color"}],"max":6,"name":"features","type":"repeater"}`) {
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
		map[string]any{"kind": "LatestPosts", "data": map[string]any{"title": map[string]any{"en": "Latest", "uk": "Нове"}, "limit": 2,
			"intro":    map[string]any{"en": "<p>Fresh <b>posts</b></p>"},
			"features": []any{map[string]any{"name": map[string]any{"en": "Fast", "uk": "Швидко"}, "color": "#ff0000"}}}},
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
	if props["title"] != "Latest" || len(props["posts"].([]any)) != 2 || asJSON(props["features"]) != `[{"color":"#ff0000","name":"Fast"}]` ||
		props["intro"] != "<p>Fresh <strong>posts</strong></p>" {
		t.Errorf("props = %v", asJSON(props))
	}

	html := client.Get(link.Path)
	for _, want := range []string{`data-server-rendered="true"`, `data-live-component="LatestPosts"`, `<h2 class="text-brand">Latest</h2>`, `href="/blog/first-post"`} {
		if !strings.Contains(html.Body, want) {
			t.Errorf("the server render misses %s: %s", want, truncate(html.Body[strings.Index(html.Body, "<body"):]))
		}
	}

	module := client.Get(live["src"].(string))
	if module.Status != 200 || !strings.Contains(module.Header.Get("Content-Type"), "javascript") ||
		!strings.Contains(module.Body, "__tbtopLive") || strings.Contains(module.Body, "from\"react\"") {
		t.Errorf("module %d %s: %s", module.Status, module.Header.Get("Content-Type"), truncate(module.Body))
	}
	css := client.Get(live["css"].(string))
	for _, want := range []string{"--color-brand: #6d28d9", ".bg-brand", ".rounded-xl", ".text-white", `.md\:grid-cols-3`} {
		if css.Status != 200 || !strings.Contains(css.Body, want) {
			t.Errorf("css %d misses %s: %s", css.Status, want, truncate(css.Body))
		}
	}
	if client.Get("/_cms/ui/0000000000000000.js").Status != 404 {
		t.Error("an unknown hash is served")
	}
}

const newsBlock = `import { f } from "@tbtop/live";
import { latestPosts } from "@site/data";
import { subscribe } from "@site/actions";
import { Button, Card, Container } from "@site/ui";
import { useState } from "react";

export const fields = { title: f.text().translatable().required() };

export function data({ props }) {
  return { posts: latestPosts({ limit: 2 }) };
}

export default function News({ title, posts }) {
  const [email, setEmail] = useState("");
  const [done, setDone] = useState(false);
  return (
    <Container>
      <h2 className="text-3xl">{title}</h2>
      {posts.map((p) => <Card key={p.id} title={p.title} href={p.url} />)}
      {done ? <p>Thanks</p> : <form onSubmit={async (e) => { e.preventDefault(); await subscribe({ email }); setDone(true); }}>
        <input value={email} onChange={(e) => setEmail(e.target.value)} />
        <Button type="submit">Subscribe</Button>
      </form>}
    </Container>
  );
}
`

// A live component builds on what the host gives it: its UI kit, its data
// functions (resolved in Go before the server render) and its actions, all
// typed for the agent in cms_describe.
func TestLiveComponentUsesTheHostAPI(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ssrURL := "http://" + ln.Addr().String()
	_ = ln.Close()
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.API.PerMinute = -1 }, nil),
		testEnv(t, "INERTIA_SSR", "true", "INERTIA_SSR_URL", ssrURL),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "blog")
	bearer := issue(t, client, "agent@example.test", "")

	site, _ := toolCall(t, client, bearer, "cms_describe", map[string]any{})
	var modules string
	for _, dts := range site["live_components"].(map[string]any)["modules"].(map[string]any) {
		modules += dts.(string)
	}
	for _, want := range []string{
		`export interface PostCard { id: string; title: string; url: string }`,
		`export declare function latestPosts(input: { limit?: number }): PostCard[];`,
		`export declare function subscribe(input: { email: string }): Promise<Subscribed>;`,
		`export declare function Card(props: { title: string; href?: string; children?: ReactNode }): JSX.Element;`,
		`export declare function pages(input: { type: string; limit?: number }): PageRef[];`,
	} {
		if !strings.Contains(modules, want) {
			t.Errorf("describe misses %s: %s", want, truncate(modules))
		}
	}

	throws := `import { f } from "@tbtop/live";
export const fields = { note: f.text() };
export default function Broken({ note, items }) { return <ul>{items.map((i) => <li>{i}</li>)}</ul>; }`
	refused, isErr := toolCall(t, client, bearer, "cms_put_component", map[string]any{"name": "Broken", "source": throws})
	if !isErr || !strings.Contains(asJSON(refused), "throws when rendered with sample values") || !strings.Contains(asJSON(refused), "reading 'map'") {
		t.Errorf("a component that throws = %v", refused)
	}
	put, isErr := toolCall(t, client, bearer, "cms_put_component", map[string]any{"name": "News", "source": newsBlock})
	if isErr || !strings.Contains(asText(put["sample_html"]), `<h2 class="text-3xl">Sample title</h2>`) || !strings.Contains(asText(put["sample_html"]), `First post`) {
		t.Fatalf("put = %v", put)
	}
	toolCall(t, client, bearer, "cms_publish_component", map[string]any{"name": "News"})
	page, _ := toolCall(t, client, bearer, "cms_create_page", map[string]any{"parent_id": 10, "translations": map[string]any{
		"en": map[string]any{"name": "News"}, "uk": map[string]any{"name": "Новини"}}})
	toolCall(t, client, bearer, "cms_set_blocks", map[string]any{"id": page["id"], "lock_version": page["lock_version"], "blocks": []any{
		map[string]any{"kind": "News", "data": map[string]any{"title": map[string]any{"en": "News", "uk": "Новини"}}}}})
	published, _ := toolCall(t, client, bearer, "cms_publish_page", map[string]any{"id": page["id"]})
	link, _ := url.Parse(published["url"].(map[string]any)["en"].(string))

	html := client.Get(link.Path).Body
	for _, want := range []string{`data-live-component="News"`, `<div class="mx-auto max-w-5xl px-4"><h2 class="text-3xl">News</h2>`,
		`<article class="rounded-lg border p-4" data-ui="card"><h3 class="font-semibold"><a href="/blog/first-post">First post</a>`,
		`data-ui="button">Subscribe</button>`} {
		if !strings.Contains(html, want) {
			t.Errorf("the server render misses %s: %s", want, truncate(html[strings.Index(html, `id="app"`):]))
		}
	}

	// A new version, a release per publish, and back.
	got, _ := toolCall(t, client, bearer, "cms_get_component", map[string]any{"name": "News"})
	v2 := strings.Replace(newsBlock, `<h2 className="text-3xl">{title}</h2>`, `<h2 className="text-4xl">{title === "Boom" ? null.x : title}</h2>`, 1)
	if put, isErr := toolCall(t, client, bearer, "cms_put_component", map[string]any{"name": "News", "source": v2, "lock_version": got["lock_version"]}); isErr {
		t.Fatalf("put v2 = %v", put)
	}
	toolCall(t, client, bearer, "cms_publish_component", map[string]any{"name": "News"})
	if html := client.Get(link.Path).Body; !strings.Contains(html, `<h2 class="text-4xl">News</h2>`) {
		t.Errorf("v2 is not on the page: %s", truncate(html[strings.Index(html, `id="app"`):]))
	}
	releases, _ := toolCall(t, client, bearer, "cms_list_component_releases", map[string]any{})
	list := releases["data"].([]any)
	if len(list) != 2 || list[1].(map[string]any)["note"] != "publish News" {
		t.Fatalf("releases = %v", asJSON(releases))
	}
	if back, isErr := toolCall(t, client, bearer, "cms_rollback_components", map[string]any{"release": list[1].(map[string]any)["id"]}); isErr {
		t.Fatalf("rollback = %v", back)
	}
	if html := client.Get(link.Path).Body; !strings.Contains(html, `<h2 class="text-3xl">News</h2>`) {
		t.Errorf("the rollback is not on the page: %s", truncate(html[strings.Index(html, `id="app"`):]))
	}

	// A component that throws on the page leaves the rest of the page, and
	// the agent reads the error.
	toolCall(t, client, bearer, "cms_rollback_components", map[string]any{"release": list[0].(map[string]any)["id"]})
	fresh, _ := toolCall(t, client, bearer, "cms_get_page", map[string]any{"id": page["id"]})
	toolCall(t, client, bearer, "cms_set_blocks", map[string]any{"id": page["id"], "lock_version": fresh["lock_version"], "blocks": []any{
		map[string]any{"kind": "News", "data": map[string]any{"title": map[string]any{"en": "Boom", "uk": "Бум"}}}}})
	toolCall(t, client, bearer, "cms_publish_page", map[string]any{"id": page["id"]})
	if html := client.Get(link.Path).Body; !strings.Contains(html, `data-server-rendered="true"`) || strings.Contains(html, `data-live-component="News"`) {
		t.Errorf("a throwing block: %s", truncate(html[strings.Index(html, `id="app"`):]))
	}
	errs, _ := toolCall(t, client, bearer, "cms_component_errors", map[string]any{})
	if !strings.Contains(asJSON(errs), "/blog/news") || !strings.Contains(asJSON(errs), "null") {
		t.Errorf("errors = %v", asJSON(errs))
	}

	// The cms ships PostList; forking it replaces it on the site.
	listed, _ := toolCall(t, client, bearer, "cms_list_components", map[string]any{})
	if !strings.Contains(asJSON(listed), `"name":"PostList","published":true,"shipped":true`) {
		t.Errorf("list = %v", truncate(asJSON(listed)))
	}
	fresh, _ = toolCall(t, client, bearer, "cms_get_page", map[string]any{"id": page["id"]})
	toolCall(t, client, bearer, "cms_set_blocks", map[string]any{"id": page["id"], "lock_version": fresh["lock_version"], "blocks": []any{
		map[string]any{"kind": "PostList", "data": map[string]any{"title": map[string]any{"en": "All posts", "uk": "Усі"}}}}})
	toolCall(t, client, bearer, "cms_publish_page", map[string]any{"id": page["id"]})
	if html := client.Get(link.Path).Body; !strings.Contains(html, `<h2 class="mb-4 text-2xl font-semibold">All posts</h2>`) || !strings.Contains(html, `>First post</a>`) {
		t.Errorf("shipped PostList: %s", truncate(html[strings.Index(html, `id="app"`):]))
	}
	shipped, _ := toolCall(t, client, bearer, "cms_get_component", map[string]any{"name": "PostList"})
	fork := strings.Replace(asText(shipped["published_source"]), `className="mb-4 text-2xl font-semibold"`, `className="mb-4 text-5xl"`, 1)
	if put, isErr := toolCall(t, client, bearer, "cms_put_component", map[string]any{"name": "PostList", "source": fork}); isErr {
		t.Fatalf("fork = %v", put)
	}
	toolCall(t, client, bearer, "cms_publish_component", map[string]any{"name": "PostList"})
	if html := client.Get(link.Path).Body; !strings.Contains(html, `<h2 class="mb-4 text-5xl">All posts</h2>`) {
		t.Errorf("forked PostList: %s", truncate(html[strings.Index(html, `id="app"`):]))
	}

	ok := client.PostJSON("/_cms/actions/subscribe", map[string]any{"email": "ann@example.test"})
	if ok.Status != 200 || !strings.Contains(ok.Body, `"data":{"email":"ann@example.test"}`) {
		t.Errorf("subscribe = %d %s", ok.Status, ok.Body)
	}
	bad := client.PostJSON("/_cms/actions/subscribe", map[string]any{"email": "nope"})
	if bad.Status != 422 || !strings.Contains(bad.Body, `"email":"Enter a valid email."`) {
		t.Errorf("a bad email = %d %s", bad.Status, bad.Body)
	}
	if client.PostJSON("/_cms/actions/nothing", nil).Status != 404 {
		t.Error("an unknown action answers")
	}
}
