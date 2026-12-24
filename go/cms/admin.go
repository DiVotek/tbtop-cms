package cms

import (
	"io/fs"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/web"

	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"github.com/DiVotek/tbtop-cms/go/skills"
)

// adminLocales are the languages the cms's admin is translated to: the panel's
// when the host sets none.
var adminLocales = []string{"en", "uk"}

// ExtendPanel makes the cms an admin.Package: list it on the host's panel and
// admin.New adds the cms admin to it: pages and their editor, redirects,
// layouts, shared blocks, the media library (Panel.Media on unless the host set
// it), site and SEO settings and a page per settings group, the SEO report,
// languages, users, site health,
// the cms field kinds (Panel.Fields), the safe_href rule and the cms gate
// (Panel.Gates: a signed-in user without cms access gets 403), and the sign-in
// page at {prefix}/login when the host set no Panel.LoginPath. Staff pick the
// admin's language, English or Ukrainian, in their profile (Panel.Locales, when
// set, says which instead), and the header shows the name they set there:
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
	// The bare prefix opens the dashboard unless the host has a root page or
	// its own Home.
	if p.Home == "" && !slices.ContainsFunc(p.Pages, func(page *admin.Page) bool { return strings.Trim(page.Path, "/") == "" }) {
		p.Home = dashboardPath
	}
	lookLikePHP(p)
	c.addLogin(p)
	if !p.Client.IsHost() {
		p.ClientPlugins = append(p.ClientPlugins, AdminPlugin())
	}
	if p.ContentLocalesFor == nil {
		p.ContentLocalesFor = c.contentLocales
	}
	if len(p.Locales) == 0 {
		p.Locales = slices.Clone(adminLocales)
		if p.Locale != "" && !slices.Contains(p.Locales, p.Locale) {
			p.Locales = append(p.Locales, p.Locale)
		}
	}
	p.User = namedUser(p.User)
	c.uiLocales, c.uiLocale = p.Locales, p.Locale
	p.Pages = append(p.Pages,
		c.dashboardPage(), c.profilePage(),
		c.section(c.pagesIndexPage(), AbilityPages), c.section(c.pageEditPage(), AbilityPages),
		c.section(c.redirectsPage(), AbilityRedirects), c.section(c.notFoundPage(), AbilityRedirects),
		c.section(c.collectionsPage(), AbilityPages), c.section(c.collectionEntryPage(), AbilityPages),
		c.section(c.layoutsPage(), AbilityDesign), c.section(c.layoutEditPage(), AbilityDesign), c.section(c.layoutAreaPage(), AbilityDesign),
		c.section(c.sharedBlocksPage(), AbilityDesign), c.section(c.sharedBlockEditPage(), AbilityDesign),
		c.section(c.submissionsPage(), AbilitySubmissions), c.section(c.submissionPage(), AbilitySubmissions),
		c.section(c.siteSettingsPage(), AbilitySettings), c.section(c.seoSettingsPage(), AbilitySettings),
		c.section(c.identitySettingsPage(), AbilitySettings),
		c.section(c.notificationSettingsPage(), AbilitySettings),
		c.section(c.auditLogPage(), AbilityAudit), c.section(c.auditActivityPage(), AbilityAudit),
		c.section(c.languagesPage(), AbilityLanguages), c.section(c.usersPage(), AbilityUsers),
		c.section(c.siteHealthPage(), AbilitySettings), c.section(c.seoReportPage(), AbilityRedirects),
	)
	if c.cfg.SiteCode.Enabled {
		p.Pages = append(p.Pages, c.section(c.siteCodePage(), AbilityDesign))
	}
	if !c.cfg.Analytics.Off {
		p.Pages = append(p.Pages, c.section(c.analyticsSettingsPage(), AbilitySettings))
	}
	for i, g := range c.groups {
		p.Pages = append(p.Pages, c.section(c.settingsGroupPage(g, i), AbilitySettings))
	}
	for _, sp := range c.settingsPages() {
		p.Pages = append(p.Pages, c.section(c.tabbedSettingsPage(sp), AbilitySettings))
	}
	c.addMediaLibrary(p)
	c.addNavGroups(p)
	if p.Notifications == nil {
		p.Notifications = &admin.Notifications{}
	}
	if p.Notifications.Store == nil {
		p.Notifications.Store = c.defaultBell()
	}
	c.bellStore = p.Notifications.Store
	p.Chrome = c.chrome(p.Chrome, p.Navigation)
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
	{Key: "SEO", LabelFn: navLabel("SEO", "nav.groups.seo"), Icon: "search"},
	{Key: "Settings", LabelFn: navLabel("Settings", "nav.groups.settings"), Icon: "settings"},
	{Key: "System", LabelFn: navLabel("System", "nav.groups.system"), Icon: "server"},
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
		if lang.Has(ctx, ctx.Locale, key) {
			return lang.T(ctx, ctx.Locale, key)
		}

		return fallback
	}
}

