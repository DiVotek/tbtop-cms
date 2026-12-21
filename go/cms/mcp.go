package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/mcp"
	"go.laravel.com/web"
)

/* The site owner's own agent (Claude Desktop and the like) over MCP. The
agent signs in with a cms API token (cms:api-token) and acts as its user. It
gets the cms's tools, which run the API's own handlers: a whole page with its
blocks in one call, describe, check and markdown, settings and collections.
The panel's generic tools (search, query, execute) are left out unless
Config.API.PanelTools. A --read token sees only the tools that read. */

// mcpInstructions tell the agent how the cms tools fit together.
const mcpInstructions = "This is a website's CMS. Start with cms_describe: page types and their fields, " +
	"block kinds, locales, layouts, settings groups and collections. Settings (site, seo, identity: who runs the site, " +
	"its address and opening hours, ...): cms_get_settings, cms_set_settings. " +
	"Collections: cms_list_entries, cms_save_entry, cms_delete_entry. " +
	"Layouts (header, footer): cms_get_layout, cms_update_layout, cms_set_layout_blocks. " +
	"Shared blocks: cms_get_shared_blocks, cms_save_shared_block, cms_delete_shared_block. " +
	"Redirects: cms_list_redirects, cms_save_redirect, cms_delete_redirect. Pages: cms_list_pages, cms_get_page, " +
	"cms_create_page, cms_update_page, cms_set_blocks (the whole block list), cms_publish_page. " +
	"Pass the lock_version you read to every write. Translatable values are objects by locale. " +
	"A write answers with id, status, lock_version, url and block ids; add return: \"page\" for the whole page. " +
	"A media value takes an id or {url, alt}."

// siteFilesInstructions go first with Config.SiteCode: the rest speaks of
// blocks, which an agent would otherwise add to a page made of code.
const siteFilesInstructions = "How this site looks (its pages, header, footer, components, styles) is TSX files, " +
	"not blocks: cms_list_files, cms_read_files, cms_write_files (drafts, with preview links), cms_publish_files, " +
	"cms_rollback_files. Their rules are in cms_describe under site_files. Blocks and layouts serve only a page " +
	"without code. A page's address, status and SEO are its row: cms_update_page. "

// MCP is the panel's MCP config for the site owner's agent: base with the
// token sign-in, the read-only rule and the cms tools added. user loads the
// host user a token names (the value Panel.User gives); base carries the
// rest (WithUser, FetchRemote, AllowedOrigins, more Tools). Serve it beside
// the panel:
//
//	mcp.New(panel, site.MCP(models.UserByID, mcp.Config{WithUser: withUser}))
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
		if c.cfg.SiteCode.Enabled {
			cfg.Instructions = siteFilesInstructions + mcpInstructions
		}
	}
	cfg.Tools = c.mcpTools()
	if c.cfg.API.CodeMode {
		cfg.Tools = append(cfg.Tools, c.codeTool())
	}
	cfg.Tools = append(cfg.Tools, base.Tools...)

	return cfg
}

// mcpTool is a cms tool: a pages API handler run with the tool's arguments.
type mcpTool struct {
	name, description string
	writes            bool
	// page: the tool names a page by "id"; versioned: it takes "lock_version".
	page, versioned bool
	// args are arguments that are route parameters of the same name.
	args       []string
	properties map[string]any
	required   []string
	run        func(*apiCall) (apiAnswer, error)
}

