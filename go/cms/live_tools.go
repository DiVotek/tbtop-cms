package cms

import (
	"maps"
	"slices"
	"strings"

	"go.laravel.com/db"
)

// liveModuleGuide is how an agent writes a live component.
const liveModuleGuide = `A live component is one TSX module, a block of the site, rendered on the server and hydrated in the browser. It may import react, react/jsx-runtime, @tbtop/live, @site/data, @site/actions and the host's modules (their d.ts are in cms_describe, live_components.modules).
- export default: the React component (hooks, state, effects are fine); it gets the block's props.
- export const fields: the editor's form, built with f from @tbtop/live. Types and the prop each gives: f.text(), f.textarea() → string; f.number() → number; f.boolean() → boolean; f.select(["a","b"]) → string (.multiple() → string[]); f.date() → "YYYY-MM-DD"; f.color() → "#rrggbb"; f.media() → image URL (.multiple() → URL[]); f.richtext() → sanitized HTML (render with dangerouslySetInnerHTML); f.link() → {href, type, label}; f.pages() → [{id, name, url}]; f.repeater({ ...fields }) → an array of objects of those fields (.min(n) .max(n)). Each takes .label(s) .help(s) .translatable() .required() .default(v). Values arrive as props, in the page's locale; a field left empty is null or missing.
- export function data({ props, locale }) (optional, synchronous, runs on the server): the object it returns is merged into the props. Its values may be calls of @site/data functions (latestPosts({ limit: 3 })): the cms runs them in Go before the render and puts their answers in their place. Do the rest of the work in the component.
- Actions run in the browser: import { subscribe } from "@site/actions"; await subscribe({ email }) answers the action's data or throws an Error with .status and .errors (by field) on a refusal.
- cms_put_component renders the module on the server with sample values for its fields and its data from the site, and refuses it when that throws; sample_html in the answer is the markup it rendered.
- Style with Tailwind classes (className): the cms compiles the classes it finds in the source against the site's theme, so write whole class names (not "bg-" + color). Inline styles work too.
Example:
import { f } from "@tbtop/live";
import { pages } from "@site/data";
import { useState } from "react";
export const fields = { title: f.text().label("Title").translatable().required(), limit: f.number().default(6) };
export function data({ props }) { return { posts: pages({ type: "article", limit: props.limit ?? 6 }) }; }
export default function LatestPosts({ title, posts }) { const [n, setN] = useState(3); return <section className="grid gap-2 p-6"><h2 className="text-2xl font-bold">{title}</h2>{posts.slice(0, n).map(p => <a key={p.id} href={p.url}>{p.name}</a>)}{n < posts.length && <button onClick={() => setN(n + 3)}>More</button>}</section>; }`

// liveTools are the MCP tools of live components (Config.Live).
func liveTools() []mcpTool {
	name := map[string]any{"name": toolStr("The component's name, PascalCase (LatestPosts); it is the block kind pages store.")}

	return []mcpTool{
		{name: "cms_list_components", run: (*apiCall).liveList,
			description: "List the live components (blocks written as code): name, whether published, whether the draft differs, their fields. shipped ones come with the cms and follow its updates; save a source under a shipped name to fork it (fork_of_shipped), which stops following them."},
		{name: "cms_get_component", run: (*apiCall).liveGet, properties: name, required: []string{"name"},
			description: "One live component: its draft source, its published source and lock_version."},
		{name: "cms_put_component", writes: true, run: (*apiCall).livePut, required: []string{"name", "source"},
			properties: map[string]any{"name": name["name"], "source": toolStr("The whole TSX module."),
				"lock_version": map[string]any{"type": "integer", "description": "The lock_version you read; leave out for a new component."}},
			description: "Create or change a live component's draft. The cms compiles it at once and answers with the compile errors (line:column) to fix, or with its fields. The site keeps the published version until cms_publish_component.\n\n" + liveModuleGuide},
		{name: "cms_publish_component", writes: true, run: (*apiCall).livePublish, properties: name, required: []string{"name"},
			description: "Publish a live component's draft: the site renders it from the next request, and the block kind appears in the editor and in cms_describe. Each publish is a release (cms_list_component_releases) you can go back to."},
		{name: "cms_list_component_releases", run: (*apiCall).liveReleases,
			description: "The last 20 releases of live components, newest first: id, note, and the module URL of every component it published."},
		{name: "cms_rollback_components", writes: true, run: (*apiCall).liveRollback, required: []string{"release"},
			properties:  map[string]any{"release": map[string]any{"type": "integer", "description": "The release id from cms_list_component_releases."}},
			description: "Put every live component of a release back as it was published then (a component it did not have stays as it is). The rollback is a release too."},
		{name: "cms_component_errors", run: (*apiCall).liveErrorList,
			description: "The server render's last errors and warnings (a component that threw, React's warnings), with the page URL: check after a publish."},
	}
}

