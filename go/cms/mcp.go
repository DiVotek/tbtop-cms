package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/mcp"
	"go.laravel.com/web"
)

/* The site owner's own agent (Claude Desktop and the like) over MCP. The
agent signs in with a cms API token (cms:api-token) and acts as its user. It
gets one tool, run: a script that calls the cms's operations by path
(cms.pages.get({id: 11})), which run the API's own handlers, and reads their
types with describe(path). The same operations answer at POST
/api/cms/pages/get and so on. The panel's generic tools (search, query,
execute) are left out unless Config.API.PanelTools. A --read token sees only
the operations that read. */

const mcpInstructions = "This is a website's CMS. Use the run tool: a script calls the operations by path, " +
	"such as cms.pages.list() or cms.pages.update({id, lock_version, translations}). " +
	"Start with cms.site.describe(): page types and their fields, block kinds, locales, layouts, settings groups and collections; " +
	"describe(\"cms\") lists the namespaces (pages, settings, entries, layouts, sharedBlocks, redirects, media, submissions) " +
	"and describe(\"cms.pages\") their operations with argument types. " +
	"describe() lists every namespace, the cms's and those the site adds; read a namespace's describe before using it. " +
	"Pass the lock_version you read to every write. Translatable values are objects by locale. " +
	"A write answers with id, status, lock_version, url and block ids; add return: \"page\" for the whole page. " +
	"A media value takes an id or {url, alt}."

// cmsNamespaces describe the cms's levels of the registry.
var cmsNamespaces = []mcp.Namespace{
	{Path: "cms", Description: "The website: its pages, settings, collections, layouts, shared blocks, redirects, media and form submissions. Start with cms.site.describe()."},
	{Path: "cms.site", Description: "What the site is made of: locales, page types, block kinds, layouts, settings groups, collections."},
	{Path: "cms.pages", Description: "Pages: their texts by locale, fields, blocks, publishing and the trash."},
	{Path: "cms.submissions", Description: "What visitors sent through the site's forms."},
	{Path: "cms.settings", Description: "Settings groups: site name and logo, SEO, identity, notifications, the site's own."},
	{Path: "cms.entries", Description: "Entries of the site's collections (phones, emails, social links, the site's own lists)."},
	{Path: "cms.layouts", Description: "Layouts (the shell: header and footer around every page) and their areas' blocks."},
	{Path: "cms.sharedBlocks", Description: "Shared blocks: one block placed on many pages and layouts."},
	{Path: "cms.media", Description: "The media library."},
	{Path: "cms.redirects", Description: "Redirects from old paths to the site's pages."},
}

// MCP is the panel's MCP config for the site owner's agent: base with the
// cms's authentication, read-only check, its operations and the host's
// (Config.API.Ops), and the run tool's limits. The same operations are the
// cms's HTTP API (POST /api/cms/pages/get), which the cms mounts itself with
// Config.API.Enabled; base.Ops are this MCP server's alone.
func (c *CMS) MCP(user func(ctx context.Context, id string) any, base mcp.Config) mcp.Config {
	cfg := base
	cfg.Authenticate = func(r *web.Request) any {
		token, err := c.lookupToken(r.Context(), r.BearerToken(), true)
		if err != nil || token == nil {
			return nil
		}

		return user(r.Context(), token.userID)
	}
	cfg.ReadOnly = func(r *web.Request, _ any) bool {
		token, err := c.lookupToken(r.Context(), r.BearerToken(), false)

		return err != nil || token == nil || !token.access.writes()
	}
	cfg.NoPanelTools = cfg.NoPanelTools || !c.cfg.API.PanelTools
	if cfg.Instructions == "" && cfg.NoPanelTools {
		cfg.Instructions = mcpInstructions
	}
	cfg.Ops = func(o *mcp.Ops) {
		c.apiOps(o)
		if base.Ops != nil {
			base.Ops(o)
		}
	}
	if cfg.Codemode == nil {
		cfg.Codemode = &mcp.Codemode{Timeout: c.cfg.API.CodeTimeout}
	}

	return cfg
}

