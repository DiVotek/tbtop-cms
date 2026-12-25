package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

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
	"describe(\"cms.pages\") a line per operation, and describe([\"cms.pages.get\", \"cms.pages.updateBlock\"]) those operations with their argument and answer types. " +
	"describe() lists every namespace, the cms's and those the site adds; read an operation's describe before calling it. " +
	"Lists take where, sort, fields, limit and offset and answer {items, more}. " +
	"Pass the lock_version you read to every write. Translatable values are objects by locale. " +
	"A page write answers with id, status, lock_version, url and block ids; add return: \"page\" for the whole page. " +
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
	c.mcpUser = user
	cfg := base
	cfg.Authenticate = func(r *web.Request) any {
		session, err := c.apiSession(r)
		if err != nil || session == nil {
			return nil
		}

		return user(r.Context(), session.userID)
	}
	cfg.ReadOnly = func(r *web.Request, _ any) bool {
		session, err := c.apiSession(r)

		return err != nil || session == nil || !session.access.writes()
	}
	cfg.WithUser = func(ctx context.Context, user any) context.Context {
		// What the agent writes is logged as the token's user, via mcp.
		if slot, _ := ctx.Value(apiSessionKey{}).(*sessionSlot); slot != nil && slot.session != nil {
			ctx = actingAs(ctx, slot.session.userID, "mcp")
		}
		if base.WithUser != nil {
			ctx = base.WithUser(ctx, user)
		}

		return ctx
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
	session, err := c.apiSession(call.Request)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, &admin.HTTPError{Status: http.StatusUnauthorized, Message: "Unauthenticated."}
	}
	if !session.admin {
		return nil, &admin.HTTPError{Status: http.StatusForbidden, Message: "The token's user has no access to the CMS."}
	}

	return next(call)
}

// opsAPI is the HTTP API of apiOps, signed in by the cms's API tokens: a
// --read token reads only.
func (c *CMS) opsAPI() *mcp.API {
	return mcp.NewAPI(mcp.APIConfig{
		Authenticate: func(r *web.Request) any {
			session, err := c.apiSession(r)
			if err != nil || session == nil {
				return nil
			}

			return session
		},
		WithUser: func(ctx context.Context, session any) context.Context {
			return actingAs(ctx, session.(*apiSession).userID, "api")
		},
		ReadOnly: func(_ *web.Request, session any) bool { return !session.(*apiSession).access.writes() },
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
	// whole: the write may answer the whole page (return: "page").
	whole bool
	// params are the arguments that name what the call acts on, by the
	// route parameter each goes to (an entry's "id" is the route's entry).
	params     map[string]string
	properties map[string]any
	required   []string
	run        func(*apiCall) (apiAnswer, error)
	// answer is the key of the handler's body the operation answers with
	// ("data": the list alone), "" the whole body.
	answer string
	// returns names the answer's type for describe.
	returns func(*mcp.Op)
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
		if t.page && t.writes {
			t.whole = true
		}
		if c.cfg.Drafts {
			t.drafts(properties)
		}
		if t.whole {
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
		op := add(mcp.Op{
			Path: t.path, Description: t.description, Input: schema,
			Call: func(r *web.Request, args map[string]any) (any, error) { return c.runTool(r, t, args) },
		})
		if t.returns != nil {
			t.returns(op)
		}
	}
	c.listOps(o)
}

// drafts adds to a page operation what it takes on a site that keeps drafts.
func (t mcpTool) drafts(properties map[string]any) {
	switch t.path {
	case "cms.pages.get", "cms.pages.check", "cms.pages.markdown":
		properties["live"] = map[string]any{"type": "boolean",
			"description": "true: the page as the site shows it, without its edits not published yet."}
	case "cms.pages.publish":
		properties["publish_at"] = map[string]any{"type": []string{"string", "null"},
			"description": "A date or date-time to come: the page's edits go live by themselves then, the site keeps its version until that; null takes the date away. For a page not published yet use published_at."}
		properties["overwrite"] = map[string]any{"type": "boolean",
			"description": "true: publish the edits over a change made on the page itself after they were saved; without it such a publish is refused."}
	case "cms.pages.update", "cms.pages.setBlocks", "cms.pages.updateBlock":
		properties["publish"] = map[string]any{"type": "boolean",
			"description": "On a published page the write waits in its draft until cms.pages.publish; true puts it, and the rest of the draft, on the site at once."}
	}
}

// runTool opens an API call of the request's token and runs t on args.
func (c *CMS) runTool(r *web.Request, t mcpTool, args map[string]any) (any, error) {
	input := map[string]any{}
	params := map[string]string{}
	version, whole := "", false
	for k, v := range args {
		switch {
		case t.whole && k == "return":
			whole = v == "page"
		case t.page && k == "id":
			params["page"], _ = PHPString(v)
		case t.params[k] != "":
			params[t.params[k]], _ = PHPString(v)
		case t.versioned && k == "lock_version":
			if v != nil {
				version, _ = PHPString(v)
			}
		default:
			input[k] = v
		}
	}
	call, err := c.opCall(r, t.writes, input)
	if err != nil {
		return nil, err
	}
	call.params, call.version = params, version
	answer, err := t.run(call)
	if err != nil {
		return nil, err
	}
	if page, ok := answer.body.(*Object); ok && t.writes && !whole && answer.status < 400 {
		answer.body = compactPage(page)
	}
	if body, ok := answer.body.(*Object); ok && t.answer != "" && answer.status < 400 {
		answer.body, _ = body.Get(t.answer)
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
	for _, key := range []string{"id", "type", "subtype", "title", "status", "display_state", "lock_version", "url", "preview_url", "draft", "publish_at", "changes"} {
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
