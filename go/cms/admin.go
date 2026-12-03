package cms

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

// ExtendPanel makes the cms an admin.Package: list it on the host's panel and
// admin.New adds the cms admin to it: pages and their editor, redirects,
// layouts, shared blocks, site and SEO settings and a page per settings group,
// the cms field kinds (Panel.Fields), the safe_href rule and the cms gate
// (Panel.Gates: a signed-in user without cms access gets 403):
//
//	site := cms.New(cms.Config{...})
//	panel := &admin.Panel{Prefix: "/admin", User: ..., Packages: []admin.Package{site}}
//	Packages: []laravel.Package{site, admin.New(panel)}
//
// The pages' route names start with "cms." (admin.cms.pages.edit), their
// paths with "cms/". The panel's prefix becomes Config.AdminPath.
func (c *CMS) ExtendPanel(p *admin.Panel) error {
	if p.Prefix != "" {
		c.cfg.AdminPath = "/" + strings.Trim(p.Prefix, "/")
	}
	// The dashboard is the panel's home unless the host has one.
	home := ""
	for _, page := range p.Pages {
		if strings.Trim(page.Path, "/") == "" {
			home = "dashboard"
		}
	}
	c.uiLocales = p.Locales
	if len(c.uiLocales) == 0 {
		c.uiLocales = []string{"en"}
	}
	p.Pages = append(p.Pages,
		c.dashboardPage(home), c.profilePage(),
		c.pagesIndexPage(), c.pageEditPage(),
		c.redirectsPage(), c.notFoundPage(),
		c.collectionsPage(), c.collectionEntryPage(),
		c.layoutsPage(), c.layoutEditPage(), c.layoutAreaPage(),
		c.sharedBlocksPage(), c.sharedBlockEditPage(),
		c.submissionsPage(), c.submissionPage(),
		c.siteSettingsPage(), c.seoSettingsPage(), c.notificationSettingsPage(),
	)
	for i, g := range c.groups {
		p.Pages = append(p.Pages, c.settingsGroupPage(g, i))
	}
	c.addNavGroups(p)
	if p.Notifications == nil {
		p.Notifications = &admin.Notifications{Store: BellStore{}}
	}
	p.Chrome = c.chrome(p.Chrome)
	p.Middleware = append(p.Middleware, adminSession{c: c, locales: c.uiLocales})
	p.Gates = append(p.Gates, c.gate)
	if !slices.ContainsFunc(p.UserMenuItems, func(l admin.NavLink) bool { return strings.TrimRight(l.URL, "/") == c.cfg.AdminPath+"/profile" }) {
		p.UserMenuItems = append([]admin.NavLink{c.profileMenuItem()}, p.UserMenuItems...)
	}
	if p.Fields == nil {
		p.Fields = map[string]func(string) admin.Field{}
	}
	for kind, t := range c.fieldTypes {
		if _, taken := p.Fields[kind]; !taken {
			p.Fields[kind] = func(name string) admin.Field { return t.field(admin.NewS(nil), name) }
		}
	}
	if _, taken := p.Fields[BlocksKind]; !taken {
		p.Fields[BlocksKind] = Blocks
	}
	if p.HostRules == nil {
		p.HostRules = map[string]admin.HostRule{}
	}
	p.HostRules[collectionValueRule] = admin.HostRule{Message: "This selection is not valid.", Check: c.collectionValueCheck}
	p.HostRules[pageRefRule] = admin.HostRule{Message: "This page cannot be referenced here.", Check: c.pageRefCheck}
	p.HostRules[linkShapeRule] = admin.HostRule{Message: "This link is not valid.", Check: c.linkShapeCheck}
	p.HostRules[currentPasswordRule] = admin.HostRule{Message: "The password is incorrect.", Check: c.checkCurrentPassword}
	p.HostRules[SafeHrefRule] = admin.HostRule{
		Message: "The :attribute must be a relative link or an http, https, mailto or tel URL.",
		Check: func(_ *admin.Ctx, value any, _ []string, _ string) (bool, string, error) {
			s, ok := value.(string)

			return !ok || SafeHref(s), "", nil
		},
	}

	return nil
}