// apiOps are the cms's operations and the ones packages and the host add
// (Config.API.Ops).
func (c *CMS) apiOps(o *mcp.Ops) {
	c.mcpOps(o)
	o.Middleware(mcp.MiddlewareFunc(c.cmsAccess)).Group(func(o *mcp.Ops) {
		for _, declare := range c.cfg.API.Ops {
			declare(o)
		}
	})
}

// cmsAccess refuses a call whose token's user has lost cms access, as the
// cms's own operations do (apiStart): a token outlives a revoked user.
func (c *CMS) cmsAccess(call *mcp.Call, next mcp.Next) (any, error) {
	token, err := c.lookupToken(call.Request.Context(), call.Request.BearerToken(), false)
	if err != nil {
		return nil, err
	}
	if token == nil {
		return nil, &admin.HTTPError{Status: http.StatusUnauthorized, Message: "Unauthenticated."}
	}
	if ok, err := c.IsAdmin(call.Request.Context(), token.userID); err != nil || !ok {
		if err != nil {
			return nil, err
		}

		return nil, &admin.HTTPError{Status: http.StatusForbidden, Message: "The token's user has no access to the CMS."}
	}

	return next(call)
}

// opsAPI is the HTTP API of apiOps, signed in by the cms's API tokens: a
// --read token reads only.
func (c *CMS) opsAPI() *mcp.API {
	return mcp.NewAPI(mcp.APIConfig{
		Authenticate: func(r *web.Request) any {
			token, err := c.lookupToken(r.Context(), r.BearerToken(), true)
			if err != nil || token == nil {
				return nil
			}

			return token
		},
		ReadOnly: func(_ *web.Request, token any) bool { return !token.(*apiToken).access.writes() },
		Ops:      c.apiOps,
	})
}

// mcpTool is one cms operation: its path in the registry and how its
// arguments reach the API handler.
type mcpTool struct {
	path, description string
	writes            bool
	// page: the tool names a page by "id"; versioned: it takes "lock_version".
	page, versioned bool
	// args are arguments that are route parameters of the same name.
	args       []string
	properties map[string]any
	required   []string
	run        func(*apiCall) (apiAnswer, error)
}

func (c *CMS) mcpOps(o *mcp.Ops) {
	for _, ns := range cmsNamespaces {
		o.Prefix(ns.Path).Describe(ns.Description)
	}
	for _, t := range cmsTools() {
		properties := map[string]any{}
		required := append([]string(nil), t.required...)
		if t.page {
			properties["id"] = toolInt("The page id.")
			required = append([]string{"id"}, required...)
		}
		if t.versioned {
			properties["lock_version"] = map[string]any{"type": "integer",
				"description": "The lock_version you read; refused if it changed since."}
		}
		if t.writes {
			properties["return"] = map[string]any{"type": "string", "enum": []string{"page"},
				"description": `"page": answer with the whole record, not only its ids and lock_version.`}
		}
		for k, v := range t.properties {
			properties[k] = v
		}
		schema := map[string]any{"type": "object", "properties": properties}
		if len(required) > 0 {
			schema["required"] = required
		}
		add := o.AddRead
		if t.writes {
			add = o.AddWrite
		}
		add(mcp.Op{
			Path: t.path, Description: t.description, Input: schema,
			Call: func(r *web.Request, args map[string]any) (any, error) { return c.runTool(r, t, args) },
		})
	}
}

// runTool opens an API call of the request's token and runs t on args.
func (c *CMS) runTool(r *web.Request, t mcpTool, args map[string]any) (any, error) {
	token, err := c.lookupToken(r.Context(), r.BearerToken(), false)
	if err != nil {
		return nil, err
	}
	if token == nil {
		return nil, &admin.HTTPError{Status: 401, Message: "Unauthenticated."}
	}
	input := map[string]any{}
	params := map[string]string{}
	version, whole := "", false
	for k, v := range args {
		switch {
		case t.writes && k == "return":
			whole = v == "page"
		case t.page && k == "id":
			params["page"], _ = PHPString(v)
		case slices.Contains(t.args, k):
			params[k], _ = PHPString(v)
		case t.versioned && k == "lock_version":
			if v != nil {
				version, _ = PHPString(v)
			}
		default:
			input[k] = v
		}
	}
	call, refused, err := c.apiStart(r, token, input, t.writes, "mcp")
	if err != nil {
		return nil, err
	}
	answer := deref(refused)
	if refused == nil {
		call.params, call.version = params, version
		if answer, err = t.run(call); err != nil {
			return nil, err
		}
	}
	if page, ok := answer.body.(*Object); ok && t.writes && !whole && answer.status < 400 {
		answer.body = compactPage(page)
	}

	return toolResult(answer)
}

