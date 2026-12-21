package cms

import (
	"fmt"
	"net/http"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/web"
)

/* The admin's editor of the site files: one page whose block (cms:siteCode in
resources/js/cms/admin) posts to {admin}/site-code. It runs the MCP tools' own
functions, so an editor and an agent share the drafts, locks and checks. */

const siteCodePath = "/site-code"

func (c *CMS) siteCodePage() *admin.Page {
	return &admin.Page{
		Path: "cms/site-code", Name: "cms.site-code", Title: "Site code", TitleFn: trFn("nav.items.site_code"),
		Nav: &admin.NavEntry{Label: "Site code", LabelFn: navFn("nav.items.site_code"), Group: "Content", Icon: "code", Order: 35},
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			labels := map[string]any{}
			for _, key := range []string{
				"save", "publish", "new_file", "create", "delete", "restore", "releases", "rollback", "preview", "empty", "errors", "warnings",
				"saved", "published", "unsaved", "failed", "path_hint", "bad_path", "drafts", "deleted",
			} {
				labels[key] = tr(ctx.Ctx, "site_code."+key)
			}

			return s.Stack(muted(s, tr(ctx.Ctx, "site_code.intro")),
				admin.NewNode("cms:siteCode", map[string]any{"endpoint": c.cfg.AdminPath + siteCodePath, "labels": labels})), nil
		},
	}
}

// siteCodeCall is POST {admin}/site-code: {op, ...} answers {status, body},
// always 200, so the editor reads a refusal's errors.
func (c *CMS) siteCodeCall(r *web.Request) *web.Response {
	userID := auth.ID(r.Context())
	if userID == "" {
		return web.Abort(http.StatusUnauthorized)
	}
	if ok, err := c.IsAdmin(r.Context(), userID); err != nil {
		return web.Fail(err)
	} else if !ok {
		return web.Abort(http.StatusForbidden)
	}
	if c.cfg.Roles {
		if user := c.panel.User(r); user == nil || !(mediaGate{panel: c.panel}).can(user, AbilityDesign) {
			return web.Abort(http.StatusForbidden)
		}
	}
	input, bad := apiInput(r)
	if bad != nil {
		return bad.response()
	}
	languages, err := c.store.languages(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	ops := map[string]func(*apiCall) (apiAnswer, error){
		"list": (*apiCall).siteCodeFiles, "write": (*apiCall).siteWrite, "publish": (*apiCall).sitePublish,
		"releases": (*apiCall).siteReleases, "rollback": (*apiCall).siteRollback,
	}
	run, ok := ops[asString(input["op"])]
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	answer, err := run(&apiCall{Context: r.Context(), c: c, r: r, input: input, locales: newAPILocales(languages)})
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"status": answer.status, "body": answer.body})
}

// siteCodeFiles is cms_list_files with the sources, and the pages a new
// pages/ file may be for.
func (a *apiCall) siteCodeFiles() (apiAnswer, error) {
	answer, err := a.siteList()
	if err != nil {
		return apiAnswer{}, err
	}
	body := answer.body.(map[string]any)
	rows, err := siteDrafts(a)
	if err != nil {
		return apiAnswer{}, err
	}
	for _, item := range body["data"].([]any) {
		file := item.(map[string]any)
		file["source"] = rows[file["path"].(string)].Source
	}
	pages, err := pagesQuery().OrderBy("id").Get[PageRow](a)
	if err != nil {
		return apiAnswer{}, err
	}
	free := []any{}
	for i := range pages {
		path := fmt.Sprintf("pages/%d.tsx", pages[i].ID)
		if _, taken := rows[path]; taken {
			continue
		}
		name, _ := pageText(&pages[i], "name", Locales{Locale: a.locales.def, Fallback: a.locales.def})
		free = append(free, map[string]any{"path": path, "name": name})
	}
	body["pages"] = free

	return answer, nil
}