func (a *apiCall) liveRow(name string) (*LiveComponentRow, error) {
	return firstRow[LiveComponentRow](a, db.Table(tableLiveComponents).WhereEq("name", name))
}

func liveRefused(status int, message string, errs ...string) apiAnswer {
	body := map[string]any{"message": message}
	if len(errs) > 0 {
		body["errors"] = errs
	}

	return apiJSON(status, body)
}

func (a *apiCall) liveList() (apiAnswer, error) {
	if err := a.c.ensureLive(a); err != nil {
		return apiAnswer{}, err
	}
	rows, err := db.Table(tableLiveComponents).OrderBy("name").Get[LiveComponentRow](a)
	if err != nil {
		return apiAnswer{}, err
	}
	out := make([]any, 0, len(rows))
	shipped := shippedLive()
	forked := map[string]bool{}
	for _, row := range rows {
		item := map[string]any{"name": row.Name, "published": row.PublishedSource != nil,
			"draft_differs": row.PublishedSource == nil || *row.PublishedSource != row.DraftSource, "lock_version": row.LockVersion}
		if _, ok := shipped[row.Name]; ok {
			item["fork_of_shipped"], forked[row.Name] = true, true
		}
		if entry, ok := a.c.blockMap()[row.Name]; ok && entry.live != nil {
			item["fields"] = entry.live.fields
		}
		out = append(out, item)
	}
	for _, name := range slices.Sorted(maps.Keys(shipped)) {
		if forked[name] {
			continue
		}
		item := map[string]any{"name": name, "published": true, "shipped": true}
		if entry, ok := a.c.blockMap()[name]; ok && entry.live != nil {
			item["fields"] = entry.live.fields
		}
		out = append(out, item)
	}

	return apiJSON(200, map[string]any{"data": out}), nil
}

func (a *apiCall) liveGet() (apiAnswer, error) {
	name, _ := a.input["name"].(string)
	row, err := a.liveRow(name)
	if err != nil {
		return apiAnswer{}, err
	}
	shipped, isShipped := shippedLive()[name]
	if row == nil && isShipped {
		return apiJSON(200, map[string]any{"name": name, "shipped": true, "published_source": shipped,
			"note": "Shipped with the cms and updated with it. To change it, save your source under this name (no lock_version): that fork replaces it and stops following updates."}), nil
	}
	if row == nil {
		return liveRefused(404, "No live component ["+name+"]."), nil
	}
	answer := map[string]any{"name": row.Name, "draft_source": row.DraftSource, "published_source": row.PublishedSource,
		"lock_version": row.LockVersion, "published_at": row.PublishedAt}
	if isShipped {
		answer["fork_of_shipped"] = true
		answer["shipped_source"] = shipped
	}

	return apiJSON(200, answer), nil
}