func (c *CMS) mcpTools() []mcp.Tool {
	var out []mcp.Tool
	tools := cmsTools()
	if c.cfg.SiteCode.Enabled {
		tools = append(tools, siteFileTools()...)
	}
	for _, t := range tools {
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
		out = append(out, mcp.Tool{
			Name: t.name, Description: t.description, InputSchema: schema, ReadOnly: !t.writes,
			Call: func(r *web.Request, args map[string]any) (any, error) { return c.runTool(r, t, args) },
		})
	}

	return out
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

// briefIndex is the pages list for an agent: what tells one page from another.
// The whole rows, mostly empty SEO texts in every locale, take most of its
// context on a site of some fifty pages.
func (a *apiCall) briefIndex() (apiAnswer, error) {
	answer, err := a.index()
	body, ok := answer.body.(*Object)
	if err != nil || !ok || answer.status >= 400 || a.input["details"] == true {
		return answer, err
	}
	list, _ := body.Get("data")
	rows := []any{}
	for _, item := range anyList(list) {
		page, ok := item.(*Object)
		if !ok {
			continue
		}
		row := &Object{}
		for _, key := range []string{"id", "parent_id", "type", "subtype", "status", "url", "lock_version"} {
			v, _ := page.Get(key)
			row.Set(key, v)
			if key == "status" {
				row.Set("name", pageRowName(page, a.locales.def))
			}
		}
		rows = append(rows, row)
	}
	body.Set("data", rows)

	return answer, nil
}

// pageRowName is the name of an API page in locale.
func pageRowName(page *Object, locale string) any {
	texts, _ := page.Get("translations")
	if byLocale, ok := texts.(*Object); ok {
		of, _ := byLocale.Get(locale)
		if o, ok := of.(*Object); ok {
			name, _ := o.Get("name")

			return name
		}
	}

	return nil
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
	"fields":       toolObj("The page type's own fields, as cms_describe lists them under fields.*."),
	"image":        map[string]any{"description": "A media id, or {url, alt} to import the file."},
	"og_image":     map[string]any{"description": "A media id, or {url, alt} to import the file."},
	"external_id":  toolStr("Your own id for the page (e.g. from the system you import from): a create with an id a page holds returns that page."),
	"schema":       toolObj(`The page's JSON-LD type and its facts: {"type": one of the page type's schema_types from cms_describe, "fields": that type's fields}.`),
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
		{name: "cms_describe", run: (*apiCall).describe,
			description: "Start here. What the site is made of: locales, page fields, page types and subtypes (their fields, which children they take), block kinds, page counts. Pass blocks to get the fields of those block kinds.",
			properties: map[string]any{"blocks": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
				"description": `Block kinds whose fields to include, or ["all"].`}}},
		{name: "cms_list_pages", run: (*apiCall).briefIndex,
			description: "List pages, 50 a page, in tree order: id, parent_id, type, status, name, url, lock_version; the rest with details, or cms_get_page for one. Filters: parent_id, type, status (draft|published), q (name or heading), updated_since (date), external_id.",
			properties: map[string]any{
				"parent_id": toolInt(""), "type": toolStr("A page type key."), "status": toolStr("draft or published."),
				"q": toolStr("Text in the name or heading."), "updated_since": toolStr("A date or date-time."), "external_id": toolStr("Your own id."),
				"page": toolInt(""), "per_page": toolInt(""),
				"details": map[string]any{"type": "boolean", "description": "Every text, SEO value and field of each page: long."},
			}},
		{name: "cms_get_page", page: true, run: (*apiCall).show,
			description: "One page: its texts by locale, fields, blocks (in order, with data), URLs, preview_url for a draft and lock_version."},
		{name: "cms_check_page", page: true, run: (*apiCall).checkPage,
			description: "What is wrong with a page: missing names, addresses or SEO texts in the shown locales, blocks without required values or of a kind the site lacks. Run it after a change and before publishing."},
		{name: "cms_page_markdown", page: true, run: (*apiCall).pageMarkdown,
			description: "The page as markdown, the way an agent or a search engine reads it, a draft too. Read it back after a change.",
			properties:  map[string]any{"locale": toolStr("A site locale; default the default one.")}},
		{name: "cms_create_page", writes: true, run: (*apiCall).create,
			description: "Create a draft page of a type (default article) under parent_id where the tree allows it. Then set its blocks with cms_set_blocks and publish with cms_publish_page.",
			properties: withBody(map[string]any{
				"type":      toolStr("A page type key from cms_describe, or a subtype's key (then the page is its base type with that subtype)."),
				"subtype":   toolStr("A subtype of type from cms_describe; its fields go under fields beside the type's."),
				"parent_id": toolInt(""),
			}), required: []string{"translations"}},
		{name: "cms_update_page", writes: true, page: true, versioned: true, run: (*apiCall).update,
			description: "Change a page's texts, fields, images, external_id, subtype, parent or indexing: only the keys sent are written. On a published page the change goes live. A new parent_id moves the page and its subtree (their URLs follow), where the tree allows it.",
			properties: withBody(map[string]any{
				"subtype":      map[string]any{"type": []string{"string", "null"}, "description": "A subtype of the page's type from cms_describe; null for none."},
				"parent_id":    map[string]any{"type": []string{"integer", "null"}, "description": "The new parent page; null for the top level."},
				"is_indexable": map[string]any{"type": "boolean", "description": "false keeps the page out of search engines (noindex) and the sitemap."},
			})},
		{name: "cms_trash_page", writes: true, page: true, versioned: true, run: (*apiCall).destroy,
			description: "Move a draft page to the trash (unpublish a published one first). It keeps its slugs and comes back with cms_restore_page. Not for system pages or pages with children."},
		{name: "cms_restore_page", writes: true, page: true, run: (*apiCall).restore,
			description: "Bring a page back from the trash, as a draft, under its parent (refused while the parent is in the trash)."},
		{name: "cms_set_blocks", writes: true, page: true, versioned: true, run: (*apiCall).putBlocks,
			description: `Replace a page's whole block list, in order. Keep a block by its id (data is laid over its values), add one with {kind, data}, leave one out to remove it. {"shared": id} places a shared block (its kind comes from the shared block). Block kinds and fields: cms_describe.`,
			properties: map[string]any{"blocks": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{
				"id": toolStr("A block the page holds."), "kind": toolStr("A block kind, for a new block."),
				"active": map[string]any{"type": "boolean"}, "data": toolObj("Field values; translatable ones by locale."),
				"shared": toolInt("A shared block from cms_get_shared_blocks; a new item needs no kind with it."),
			}}}}, required: []string{"blocks"}},
		{name: "cms_publish_page", writes: true, page: true, versioned: true, run: (*apiCall).publish,
			description: "Publish a draft now, or at published_at. Refused while a shown locale has no name.",
			properties:  map[string]any{"published_at": toolStr("A date or date-time; default now.")}},
		{name: "cms_unpublish_page", writes: true, page: true, versioned: true, run: (*apiCall).unpublish,
			description: "Take a published page back to draft."},
		{name: "cms_list_submissions", run: (*apiCall).submissions, args: []string{"form"},
			description: "A form's submissions (what visitors sent through it), newest first, 50 a page. Personal data: only a token issued with --submissions reads them.",
			properties: map[string]any{
				"form":        toolStr("The form block's kind, as cms_describe lists it under blocks."),
				"lead_status": map[string]any{"type": "string", "enum": []string{"new", "read", "processed", "discarded"}},
				"page":        toolInt(""), "per_page": toolInt(""),
			}, required: []string{"form"}},
		{name: "cms_delete_submission", writes: true, run: (*apiCall).deleteSubmission, args: []string{"id"},
			description: "Delete one form submission for good (the audit log keeps that it was deleted). Only a token issued with --submissions.",
			properties:  map[string]any{"id": toolInt("The submission id from cms_list_submissions.")},
			required:    []string{"id"}},
		{name: "cms_get_settings", run: (*apiCall).settingsGroupOrList, args: []string{"group"},
			description: "Site settings (site name and logo, SEO, notifications, the site's own groups). Without group: the groups. With group: its fields and current values; a secret shows only whether it is set.",
			properties:  map[string]any{"group": toolStr("A group key from the list.")}},
		{name: "cms_set_settings", writes: true, run: (*apiCall).saveSettings, args: []string{"group"},
			description: "Change settings of one group: only the keys sent change, checked by the settings page's own rules. A media value takes an id or {url, alt}; null or \"\" clears a secret.",
			properties: map[string]any{"group": toolStr("A group key from cms_get_settings."),
				"values": toolObj("Field values by key, as cms_get_settings lists them; translatable ones by locale.")},
			required: []string{"group", "values"}},
		{name: "cms_list_entries", run: (*apiCall).entries, args: []string{"collection"},
			description: "The entries of a collection (phones, emails, social links, the site's own lists; cms_describe lists them), drafts too, in the site's order, with their fields.",
			properties:  map[string]any{"collection": toolStr("A collection key from cms_describe.")}, required: []string{"collection"}},
		{name: "cms_save_entry", writes: true, versioned: true, run: (*apiCall).saveEntry, args: []string{"collection", "entry"},
			description: "Create an entry (no entry) or change one (entry = its id; only the fields sent change). status: published (default for a new one) or draft. Checked by the entry form's own rules.",
			properties: map[string]any{"collection": toolStr("A collection key."), "entry": toolInt("The entry's id; leave out to create."),
				"data": toolObj("Field values by key; translatable ones by locale."), "status": toolStr("published or draft.")},
			required: []string{"collection"}},
		{name: "cms_delete_entry", writes: true, run: (*apiCall).deleteEntry, args: []string{"collection", "entry"},
			description: "Delete an entry for good; pages and blocks that picked it stop showing it.",
			properties:  map[string]any{"collection": toolStr("A collection key."), "entry": toolInt("")},
			required:    []string{"collection", "entry"}},
		{name: "cms_get_layout", run: (*apiCall).layout, args: []string{"layout"},
			description: "A layout (shell: header and footer around every page; others cms_describe lists): its own values and each area's blocks, with ids.",
			properties:  map[string]any{"layout": toolStr("A layout key from cms_describe.")}, required: []string{"layout"}},
		{name: "cms_update_layout", writes: true, run: (*apiCall).updateLayout, args: []string{"layout"},
			description: "Change a layout's own values (not its areas): only the keys sent change.",
			properties:  map[string]any{"layout": toolStr("A layout key."), "values": toolObj("Field values by key; translatable ones by locale.")},
			required:    []string{"layout", "values"}},
		{name: "cms_set_layout_blocks", writes: true, run: (*apiCall).putLayoutBlocks, args: []string{"layout", "area"},
			description: "Replace the whole block list of a layout area, as cms_set_blocks does for a page: keep a block by id, add {kind, data}, place {\"shared\": id}.",
			properties: map[string]any{"layout": toolStr("A layout key."), "area": toolStr("An area from cms_describe."),
				"blocks": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}},
			required: []string{"layout", "area", "blocks"}},
		{name: "cms_get_shared_blocks", run: (*apiCall).sharedOrList, args: []string{"id"},
			description: "Shared blocks (one block placed on many pages and layouts). Without id: all, with kind, name and how many places use each. With id: one with its data.",
			properties:  map[string]any{"id": toolInt("")}},
		{name: "cms_save_shared_block", writes: true, versioned: true, run: (*apiCall).saveShared, args: []string{"id"},
			description: "Create a shared block (no id: kind, name, data) or change one (id: name and data, only the fields sent); every place that uses it shows the change. Place it with {\"shared\": id} in a block list.",
			properties: map[string]any{"id": toolInt("Leave out to create."),
				"kind": toolStr("A block kind, to create."), "name": toolStr("Its name in the admin."),
				"data": toolObj("Field values of the kind; translatable ones by locale.")}},
		{name: "cms_delete_shared_block", writes: true, run: (*apiCall).deleteShared, args: []string{"id"},
			description: "Delete a shared block that no page or layout places.",
			properties:  map[string]any{"id": toolInt("")}, required: []string{"id"}},
		{name: "cms_list_redirects", run: (*apiCall).redirects,
			description: "The site's redirects, the last made first, 50 a page: from_path, to_path, status_code, locale, is_own (made by this token: only those can be changed or deleted here).",
			properties:  map[string]any{"locale": toolStr("A site locale."), "page": toolInt(""), "per_page": toolInt("")}},
		{name: "cms_save_redirect", writes: true, run: (*apiCall).saveRedirect, args: []string{"redirect"},
			description: "Create a redirect from an old path to a published page of this site in that locale (no redirect), or change one this token made (redirect = its id). Checked as the admin checks one: the old path is free and no page's path, no loop through other redirects.",
			properties: map[string]any{"redirect": toolInt("Its id; leave out to create."),
				"from_path": toolStr("The old path, e.g. /how-we-work."), "to_path": toolStr("The path of a published page, e.g. /about."),
				"locale": toolStr("The site locale both paths are in."), "status_code": map[string]any{"type": "integer", "enum": []int{301, 302}, "description": "301 (default) or 302."}},
			required: []string{"from_path", "to_path", "locale"}},
		{name: "cms_delete_redirect", writes: true, run: (*apiCall).deleteRedirect, args: []string{"redirect"},
			description: "Delete a redirect this token made.",
			properties:  map[string]any{"redirect": toolInt("")}, required: []string{"redirect"}},
		{name: "cms_import_media", writes: true, run: (*apiCall).importMedia,
			description: "Import a public file into the media library; returns its id and URL. A media value in a page or block also takes {url, alt} directly.",
			properties:  map[string]any{"url": toolStr("A public http(s) URL."), "alt": toolStr("Alt text."), "name": toolStr("A name in the library.")},
			required:    []string{"url"}},
	}
}
