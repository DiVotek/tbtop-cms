package cms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"go.laravel.com/rate"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

/* The cms API under /api/cms/v1: a token acts as its user, a CMS admin, and
reaches everything that admin sees.

	| Route                                                    | Access |
	|----------------------------------------------------------|--------|
	| GET token, locales, pages, pages/{id}, types/{type}/fields | read   |
	| GET blocks, describe, pages/{id}/check, pages/{id}/markdown | read |
	| GET not-found, redirects, settings, settings/{group}     | read   |
	| GET media, media/{id}                                    | read   |
	| POST pages, PATCH pages/{id}, DELETE pages/{id}          | write  |
	| POST pages/{id}/publish, pages/{id}/unpublish            | write  |
	| POST pages/{id}/restore (out of the trash)               | write  |
	| PUT pages/{id}/blocks, PATCH pages/{id}/blocks/{block}   | write  |
	| POST media, not-found/{id}/ignore|unignore               | write  |
	| POST redirects, PATCH|DELETE redirects/{id} (its own)    | write  |
	| PATCH settings/{group} ({values}: only the keys sent)    | write  |
	| GET collections/{key}/entries                            | read   |
	| POST collections/{key}/entries, PATCH|DELETE …/{id}      | write  |
	| POST collections/{key}/entries/{id}/restore              | write  |
	| GET layouts/{key}, shared-blocks, shared-blocks/{id}     | read   |
	| PATCH layouts/{key} ({values}), PUT layouts/{key}/areas/{area} | write |
	| POST shared-blocks, PATCH|DELETE shared-blocks/{id}      | write  |
	| GET forms/{form}/submissions (token with "submissions")  | read   |
	| DELETE submissions/{id} (token with "submissions")       | write  |

A read token calls only the GET routes (see [TokenAccess]). The token's user
must still be a CMS admin; created_by and updated_by name that user, and the
audit log marks the change via "api". Config.API.Enabled mounts the routes,
limited to Config.API.PerMinute calls a minute per user. cms:api-token issues
a token. */

// APIPrefix is the path every API route sits under.
const APIPrefix = "/api/cms/v1"

// apiAnswer is the status and JSON body to send; no body for 204.
type apiAnswer struct {
	status int
	body   any
	// etag is the page's version the answer shows, sent as ETag.
	etag string
}

func apiJSON(status int, body any) apiAnswer { return apiAnswer{status: status, body: body} }

func apiMessage(status int, message string) apiAnswer {
	return apiAnswer{status: status, body: Obj("message", message)}
}

func apiInvalid(errs *apiErrors) apiAnswer { return apiAnswer{status: 422, body: errs.body()} }

func (a apiAnswer) response() *web.Response {
	if a.status == http.StatusNoContent {
		return web.NoContent()
	}
	raw, err := marshal(a.body)
	if err != nil {
		return web.JSON(map[string]any{"message": "Server Error"}).WithStatus(500)
	}

	res := web.JSON(json.RawMessage(raw)).WithStatus(a.status)
	if a.etag != "" {
		res = res.WithHeader("ETag", a.etag)
	}

	return res
}