// navGroups are the sidebar groups the cms pages sit in.
var navGroups = []admin.NavGroup{
	{Key: "Content", LabelFn: navLabel("Content", "nav.groups.content"), Icon: "file-text"},
	{Key: "Design", LabelFn: navLabel("Design", "nav.groups.design"), Icon: "palette"},
	{Key: "Settings", LabelFn: navLabel("Settings", "nav.groups.settings"), Icon: "settings"},
}

// addNavGroups declares the cms nav groups the host has not declared itself.
func (c *CMS) addNavGroups(p *admin.Panel) {
	for _, g := range navGroups {
		declared := false
		for _, own := range p.NavigationGroups {
			declared = declared || own.Key == g.Key
		}
		if !declared {
			p.NavigationGroups = append(p.NavigationGroups, g)
		}
	}
}

// navLabel is the label in the panel's locale when the cms has it, else fallback.
func navLabel(fallback, key string) func(*admin.Ctx) string {
	return func(ctx *admin.Ctx) string {
		if locale := lang.Bundled(ctx.Locale); lang.Has(locale, key) {
			return lang.T(locale, key)
		}

		return fallback
	}
}

// ui is the panel's locale as a bundled one.
func ui(ctx *admin.Ctx) string { return lang.Bundled(ctx.Locale) }

// tr is the cms UI string key in the panel's locale.
func tr(ctx *admin.Ctx, key string, pairs ...string) string {
	if len(pairs) > 0 {
		return lang.With(ui(ctx), key, pairs...)
	}

	return lang.T(ui(ctx), key)
}

// choice is a pluralized UI string with :count filled.
func choice(ctx *admin.Ctx, key string, count int) string {
	return lang.Choice(ui(ctx), key, int64(count), "count", strconv.Itoa(count))
}

// trFn is a page title or nav label in the panel's locale.
func trFn(key string) func(*admin.PageCtx) string {
	return func(ctx *admin.PageCtx) string { return tr(ctx.Ctx, key) }
}

func navFn(key string) func(*admin.Ctx) string {
	return func(ctx *admin.Ctx) string { return tr(ctx, key) }
}

func notFoundError(message string) error {
	return &admin.HTTPError{Status: http.StatusNotFound, Message: message}
}

// idParam is a positive integer route param.
func idParam(ctx *admin.PageCtx, name string) (int64, bool) {
	id, err := strconv.ParseInt(ctx.Params[name], 10, 64)

	return id, err == nil && id > 0
}

// muted is a line of secondary text.
func muted(s *admin.S, text string) admin.Node { return s.DisplayText(text).Variant("muted") }

func heading(s *admin.S, text string) admin.Node { return s.DisplayText(text).Variant("heading") }

// editorField is field as its field type shows it in an admin form.
func (c *CMS) editorField(field admin.Field, ec *EditorContext) admin.Field {
	info := infoOf(field, false)
	// A repeater's row fields are adjusted in place: they live in its options.
	for _, child := range info.children {
		c.editorField(child, ec)
	}
	if t, ok := c.fieldTypes[info.resolver]; ok {
		if editor, ok := t.editor(); ok {
			return editor.Editor(field, ec)
		}
	}

	return field
}

// editorContext is the admin form's locales: the admin-active languages,
// the default first.
func (c *CMS) editorContext(ctx *admin.Ctx) (*EditorContext, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, err
	}
	ec := &EditorContext{Locale: ctx.DefaultContentLocale, site: c, ui: ctx}
	for _, l := range languages {
		if !l.IsAdminActive && !l.IsDefault {
			continue
		}
		if l.IsDefault {
			ec.Locale = l.Locale
			ec.Locales = append([]string{l.Locale}, ec.Locales...)
		} else {
			ec.Locales = append(ec.Locales, l.Locale)
		}
	}

	return ec, nil
}
