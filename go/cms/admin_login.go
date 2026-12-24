package cms

import (
	"fmt"
	"html"
	"net/url"
	"slices"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/web"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* The sign-in page, PHP's LoginPage: the product mark, a card headed by the
site's name, a link to the site and the footer line. */

// productBrand is the product's name, whatever Panel.Brand the host set.
const productBrand = "TableTop CMS"

type loginInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

// addLogin gives the panel the cms sign-in page, unless the host has its own
// (Panel.LoginPath, or a page at "login") or lets guests in.
func (c *CMS) addLogin(p *admin.Panel) {
	own := slices.ContainsFunc(p.Pages, func(page *admin.Page) bool { return strings.Trim(page.Path, "/") == "login" })
	if p.LoginPath != "" || p.AllowGuests || own {
		return
	}
	p.LoginPath = c.cfg.AdminPath + "/login"
	if p.Logout == nil {
		p.Logout = auth.Logout
	}
	p.Pages = append(p.Pages, c.loginPage())
}

func (c *CMS) loginPage() *admin.Page {
	return &admin.Page{
		Path: "login", Name: "cms.login", Title: "Sign in", TitleFn: trFn("login.title"),
		Layout: "center", Public: true,
		Middleware: []web.Middleware{skipLogin{c}},
		View:       c.loginView,
	}
}

func (c *CMS) loginView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	t := func(key string) string { return tr(ctx.Ctx, key) }

	form := s.FormFor[loginInput]("login",
		s.Text("email").InputMode("email").Label(t("login.fields.email")).Required().Rules("email"),
		s.Password("password").Label(t("login.fields.password")).Required(),
		s.Checkbox("remember").Label(t("login.fields.remember")),
		// A stack, not ActionsRow: its stretched child makes the button full width.
		s.Stack(s.Action("signin").Label(t("login.actions.sign_in")).Color(admin.ColorPrimary).Submit()),
	).GuardUnsaved(false).Record(loginInput{}).OnSubmit(c.login)

	// Fixed width: the center layout shrink-wraps, so a percentage one would
	// widen with a long validation message.
	card := s.Section(s.Stack(
		s.Stack(
			heading(s, orString(c.defaultSiteName(ctx, settings), productBrand)),
			muted(s, t("login.subtitle")),
		).Class("text-center gap-1"),
		form,
	).Class("gap-6")).Variant("card").Class("w-96 max-w-full mx-auto shadow-md")

	// The box is taller than the link so the pinned footer never covers it.
	siteLink := fmt.Sprintf(`<div class="h-16"><a href="/" class="block text-center text-sm text-muted-foreground hover:text-foreground">&larr; %s</a></div>`,
		html.EscapeString(t("login.links.site")))

	return s.Stack(
		s.DisplayHtml(loginLogo).Trusted(),
		card,
		s.DisplayHtml(siteLink).Trusted(),
		s.Stack(muted(s, fmt.Sprintf("%s © %d", productBrand, time.Now().Year()))).
			Class("fixed bottom-0 inset-x-0 py-4 text-center bg-background"),
	).Class("gap-6"), nil
}

func (c *CMS) login(ctx *admin.ActionCtx, in loginInput) (admin.Outcome, error) {
	if err := SignIn(ctx.Request, in.Email, in.Password, in.Remember); err != nil {
		return nil, err
	}
	// Pulled, so a stale target never outlives this sign-in.
	intended, _ := ctx.Request.Session().Pull[string]("url.intended")

	return admin.Redirect(c.afterLogin(intended)), nil
}

// afterLogin is the page the guest was sent away from when it is one of the
// admin's, else the admin's home.
func (c *CMS) afterLogin(intended string) string {
	u, err := url.Parse(intended)
	if err != nil || (u.Path != c.cfg.AdminPath && !strings.HasPrefix(u.Path, c.cfg.AdminPath+"/")) {
		return c.cfg.AdminPath
	}

	return u.RequestURI()
}

// skipLogin sends a signed-in cms admin on to the admin.
type skipLogin struct{ c *CMS }

func (m skipLogin) Handle(r *web.Request, next web.Next) *web.Response {
	if !auth.Check(r) {
		return next(r)
	}
	allowed, err := m.c.IsAdmin(r.Context(), auth.ID(r.Context()))
	if err != nil {
		return web.Fail(err)
	}
	if allowed {
		return web.Redirect(m.c.cfg.AdminPath)
	}

	return next(r)
}

// loginLogo is the product mark: tbtop.dev's tiles over the product name,
// which follows the theme (currentColor).
const loginLogo = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 212 68" class="mx-auto h-16 w-auto text-foreground" role="img" aria-label="TableTop CMS" font-family="ui-sans-serif, system-ui, sans-serif"><defs><linearGradient id="tt0" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#8b5cf6"/><stop offset="1" stop-color="#6d28d9"/></linearGradient><linearGradient id="tt1" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#f472b6"/><stop offset="1" stop-color="#db2777"/></linearGradient><linearGradient id="tt2" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#f5b83d"/><stop offset="1" stop-color="#d97706"/></linearGradient><linearGradient id="tt3" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#a3e635"/><stop offset="1" stop-color="#65a30d"/></linearGradient><linearGradient id="tt4" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#22d3ee"/><stop offset="1" stop-color="#0891b2"/></linearGradient><linearGradient id="ttgloss" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#fff" stop-opacity=".42"/><stop offset=".4" stop-color="#fff" stop-opacity="0"/></linearGradient></defs><g><rect x="0" y="0" width="36" height="36" rx="8" fill="url(#tt0)"/><rect x="0" y="0" width="36" height="36" rx="8" fill="url(#ttgloss)"/><text x="18" y="26" text-anchor="middle" font-size="28" font-weight="800" fill="#0a0a12">t</text><rect x="44" y="0" width="36" height="36" rx="8" fill="url(#tt1)"/><rect x="44" y="0" width="36" height="36" rx="8" fill="url(#ttgloss)"/><text x="62" y="26" text-anchor="middle" font-size="28" font-weight="800" fill="#0a0a12">b</text><rect x="88" y="0" width="36" height="36" rx="8" fill="url(#tt2)"/><rect x="88" y="0" width="36" height="36" rx="8" fill="url(#ttgloss)"/><text x="106" y="26" text-anchor="middle" font-size="28" font-weight="800" fill="#0a0a12">t</text><rect x="132" y="0" width="36" height="36" rx="8" fill="url(#tt3)"/><rect x="132" y="0" width="36" height="36" rx="8" fill="url(#ttgloss)"/><text x="150" y="26" text-anchor="middle" font-size="28" font-weight="800" fill="#0a0a12">o</text><rect x="176" y="0" width="36" height="36" rx="8" fill="url(#tt4)"/><rect x="176" y="0" width="36" height="36" rx="8" fill="url(#ttgloss)"/><text x="194" y="26" text-anchor="middle" font-size="28" font-weight="800" fill="#0a0a12">p</text></g><text x="0" y="64" textLength="212" lengthAdjust="spacing" font-size="24" font-weight="700" fill="currentColor">TableTop CMS</text></svg>`