func (c *CMS) apiRoutes(route *routing.Router) {
	route.Prefix(APIPrefix).JSON().Group(func(route *routing.Router) {
		route.Get("/token", c.apiHandler((*apiCall).tokenInfo)).Name("tbtop-cms.api.token")
		route.Get("/locales", c.apiHandler((*apiCall).localeList)).Name("tbtop-cms.api.locales")
		route.Get("/pages", c.apiHandler((*apiCall).index)).Name("tbtop-cms.api.pages.index")
		route.Post("/pages", c.apiHandler((*apiCall).create)).Name("tbtop-cms.api.pages.store")
		route.Get("/pages/{page}", c.apiHandler((*apiCall).show)).Name("tbtop-cms.api.pages.show")
		route.Patch("/pages/{page}", c.apiHandler((*apiCall).update)).Name("tbtop-cms.api.pages.update")
		route.Delete("/pages/{page}", c.apiHandler((*apiCall).destroy)).Name("tbtop-cms.api.pages.destroy")
		route.Post("/pages/{page}/restore", c.apiHandler((*apiCall).restore)).Name("tbtop-cms.api.pages.restore")
		route.Post("/pages/{page}/publish", c.apiHandler((*apiCall).publish)).Name("tbtop-cms.api.pages.publish")
		route.Put("/pages/{page}/blocks", c.apiHandler((*apiCall).putBlocks)).Name("tbtop-cms.api.pages.blocks")
		route.Patch("/pages/{page}/blocks/{block}", c.apiHandler((*apiCall).patchBlock)).Name("tbtop-cms.api.pages.block")
		route.Post("/pages/{page}/unpublish", c.apiHandler((*apiCall).unpublish)).Name("tbtop-cms.api.pages.unpublish")
		route.Get("/media", c.apiHandler((*apiCall).mediaIndex)).Name("tbtop-cms.api.media.index")
		route.Get("/media/{media}", c.apiHandler((*apiCall).mediaShow)).Name("tbtop-cms.api.media.show")
		route.Post("/media", c.apiHandler((*apiCall).importMedia)).Name("tbtop-cms.api.media.store")
		route.Get("/blocks", c.apiHandler((*apiCall).blockKinds)).Name("tbtop-cms.api.blocks")
		route.Get("/describe", c.apiHandler((*apiCall).describe)).Name("tbtop-cms.api.describe")
		route.Get("/pages/{page}/check", c.apiHandler((*apiCall).checkPage)).Name("tbtop-cms.api.pages.check")
		route.Get("/pages/{page}/markdown", c.apiHandler((*apiCall).pageMarkdown)).Name("tbtop-cms.api.pages.markdown")
		route.Get("/types/{type}/fields", c.apiHandler((*apiCall).typeFields)).Name("tbtop-cms.api.types.fields")
		route.Get("/settings", c.apiHandler((*apiCall).settingsGroups)).Name("tbtop-cms.api.settings.index")
		route.Get("/settings/{group}", c.apiHandler((*apiCall).settings)).Name("tbtop-cms.api.settings.show")
		route.Patch("/settings/{group}", c.apiHandler((*apiCall).saveSettings)).Name("tbtop-cms.api.settings.update")
		route.Get("/collections/{collection}/entries", c.apiHandler((*apiCall).entries)).Name("tbtop-cms.api.entries.index")
		route.Post("/collections/{collection}/entries", c.apiHandler((*apiCall).createEntry)).Name("tbtop-cms.api.entries.store")
		route.Patch("/collections/{collection}/entries/{entry}", c.apiHandler((*apiCall).updateEntry)).Name("tbtop-cms.api.entries.update")
		route.Delete("/collections/{collection}/entries/{entry}", c.apiHandler((*apiCall).deleteEntry)).Name("tbtop-cms.api.entries.destroy")
		route.Post("/collections/{collection}/entries/{entry}/restore", c.apiHandler((*apiCall).restoreEntry)).Name("tbtop-cms.api.entries.restore")
		route.Get("/layouts/{layout}", c.apiHandler((*apiCall).layout)).Name("tbtop-cms.api.layouts.show")
		route.Patch("/layouts/{layout}", c.apiHandler((*apiCall).updateLayout)).Name("tbtop-cms.api.layouts.update")
		route.Put("/layouts/{layout}/areas/{area}", c.apiHandler((*apiCall).putLayoutBlocks)).Name("tbtop-cms.api.layouts.area")
		route.Get("/shared-blocks", c.apiHandler((*apiCall).sharedBlocks)).Name("tbtop-cms.api.shared-blocks.index")
		route.Post("/shared-blocks", c.apiHandler((*apiCall).createShared)).Name("tbtop-cms.api.shared-blocks.store")
		route.Get("/shared-blocks/{id}", c.apiHandler((*apiCall).sharedBlock)).Name("tbtop-cms.api.shared-blocks.show")
		route.Patch("/shared-blocks/{id}", c.apiHandler((*apiCall).updateShared)).Name("tbtop-cms.api.shared-blocks.update")
		route.Delete("/shared-blocks/{id}", c.apiHandler((*apiCall).deleteShared)).Name("tbtop-cms.api.shared-blocks.destroy")
		route.Get("/not-found", c.apiHandler((*apiCall).notFound)).Name("tbtop-cms.api.not-found.index")
		route.Post("/not-found/{hit}/ignore", c.apiHandler((*apiCall).ignore)).Name("tbtop-cms.api.not-found.ignore")
		route.Post("/not-found/{hit}/unignore", c.apiHandler((*apiCall).unignore)).Name("tbtop-cms.api.not-found.unignore")
		route.Get("/redirects", c.apiHandler((*apiCall).redirects)).Name("tbtop-cms.api.redirects.index")
		route.Post("/redirects", c.apiHandler((*apiCall).createRedirect)).Name("tbtop-cms.api.redirects.store")
		route.Patch("/redirects/{redirect}", c.apiHandler((*apiCall).saveRedirect)).Name("tbtop-cms.api.redirects.update")
		route.Delete("/redirects/{redirect}", c.apiHandler((*apiCall).deleteRedirect)).Name("tbtop-cms.api.redirects.destroy")
		route.Get("/forms/{form}/submissions", c.apiHandler((*apiCall).submissions)).Name("tbtop-cms.api.submissions.index")
		route.Delete("/submissions/{id}", c.apiHandler((*apiCall).deleteSubmission)).Name("tbtop-cms.api.submissions.destroy")
	})
}

