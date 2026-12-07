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
	| GET blocks                                               | read   |
	| GET not-found, redirects                                 | read   |
	| POST pages, PATCH pages/{id}, DELETE pages/{id}          | write  |
	| POST pages/{id}/publish, pages/{id}/unpublish            | write  |
	| PUT pages/{id}/blocks                                    | write  |
	| POST media, not-found/{id}/ignore|unignore               | write  |
	| POST redirects, DELETE redirects/{id} (its own)          | write  |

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
		route.Post("/pages/{page}/publish", c.apiHandler((*apiCall).publish)).Name("tbtop-cms.api.pages.publish")
		route.Put("/pages/{page}/blocks", c.apiHandler((*apiCall).putBlocks)).Name("tbtop-cms.api.pages.blocks")
		route.Post("/pages/{page}/unpublish", c.apiHandler((*apiCall).unpublish)).Name("tbtop-cms.api.pages.unpublish")
		route.Post("/media", c.apiHandler((*apiCall).importMedia)).Name("tbtop-cms.api.media.store")
		route.Get("/blocks", c.apiHandler((*apiCall).blockKinds)).Name("tbtop-cms.api.blocks")
		route.Get("/types/{type}/fields", c.apiHandler((*apiCall).typeFields)).Name("tbtop-cms.api.types.fields")
		route.Get("/not-found", c.apiHandler((*apiCall).notFound)).Name("tbtop-cms.api.not-found.index")
		route.Post("/not-found/{hit}/ignore", c.apiHandler((*apiCall).ignore)).Name("tbtop-cms.api.not-found.ignore")
		route.Post("/not-found/{hit}/unignore", c.apiHandler((*apiCall).unignore)).Name("tbtop-cms.api.not-found.unignore")
		route.Get("/redirects", c.apiHandler((*apiCall).redirects)).Name("tbtop-cms.api.redirects.index")
		route.Post("/redirects", c.apiHandler((*apiCall).createRedirect)).Name("tbtop-cms.api.redirects.store")
		route.Delete("/redirects/{redirect}", c.apiHandler((*apiCall).deleteRedirect)).Name("tbtop-cms.api.redirects.destroy")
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
	ctx := r.Context()
	token, err := c.apiToken(ctx, r.BearerToken())
	if err != nil || token == nil {
		return apiMessage(401, "Unauthenticated."), err
	}
	if ok, err := c.IsAdmin(ctx, token.userID); err != nil || !ok {
		return apiMessage(403, "The token's user has no access to the CMS."), err
	}
	if c.cfg.API.PerMinute > 0 {
		if _, err := rate.Attempt(ctx, "tbtop-cms.api:"+token.userID, rate.PerMinute(c.cfg.API.PerMinute)); err != nil {
			return apiAnswer{}, err
		}
	}
	if r.Method != http.MethodGet && !token.access.writes() {
		return apiMessage(403, "This token is read-only."), nil
	}
	languages, err := c.store.languages(ctx)
	if err != nil {
		return apiAnswer{}, err
	}
	input, bad := apiInput(r)
	if bad != nil {
		return *bad, nil
	}
	ctx = actingAs(ctx, token.userID, "api")
	call := &apiCall{Context: ctx, c: c, r: r, token: token, input: input, locales: newAPILocales(languages)}

	return work(call)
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
	id, err := a.r.PathInt(name)

	return id, err == nil && id > 0
}