// ui is the panel's locale.
func ui(ctx *admin.Ctx) string { return ctx.Locale }

// tr is the cms UI string key in the panel's locale.
// inSection is section's key ("users" and "actions.invite" is
// "users.actions.invite"), or key itself when it is one of the strings every
// page shares ("tbtop-admin::entity.update.success", "tbtop-admin::action.save").
func inSection(section, key string) string {
	if strings.HasPrefix(key, "common.") || strings.HasPrefix(key, lang.AdminPrefix) {
		return key
	}

	return section + "." + key
}

func tr(ctx *admin.Ctx, key string, pairs ...string) string {
	if len(pairs) > 0 {
		return lang.With(ctx, ui(ctx), key, pairs...)
	}

	return lang.T(ctx, ui(ctx), key)
}

// choice is a pluralized UI string with :count filled.
func choice(ctx *admin.Ctx, key string, count int) string {
	return lang.Choice(ctx, ui(ctx), key, int64(count), "count", strconv.Itoa(count))
}

// hostText is text a host wrote (a block's label, a field's) in ctx's
// locale, from the application's translations. An API call has no panel, and
// there admin's Ctx.Text answers the text as written.
func hostText(ctx *admin.Ctx, text string) string {
	if ctx == nil {
		return text
	}
	if line, ok := lang.Translated(ctx, ui(ctx), text); ok {
		return line
	}

	return ctx.Text(text)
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
	if t, ok := c.fieldTypes[infoOf(field, false).resolver]; ok {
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

// contentLocales are the panel's content locales on every request: the
// admin-active languages and the default language (the panel takes the first
// when the default is not admin-active). No admin-active language keeps the
// host's Panel.ContentLocales.
func (c *CMS) contentLocales(r *web.Request) ([]string, string, error) {
	languages, err := c.store.languages(r.Context())
	if err != nil {
		return nil, "", err
	}
	var locales []string
	def := ""
	for _, l := range languages {
		if l.IsAdminActive {
			locales = append(locales, l.Locale)
		}
		if l.IsDefault {
			def = l.Locale
		}
	}

	return locales, def, nil
}

// lookLikePHP gives the panel PHP CmsPanel's shell (the "TableTop CMS" brand,
// topbar and sidebar, compact, full width) where the host left it unset.
func lookLikePHP(p *admin.Panel) {
	if p.Brand == "" {
		p.Brand = productBrand
	}
	if p.Navigation == "" {
		p.Navigation = admin.NavTopbarSidebar
	}
	if p.Appearance.Density == "" {
		p.Appearance.Density = admin.DensityCompact
	}
	if p.Appearance.MaxContentWidth == "" {
		p.Appearance.MaxContentWidth = admin.SizeFull
	}
}

// Skills are the cms's agent skills, one folder per skill. With it the CMS is
// an admin.SkillsPackage, so the admin's skills:install command writes them
// into the app's .agents/skills.
func (c *CMS) Skills() fs.FS { return skills.FS }