// apiCall is one API request after its token checked out.
type apiCall struct {
	context.Context
	c       *CMS
	r       *web.Request
	token   *apiToken
	input   map[string]any
	locales apiLocales
	// params are the route parameters of an MCP call, which has no route.
	params map[string]string
	// version is the If-Match an MCP call names in its arguments.
	version string
	// host: host code calls (hostCall); it knows no drafts.
	host bool
}

// apiHandler checks the bearer, the user, the limit and the abilities, then
// runs work; every answer is JSON.
func (c *CMS) apiHandler(work func(*apiCall) (apiAnswer, error)) web.Handler {
	return func(r *web.Request) *web.Response {
		answer, err := c.apiServe(r, work)
		if err != nil {
			return web.Fail(err)
		}

		return answer.response()
	}
}

func (c *CMS) apiServe(r *web.Request, work func(*apiCall) (apiAnswer, error)) (apiAnswer, error) {
	token, err := c.apiToken(r.Context(), r.BearerToken())
	if err != nil || token == nil {
		return apiMessage(401, "Unauthenticated."), err
	}
	input, bad := apiInput(r)
	if bad != nil {
		return *bad, nil
	}
	call, refused, err := c.apiStart(r, token, input, r.Method != http.MethodGet, "api")
	if refused != nil || err != nil {
		return deref(refused), err
	}

	return work(call)
}

// apiStart opens a call of token: its user must be a CMS admin, within the
// limit, and a write needs a token that writes. via marks the audit entries.
func (c *CMS) apiStart(r *web.Request, token *apiToken, input map[string]any, writes bool, via string) (*apiCall, *apiAnswer, error) {
	ctx := r.Context()
	refuse := func(status int, message string) (*apiCall, *apiAnswer, error) {
		answer := apiMessage(status, message)

		return nil, &answer, nil
	}
	if ok, err := c.IsAdmin(ctx, token.userID); err != nil || !ok {
		if err != nil {
			return nil, nil, err
		}

		return refuse(403, "The token's user has no access to the CMS.")
	}
	if c.cfg.API.PerMinute > 0 {
		if _, err := rate.Attempt(ctx, "tbtop-cms.api:"+token.userID, rate.PerMinute(c.cfg.API.PerMinute)); err != nil {
			return nil, nil, err
		}
	}
	if writes && !token.access.writes() {
		return refuse(403, "This token is read-only.")
	}
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, nil, err
	}
	ctx = actingAs(ctx, token.userID, via)

	return &apiCall{Context: ctx, c: c, r: r, token: token, input: input, locales: newAPILocales(languages)}, nil, nil
}

// apiInput is the query and the JSON body together, as Laravel's
// $request->all(); the body wins a clash.
func apiInput(r *web.Request) (map[string]any, *apiAnswer) {
	input := map[string]any{}
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			input[key] = values[len(values)-1]
		}
	}
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return input, nil
	}
	if !strings.Contains(r.Header.Get("Content-Type"), "json") {
		if err := r.ParseForm(); err == nil {
			for key, values := range r.PostForm {
				input[key] = values[len(values)-1]
			}
		}

		return input, nil
	}
	var body map[string]any
	if err := r.JSONInto(&body); err != nil {
		bad := apiMessage(400, "The request body must be a JSON object.")

		return nil, &bad
	}
	for k, v := range body {
		input[k] = v
	}

	return input, nil
}

// pathID is the numeric route parameter name; ok false for anything else.
func (a *apiCall) pathID(name string) (int64, bool) {
	if a.params != nil {
		id, ok := asInteger(a.params[name])

		return id, ok && id > 0
	}
	id, err := a.r.PathInt(name)

	return id, err == nil && id > 0
}

// param is the route parameter name.
func (a *apiCall) param(name string) string {
	if a.params != nil {
		return a.params[name]
	}

	return a.r.PathValue(name)
}