// compactPage is a write's answer to an agent: what it needs for the next
// call (id, lock_version, the block ids), not the whole page it just sent.
// {"return": "page"} asks for the whole page.
func compactPage(page *Object) *Object {
	if _, isPage := page.Get("lock_version"); !isPage {
		return page
	}
	out := &Object{}
	for _, key := range []string{"id", "type", "subtype", "title", "status", "display_state", "lock_version", "url", "preview_url"} {
		if v, ok := page.Get(key); ok {
			out.Set(key, v)
		}
	}
	if list, ok := page.Get("blocks"); ok {
		blocks := []any{}
		for _, item := range anyList(list) {
			if b, ok := item.(*Object); ok {
				id, _ := b.Get("id")
				kind, _ := b.Get("kind")
				blocks = append(blocks, Obj("id", id, "kind", kind))
			}
		}
		out.Set("blocks", blocks)
	}

	return out
}

// toolResult is an API answer as a tool's result: the body, or an error the
// agent can act on.
func toolResult(answer apiAnswer) (any, error) {
	if answer.status < 400 {
		if answer.body == nil {
			return map[string]any{"ok": true}, nil
		}

		return answer.body, nil
	}
	raw, err := marshal(answer.body)
	if err != nil {
		return nil, err
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	message, _ := body["message"].(string)
	switch answer.status {
	case 422:
		return nil, &admin.HTTPError{Status: 422, Message: message, Body: map[string]any{"errors": body["errors"]}}
	case 412:
		message = fmt.Sprintf("%s Its lock_version is now %v.", message, body["lock_version"])
	}

	return nil, toolMessage(message)
}

// toolMessage is a refusal the agent can act on; it goes back verbatim.
type toolMessage string

func (m toolMessage) Error() string        { return string(m) }
func (m toolMessage) AgentMessage() string { return string(m) }

func toolStr(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

// toolInt is an integer argument, described unless description is "".
func toolInt(description string) map[string]any {
	if description == "" {
		return map[string]any{"type": "integer"}
	}

	return map[string]any{"type": "integer", "description": description}
}

func toolObj(description string) map[string]any {
	return map[string]any{"type": "object", "description": description}
}

var toolPageBody = map[string]any{
	"translations": toolObj(`By locale: {"en": {"name", "heading", "summary", "body" (HTML: p, br, h2-h4, ul, ol, li, strong, em, s, u, code, pre (a code block), a, blockquote; a picture is <img data-media-id="12" alt="...">, the id from the media library), "slug", "seo": {"title", "description", ...}}}.`),
	"fields":       toolObj("The page type's own fields, as cms.site.describe lists them under fields.*."),
	"image":        map[string]any{"description": "A media id, or {url, alt} to import the file."},
	"og_image":     map[string]any{"description": "A media id, or {url, alt} to import the file."},
	"external_id":  toolStr("Your own id for the page (e.g. from the system you import from): a create with an id a page holds returns that page."),
	"schema":       toolObj(`The page's JSON-LD type and its facts: {"type": one of the page type's schema_types from cms.site.describe, "fields": that type's fields}.`),
}

func withBody(extra map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range toolPageBody {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}

	return out
}

func cmsTools() []mcpTool {
	return []mcpTool{
		{path: "cms.site.describe", run: (*apiCall).describe,
			description: "Start here. What the site is made of: locales, page fields, page types and subtypes (their fields, which children they take), block kinds, page counts. Pass blocks to get the fields of those block kinds.",
			properties: map[string]any{"blocks": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
				"description": `Block kinds whose fields to include, or ["all"].`}}},
		{path: "cms.pages.list", run: (*apiCall).index,
			description: "List pages, 50 a page, in tree order. Filters: parent_id, type, status (draft|published), q (name or heading), updated_since (date), external_id.",
			properties: map[string]any{
				"parent_id": toolInt(""), "type": toolStr("A page type key."), "status": toolStr("draft or published."),
				"q": toolStr("Text in the name or heading."), "updated_since": toolStr("A date or date-time."), "external_id": toolStr("Your own id."),
				"page": toolInt(""), "per_page": toolInt(""),
			}},
		{path: "cms.pages.get", page: true, run: (*apiCall).show,
			description: "One page: its texts by locale, fields, blocks (in order, with data), URLs, preview_url for a draft and lock_version."},
		{path: "cms.pages.check", page: true, run: (*apiCall).checkPage,
			description: "What is wrong with a page: missing names, addresses or SEO texts in the shown locales, blocks without required values or of a kind the site lacks. Run it after a change and before publishing."},
		{path: "cms.pages.markdown", page: true, run: (*apiCall).pageMarkdown,
			description: "The page as markdown, the way an agent or a search engine reads it, a draft too. Read it back after a change.",
			properties:  map[string]any{"locale": toolStr("A site locale; default the default one.")}},
		{path: "cms.pages.create", writes: true, run: (*apiCall).create,
			description: "Create a draft page of a type (default article) under parent_id where the tree allows it. Then set its blocks with cms.pages.setBlocks and publish with cms.pages.publish.",
			properties: withBody(map[string]any{
				"type":         toolStr("A page type key from cms.site.describe, or a subtype's key (then the page is its base type with that subtype)."),
				"subtype":      toolStr("A subtype of type from cms.site.describe; its fields go under fields beside the type's."),
				"parent_id":    toolInt(""),
				"published_at": map[string]any{"type": []string{"string", "null"}, "description": "When the page goes live once published (a date or date-time); a later one schedules it."},
				"unpublish_at": map[string]any{"type": []string{"string", "null"}, "description": "When the page comes off the site (a date or date-time, after published_at)."},
			}), required: []string{"translations"}},
		{path: "cms.pages.update", writes: true, page: true, versioned: true, run: (*apiCall).update,
			description: "Change a page's texts, fields, images, external_id, subtype, parent, indexing or its publish and unpublish times: only the keys sent are written. On a published page the change goes live. A new parent_id moves the page and its subtree (their URLs follow), where the tree allows it.",
			properties: withBody(map[string]any{
				"subtype":      map[string]any{"type": []string{"string", "null"}, "description": "A subtype of the page's type from cms.site.describe; null for none."},
				"parent_id":    map[string]any{"type": []string{"integer", "null"}, "description": "The new parent page; null for the top level."},
				"is_indexable": map[string]any{"type": "boolean", "description": "false keeps the page out of search engines (noindex) and the sitemap."},
				"published_at": map[string]any{"type": []string{"string", "null"}, "description": "When the page goes live (a date or date-time); a later one on a published page schedules it again."},
				"unpublish_at": map[string]any{"type": []string{"string", "null"}, "description": "When the page comes off the site (a date or date-time, after published_at); null for never."},
			})},
		{path: "cms.pages.trash", writes: true, page: true, versioned: true, run: (*apiCall).destroy,
			description: "Move a draft page to the trash (unpublish a published one first). It keeps its slugs and comes back with cms.pages.restore. Not for system pages or pages with children."},
		{path: "cms.pages.restore", writes: true, page: true, run: (*apiCall).restore,
			description: "Bring a page back from the trash, as a draft, under its parent (refused while the parent is in the trash)."},
		{path: "cms.pages.setBlocks", writes: true, page: true, versioned: true, run: (*apiCall).putBlocks,
			description: `Replace a page's whole block list, in order. Keep a block by its id (data is laid over its values), add one with {kind, data}, leave one out to remove it. {"shared": id} places a shared block (its kind comes from the shared block). Block kinds and fields: cms.site.describe.`,
			properties: map[string]any{"blocks": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{
				"id": toolStr("A block the page holds."), "kind": toolStr("A block kind, for a new block."),
				"active": map[string]any{"type": "boolean"}, "data": toolObj("Field values; translatable ones by locale."),
				"shared": toolInt("A shared block from cms.sharedBlocks.get; a new item needs no kind with it."),
			}}}}, required: []string{"blocks"}},
		{path: "cms.pages.publish", writes: true, page: true, versioned: true, run: (*apiCall).publish,
			description: "Publish a draft now, or at published_at. Refused while a shown locale has no name.",
			properties:  map[string]any{"published_at": toolStr("A date or date-time; default now.")}},
		{path: "cms.pages.unpublish", writes: true, page: true, versioned: true, run: (*apiCall).unpublish,
			description: "Take a published page back to draft."},
		{path: "cms.submissions.list", run: (*apiCall).submissions, args: []string{"form"},
			description: "A form's submissions (what visitors sent through it), newest first, 50 a page. Personal data: only a token issued with --submissions reads them.",
			properties: map[string]any{
				"form":        toolStr("The form block's kind, as cms.site.describe lists it under blocks."),
				"lead_status": map[string]any{"type": "string", "enum": []string{"new", "read", "processed", "discarded"}},
				"page":        toolInt(""), "per_page": toolInt(""),
			}, required: []string{"form"}},
		{path: "cms.submissions.delete", writes: true, run: (*apiCall).deleteSubmission, args: []string{"id"},
			description: "Delete one form submission for good (the audit log keeps that it was deleted). Only a token issued with --submissions.",
			properties:  map[string]any{"id": toolInt("The submission id from cms.submissions.list.")},
			required:    []string{"id"}},
		{path: "cms.settings.get", run: (*apiCall).settingsGroupOrList, args: []string{"group"},
			description: "Site settings (site name and logo, SEO, notifications, the site's own groups). Without group: the groups. With group: its fields and current values; a secret shows only whether it is set.",
			properties:  map[string]any{"group": toolStr("A group key from the list.")}},
		{path: "cms.settings.set", writes: true, run: (*apiCall).saveSettings, args: []string{"group"},
			description: "Change settings of one group: only the keys sent change, checked by the settings page's own rules. A media value takes an id or {url, alt}; null or \"\" clears a secret.",
			properties: map[string]any{"group": toolStr("A group key from cms.settings.get."),
				"values": toolObj("Field values by key, as cms.settings.get lists them; translatable ones by locale.")},
			required: []string{"group", "values"}},
		{path: "cms.entries.list", run: (*apiCall).entries, args: []string{"collection"},
			description: "The entries of a collection (phones, emails, social links, the site's own lists; cms.site.describe lists them), drafts too, in the site's order, with their fields, 50 a page.",
			properties: map[string]any{
				"collection": toolStr("A collection key from cms.site.describe."), "status": toolStr("published or draft."),
				"updated_since": toolStr("A date or date-time: only the entries changed since."), "page": toolInt(""), "per_page": toolInt(""),
			}, required: []string{"collection"}},
		{path: "cms.entries.save", writes: true, versioned: true, run: (*apiCall).saveEntry, args: []string{"collection", "entry"},
			description: "Create an entry (no entry) or change one (entry = its id; only the fields sent change). status: published (default for a new one) or draft. Checked by the entry form's own rules.",
			properties: map[string]any{"collection": toolStr("A collection key."), "entry": toolInt("The entry's id; leave out to create."),
				"data": toolObj("Field values by key; translatable ones by locale."), "status": toolStr("published or draft.")},
			required: []string{"collection"}},
		{path: "cms.entries.delete", writes: true, run: (*apiCall).deleteEntry, args: []string{"collection", "entry"},
			description: "Delete an entry for good; pages and blocks that picked it stop showing it.",
			properties:  map[string]any{"collection": toolStr("A collection key."), "entry": toolInt("")},
			required:    []string{"collection", "entry"}},
		{path: "cms.layouts.get", run: (*apiCall).layout, args: []string{"layout"},
			description: "A layout (shell: header and footer around every page; others cms.site.describe lists): its own values and each area's blocks, with ids.",
			properties:  map[string]any{"layout": toolStr("A layout key from cms.site.describe.")}, required: []string{"layout"}},
		{path: "cms.layouts.update", writes: true, run: (*apiCall).updateLayout, args: []string{"layout"},
			description: "Change a layout's own values (not its areas): only the keys sent change.",
			properties:  map[string]any{"layout": toolStr("A layout key."), "values": toolObj("Field values by key; translatable ones by locale.")},
			required:    []string{"layout", "values"}},
		{path: "cms.layouts.setBlocks", writes: true, run: (*apiCall).putLayoutBlocks, args: []string{"layout", "area"},
			description: "Replace the whole block list of a layout area, as cms.pages.setBlocks does for a page: keep a block by id, add {kind, data}, place {\"shared\": id}.",
			properties: map[string]any{"layout": toolStr("A layout key."), "area": toolStr("An area from cms.site.describe."),
				"blocks": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}},
			required: []string{"layout", "area", "blocks"}},
		{path: "cms.sharedBlocks.get", run: (*apiCall).sharedOrList, args: []string{"id"},
			description: "Shared blocks (one block placed on many pages and layouts). Without id: all, with kind, name and how many places use each. With id: one with its data.",
			properties:  map[string]any{"id": toolInt("")}},
		{path: "cms.sharedBlocks.save", writes: true, versioned: true, run: (*apiCall).saveShared, args: []string{"id"},
			description: "Create a shared block (no id: kind, name, data) or change one (id: name and data, only the fields sent); every place that uses it shows the change. Place it with {\"shared\": id} in a block list.",
			properties: map[string]any{"id": toolInt("Leave out to create."),
				"kind": toolStr("A block kind, to create."), "name": toolStr("Its name in the admin."),
				"data": toolObj("Field values of the kind; translatable ones by locale.")}},
		{path: "cms.sharedBlocks.delete", writes: true, run: (*apiCall).deleteShared, args: []string{"id"},
			description: "Delete a shared block that no page or layout places.",
			properties:  map[string]any{"id": toolInt("")}, required: []string{"id"}},
		{path: "cms.media.list", run: (*apiCall).mediaIndex,
			description: "The media library, the last added first, 50 a page: id, name, url, alt, mime, width, height. Find a file already uploaded here and pass its id as a media value instead of importing it again.",
			properties:  map[string]any{"q": toolStr("Part of the name or alt text, any case."), "page": toolInt(""), "per_page": toolInt("")}},
		{path: "cms.redirects.list", run: (*apiCall).redirects,
			description: "The site's redirects, the last made first, 50 a page: from_path, to_path, status_code, locale, is_own (made by this token: only those can be changed or deleted here).",
			properties:  map[string]any{"locale": toolStr("A site locale."), "page": toolInt(""), "per_page": toolInt("")}},
		{path: "cms.redirects.save", writes: true, run: (*apiCall).saveRedirect, args: []string{"redirect"},
			description: "Create a redirect from an old path to a published page of this site in that locale (no redirect), or change one this token made (redirect = its id). Checked as the admin checks one: the old path is free and no page's path, no loop through other redirects.",
			properties: map[string]any{"redirect": toolInt("Its id; leave out to create."),
				"from_path": toolStr("The old path, e.g. /how-we-work."), "to_path": toolStr("The path of a published page, e.g. /about."),
				"locale": toolStr("The site locale both paths are in."), "status_code": map[string]any{"type": "integer", "enum": []int{301, 302}, "description": "301 (default) or 302."}},
			required: []string{"from_path", "to_path", "locale"}},
		{path: "cms.redirects.delete", writes: true, run: (*apiCall).deleteRedirect, args: []string{"redirect"},
			description: "Delete a redirect this token made.",
			properties:  map[string]any{"redirect": toolInt("")}, required: []string{"redirect"}},
		{path: "cms.media.import", writes: true, run: (*apiCall).importMedia,
			description: "Import a public file into the media library; returns its id and URL. A media value in a page or block also takes {url, alt} directly.",
			properties:  map[string]any{"url": toolStr("A public http(s) URL."), "alt": toolStr("Alt text."), "name": toolStr("A name in the library.")},
			required:    []string{"url"}},
	}
}