func (a *apiCall) livePut() (apiAnswer, error) {
	if err := a.c.ensureLive(a); err != nil {
		return apiAnswer{}, err
	}
	name, _ := a.input["name"].(string)
	source, _ := a.input["source"].(string)
	if !liveName.MatchString(name) || name == "LiveComponent" || name == "Fragment" {
		return liveRefused(422, "name must be PascalCase letters and digits (LatestPosts)."), nil
	}
	if entry, ok := a.c.blockMap()[name]; ok && entry.live == nil {
		return liveRefused(422, "["+name+"] is one of the host's blocks; pick another name."), nil
	}
	if strings.TrimSpace(source) == "" {
		return liveRefused(422, "source is empty."), nil
	}
	a.c.live.mu.Lock()
	build, errs := a.c.compileLiveLocked(a, name, source)
	a.c.live.mu.Unlock()
	if len(errs) > 0 {
		return liveRefused(422, "The module does not compile; nothing was saved.", errs...), nil
	}
	html, logs, err := a.c.liveCheck(a, a.locales.def, build)
	if err != nil {
		const why = "render: the module compiles but throws when rendered with sample values for its fields and its data from the site (fields an editor leaves empty arrive as null): "

		return liveRefused(422, "The module does not render; nothing was saved.", append([]string{why + err.Error()}, logs...)...), nil
	}
	row, err := a.liveRow(name)
	if err != nil {
		return apiAnswer{}, err
	}
	version, hasVersion := a.input["lock_version"]
	if row == nil {
		if _, err := db.Table(tableLiveComponents).InsertGetID(a, db.Values{"name": name, "draft_source": source, "lock_version": 0,
			"created_at": now(a), "updated_at": now(a)}); err != nil {
			return apiAnswer{}, err
		}
	} else {
		v, _ := PHPString(version)
		if !hasVersion || v != formatNumber(float64(row.LockVersion)) {
			return liveRefused(409, "lock_version is missing or stale: read the component with cms_get_component first."), nil
		}
		n, err := db.Table(tableLiveComponents).WhereEq("id", row.ID).WhereEq("lock_version", row.LockVersion).
			Update(a, db.Values{"draft_source": source, "lock_version": row.LockVersion + 1, "updated_at": now(a)})
		if err != nil {
			return apiAnswer{}, err
		}
		if n == 0 {
			return liveRefused(409, "The component changed since you read it."), nil
		}
	}
	row, err = a.liveRow(name)
	if err != nil {
		return apiAnswer{}, err
	}

	answer := map[string]any{"name": name, "lock_version": row.LockVersion, "fields": build.fields, "loader": build.loader,
		"draft_src": liveSrc(build.hash), "css_bytes": len(build.css), "published": row.PublishedSource != nil, "next": "cms_publish_component to put it on the site"}
	if html != "" {
		// What it renders with sample values: check the markup.
		answer["sample_html"] = truncateRunes(html, 2000)
	}
	if len(logs) > 0 {
		answer["warnings"] = logs
	}

	return apiJSON(200, answer), nil
}

func (a *apiCall) livePublish() (apiAnswer, error) {
	if err := a.c.ensureLive(a); err != nil {
		return apiAnswer{}, err
	}
	name, _ := a.input["name"].(string)
	row, err := a.liveRow(name)
	if err != nil || row == nil {
		return liveRefused(404, "No live component ["+name+"]."), err
	}
	a.c.live.mu.Lock()
	build, errs := a.c.compileLiveLocked(a, name, row.DraftSource)
	a.c.live.mu.Unlock()
	if len(errs) > 0 {
		return liveRefused(422, "The draft does not compile.", errs...), nil
	}
	if _, err := db.Table(tableLiveComponents).WhereEq("id", row.ID).Update(a, db.Values{"published_source": row.DraftSource,
		"published_at": now(a), "lock_version": row.LockVersion + 1, "updated_at": now(a)}); err != nil {
		return apiAnswer{}, err
	}
	if err := a.c.registerLive(name, build); err != nil {
		return liveRefused(422, err.Error()), nil
	}
	a.c.live.ssr.invalidate()
	a.c.store.content.bump(a)
	release, err := a.c.recordLiveRelease(a, "publish "+name)
	if err != nil {
		return apiAnswer{}, err
	}

	return apiJSON(200, map[string]any{"name": name, "lock_version": row.LockVersion + 1, "src": liveSrc(build.hash), "release": release,
		"block_kinds": slices.Clone(a.c.blockOrderList())}), nil
}
