package cms

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"

	"github.com/DiVotek/tbtop/packages/go/admin"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Config is what a host declares. Every list is explicit: there is no init()
// registry and no code generation.
type Config struct {
	// Blocks are the block kinds pages and layouts may hold.
	Blocks []Block
	// FieldTypes are added to the built-in link, pages, richtext, media and
	// collection.
	FieldTypes []FieldType
	// SchemaTypes are every schema.org type the site's pages may publish:
	// the cms registers none itself. Start from DefaultSchemaTypes (WebPage,
	// AboutPage, ContactPage, ItemPage, Article, NewsArticle, BlogPosting,
	// CollectionPage); ReplaceSchemaType swaps a stock one. A key twice, or a
	// page type listing a key none registers, fails the start.
	SchemaTypes []SchemaType
	// PageTypes are every page type the site has, in order: the cms registers
	// none itself. Start from DefaultPageTypes (page, category, article).
	PageTypes []PageType
	// Layouts are what wraps a page. One keyed "shell" replaces DefaultShell.
	Layouts []Layout
	// SettingsGroups are the host's own settings, a page each under Settings.
	SettingsGroups []SettingsGroup
	// Collections are kinds of entries (reviews, team members), after the
	// built-in phones, emails and socials.
	Collections []Collection
	// Lang are the host's own strings by language ("uk": lang.UK): a block,
	// field, page type, layout, collection, settings group or schema type
	// text that equals a key is shown translated in the admin's language,
	// and rc.T reads them on the site. Every language must have the same
	// keys. See Lang.
	Lang map[string]Lang
	// Messages change the cms's own strings by language and dotted key, as
	// admin.Panel.Messages do the admin's: a locale the cms does not bundle
	// adds a language (its missing keys read en), so a Polish site gives
	//
	//	Messages: lang.Messages{"pl": {"forms.submit_failed": "Nie udało się wysłać formularza."}}
	//
	// A key that is no cms string is a start error. Like Laravel's
	// Lang::addLines they join the process's strings: a second New adds to them.
	Messages lang.Messages
	// SystemPages are the host's system pages (cart, search), after the
	// built-in home, error_4xx and error_5xx; one with a built-in key
	// replaces it. See SystemPage.
	SystemPages []SystemPage

	// BaseURL is the site's absolute base URL without a trailing slash; ""
	// takes the application's APP_URL.
	BaseURL string
	// Component is the Inertia component of a cms page ("Cms/Page").
	Component string
	// RootKind is the type of the render spec's root element ("Fragment").
	RootKind string
	// Debug is cms.debug (block errors shown on the page); nil takes APP_DEBUG.
	Debug *bool
	// AllowedExternalHosts are hosts an editor may redirect to.
	AllowedExternalHosts []string
	// AdminPath is the admin panel's path, for links in notifications ("/admin").
	AdminPath string
	// MediaDisks map a media disk to its URL base: public → /storage by
	// default. An external disk takes an absolute base (https://cdn.example.com).
	MediaDisks map[string]string
	// Forms configures the form blocks' submit endpoint.
	Forms FormsConfig
	// NotificationTypes are the host's notification types, after the cms's
	// form.submission.
	NotificationTypes []NotificationType
	// AuditTypes are the host's own record types it writes to the audit
	// log with [Audit], after the cms's: Settings → Audit log names and
	// filters them.
	AuditTypes []AuditType
	// Notifications are the host's own classes in place of the cms's
	// notifications.
	Notifications Notifications
	// Channels are the host's own laravel-go notification channels as
	// Settings → Notifications offers them, after mail, telegram and bell
	// (the host registers the channel itself with app.NotificationChannels).
	Channels []NotificationChannel
	// NotFoundIgnore are path fragments the 404 log drops as scanner noise.
	NotFoundIgnore []string
	// NoNotFoundPrune leaves cms:not-found:prune off the scheduler, for a host
	// that prunes the 404 log another way or keeps every row.
	NoNotFoundPrune bool
	// Languages are what cms:install seeds, in sort order.
	Languages []LanguageRow
	// UsersTable is the host's users table cms:admin:* reads and writes ("users").
	UsersTable string
	// IsAdmin lets the host decide who may use the cms admin: the panel
	// gate, sign-in, draft preview, the API and the bell's recipients ask it
	// instead of tbtop_user_profiles. Users then shows every user as
	// "Managed by application" and refuses grant and revoke. A profile row
	// still holds the owner, the display name and the admin locale (the
	// profile page creates one on save). Nil: a profile row is access.
	IsAdmin func(ctx context.Context, userID string) (bool, error)
	// Roles turns on the section abilities (tbtop-cms.pages, …): each cms admin
	// page asks the panel's Abilities or Can for its section, and the host
	// answers them. Off, every cms admin sees every section. See Abilities.
	// The token API and the cms MCP tools don't ask them yet: a token acts
	// with every section of its user (see IssueAPIToken).
	Roles bool
	// UserKey is the shape of the host users' primary key, which the
	// migrations give created_by, updated_by and user_id: UserKeyInt (the
	// default), UserKeyUUID or UserKeyULID.
	UserKey UserKey
	// SEO configures robots.txt, the sitemap and llms.txt.
	SEO SEOConfig
	// OGImage is the look of generated OG images, which the editor turns on
	// under Settings → SEO → Social. See OGImage and OGImaged.
	OGImage OGImage
	// SecurityHeaders are set on every site response; nil takes
	// DefaultSecurityHeaders, and a header with an empty value is left off.
	SecurityHeaders map[string]string
	// API configures the token pages API under /api/cms/v1.
	API APIConfig
	// Webhooks turns on signed event webhooks (cms:webhook:add). Experimental.
	Webhooks bool
	// Live turns on live components: blocks whose React component, form and
	// loader an agent writes through MCP and the cms compiles at runtime.
	// Experimental.
	Live bool
	// LiveCSS is the Tailwind v4 entry live components' classes compile
	// against: the host's own @theme (and @utility, @custom-variant) so they
	// match its design. "" takes the default theme and utilities. It may
	// @import tailwindcss and its parts only; leave preflight to the host's
	// CSS.
	LiveCSS string
	// LiveSSR is the host's server bundle, which sets
	// globalThis.__inertiaRender(page) to createInertiaApp with
	// renderToString (vite --ssr, built as one script). With it and
	// INERTIA_SSR on, the cms is the Inertia SSR server on INERTIA_SSR_URL:
	// it renders in moejs inside this process, live components included.
	// Experimental.
	LiveSSR []byte
	// LiveData are the data functions live components call through
	// @site/data (LiveData), resolved on the server before the render.
	LiveData []LiveFunc
	// LiveActions are the actions live components call through
	// @site/actions (LiveAction), at /_cms/actions/{name}.
	LiveActions []LiveFunc
	// LiveModules are the modules of the host's bundles live components may
	// import, such as "@site/ui"; both bundles register them with
	// registerLiveModule.
	LiveModules []LiveModule
	// Profile configures the admin's profile page.
	Profile ProfileConfig
	// Revisions configures the page editor's content snapshots.
	Revisions RevisionsConfig
	// Preview configures the signed draft preview links.
	Preview PreviewConfig
	// Cache configures the cross-request cache of the site's content reads.
	Cache CacheConfig
	// Analytics are the developer's switches for the site analytics the
	// editor sets up under Settings → Analytics: Off, events to Skip, Edit.
	Analytics AnalyticsConfig
	// Backup turns on daily backups of the database and the media files
	// (spatie/laravel-backup-go) and cms:restore; nil leaves them off.
	Backup *BackupConfig
}

// RevisionsConfig configures page revisions.
type RevisionsConfig struct {
	// Keep is how many snapshots a page keeps, the newest (25).
	Keep int
	// Off records no snapshots and hides the editor's Revisions panel; rows
	// already stored stay.
	Off bool
}

// PreviewConfig configures preview links.
type PreviewConfig struct {
	// LinkTTL is how long a signed preview link opens a page that is not
	// live (72 hours).
	LinkTTL time.Duration
}

// ProfileConfig configures the admin's profile page.
type ProfileConfig struct {
	// DisablePasswordChange hides the password tab, for a host that signs
	// admins in elsewhere (SSO, passwordless).
	DisablePasswordChange bool
}

// UserKey is the shape of a host user's primary key.
type UserKey string

const (
	// UserKeyInt is an auto-increment integer, as Laravel's users table.
	UserKeyInt UserKey = "int"
	// UserKeyUUID is a UUID.
	UserKeyUUID UserKey = "uuid"
	// UserKeyULID is a ULID.
	UserKeyULID UserKey = "ulid"
)

// userKeyValue is a user id as the user columns take it: an integer when it
// reads as one.
func userKeyValue(id string) any {
	if id == "" {
		return nil
	}
	if n, err := strconv.ParseInt(id, 10, 64); err == nil {
		return n
	}

	return id
}

// APIConfig configures the pages API (see [APIPrefix]).
type APIConfig struct {
	// Enabled mounts the routes; off by default.
	Enabled bool
	// PerMinute is the requests a token's user may make a minute (60); a
	// negative value turns the limit off.
	PerMinute int
	// TokenableType is personal_access_tokens.tokenable_type of the host's
	// users: cms:api-token writes it and only tokens of that type
	// authenticate. The cms's default bell store writes it as
	// notifications.notifiable_type too.
	TokenableType string
	// CodeMode adds cms_run to the MCP server: the agent's JavaScript runs
	// in a sandbox with the cms tools as functions. Experimental.
	CodeMode bool
	// CodeTimeout bounds one cms_run (20 s when zero).
	CodeTimeout time.Duration
	// PanelTools also serves the admin's generic MCP tools (search, query,
	// execute: every admin page's forms) beside the cms tools. Off by
	// default: the cms tools cover pages, settings and collections in the
	// cms's own terms, and the editor's forms are heavy for an agent.
	PanelTools bool
}

// DefaultSecurityHeaders are the site's security headers when Config sets
// none. HSTS omits includeSubDomains (one http-only subdomain would be
// unreachable for a year); CSP is report-only, watched on a real site before
// it enforces.
var DefaultSecurityHeaders = map[string]string{
	"Strict-Transport-Security": "max-age=31536000",
	"Referrer-Policy":           "strict-origin-when-cross-origin",
	"Permissions-Policy":        "camera=(), microphone=(), geolocation=(), payment=(), usb=()",
	"Content-Security-Policy-Report-Only": "default-src 'self'; " +
		"script-src 'self' 'unsafe-inline' https://www.googletagmanager.com https://*.google-analytics.com https://connect.facebook.net; " +
		"style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' data: blob: https:; " +
		"font-src 'self' data:; " +
		"connect-src 'self' https://*.google-analytics.com https://*.analytics.google.com https://*.googletagmanager.com https://www.facebook.com https://connect.facebook.net; " +
		"frame-src 'self' https://www.googletagmanager.com; " +
		"frame-ancestors 'self'; base-uri 'self'; form-action 'self'; object-src 'none'",
}

// SEOConfig configures the site files.
type SEOConfig struct {
	// RobotsDisallow are paths robots.txt closes to crawlers on top of the
	// admin path and /login. Outside production (APP_ENV) robots.txt closes
	// the whole site.
	RobotsDisallow []string
	// SitemapPerChunk is the URLs per sitemap chunk when the editor has not
	// set seo.sitemap_per_chunk (1000, at most 50 000).
	SitemapPerChunk int
	// LlmsSections each add one "## title" file list to llms.txt after the
	// page type sections.
	LlmsSections []LlmsSection
	// IndexNowEndpoint is where IndexNow submissions go ([IndexNowEndpoint]
	// when empty); the editor turns them on under SEO → Indexing.
	IndexNowEndpoint string
}

// LlmsSection is a host's own llms.txt section; no links leaves it out.
type LlmsSection interface {
	Title(locale string) string
	Links(ctx context.Context, locale string) []LlmsLink
}

// LlmsLink is one "- [name](url): notes" line of llms.txt.
type LlmsLink struct {
	Name, URL, Notes string
}

// FormsConfig configures form blocks.
type FormsConfig struct {
	// HoneypotField is a hidden field bots fill and people do not; "" turns it
	// off. Default "website".
	HoneypotField *string
	// Discard keeps no submissions: SubmitContext.Save stores nothing, so
	// there is nothing to deliver or retry.
	Discard bool
	// Limits are the submit route's request body limits, as laravel-go's
	// Route.Limits takes them: Uploads caps a multipart submit, files
	// included (laravel-go's default 16 MiB). Zero fields keep the default,
	// web.NoLimit removes one.
	Limits web.Limits
}

func (f FormsConfig) honeypot() string {
	if f.HoneypotField == nil {
		return "website"
	}

	return *f.HoneypotField
}

// CMS is the installed package: the registries and the site.
type CMS struct {
	cfg Config

	// blockReg is the block kinds by key and in order. The host's are added
	// before the cms serves; live components swap a new registry in.
	blockReg atomic.Pointer[blockRegistry]
	live     liveState
	// namedForms are the blocks reachable by FormName, with their names in order.
	namedForms map[string]*blockEntry
	formNames  []string
	fieldTypes map[string]*fieldTypeEntry
	pageTypes  map[string]*pageTypeEntry
	typeOrder  []string
	// og renders generated OG images; ogSite and ogTypes are their templates.
	og      *ogRenderer
	ogSite  *ogTemplate
	ogTypes map[string]*ogTemplate
	// schemaTypes are the stock schema types and the host's, by key.
	schemaTypes map[string]SchemaType
	layouts     map[string]Layout
	// layoutResolvers are the layouts' ResolveData methods, by key.
	layoutResolvers map[string]*blockResolver
	// systemPages are the declared system pages, the built-ins first.
	systemPages []systemPage
	// layoutOrder is the shell first, then the host's layouts as registered.
	layoutOrder []string
	groups      []SettingsGroup
	// collections are by key, with their keys in order, the built-ins first.
	collections map[string]Collection
	// entryResolvers are the collections' ResolveEntry methods, by key.
	entryResolvers map[string]*blockResolver
	collectionKeys []string
	// notificationTypes and channels are by key, with their keys in order.
	notificationTypes map[string]NotificationType
	auditTypes        []AuditType
	typeKeys          []string
	// channelNames are the channels' labels by key.
	channelNames map[string]string
	channelKeys  []string
	appURL       string
	appDebug     bool
	// infra is what the dashboard's System section names: the database
	// driver and file, the cache store and the queue connection.
	infra infraInfo
	// uiLocales are the admin panel's UI locales (Panel.Locales, "en" when
	// unset), uiLocale its default (Panel.Locale).
	uiLocales []string
	uiLocale  string
	// bellStore is the panel's bell, where BellChannel writes.
	bellStore admin.NotificationStore
	// panel is the admin panel the cms extended; the API's POST media
	// imports through its media library.
	panel *admin.Panel
	store store
}

// New returns the package for laravel.Options.Packages. It panics on a
// duplicate or empty key.
func New(cfg Config) *CMS {
	c, err := build(cfg)
	if err != nil {
		panic("tbtop-cms: " + err.Error())
	}

	return c
}

func build(cfg Config) (*CMS, error) {
	cfg = cfg.withDefaults()
	if err := checkLang(cfg.Lang); err != nil {
		return nil, err
	}
	if err := lang.Add(cfg.Messages); err != nil {
		return nil, err
	}
	c := &CMS{
		cfg:             cfg,
		namedForms:      map[string]*blockEntry{},
		fieldTypes:      map[string]*fieldTypeEntry{},
		pageTypes:       map[string]*pageTypeEntry{},
		layouts:         map[string]Layout{},
		layoutResolvers: map[string]*blockResolver{},
		entryResolvers:  map[string]*blockResolver{},
		collections:     map[string]Collection{},
		store:           store{content: contentCache{cfg.Cache}},
	}
	c.blockReg.Store(&blockRegistry{byKind: map[string]*blockEntry{}})
	if err := addEach(append(builtInCollections(), cfg.Collections...), c.addCollection); err != nil {
		return nil, err
	}
	if err := addEach(cfg.Blocks, c.addBlock); err != nil {
		return nil, err
	}
	if err := addEach(append(builtInFieldTypes(), cfg.FieldTypes...), c.addFieldType); err != nil {
		return nil, err
	}
	if err := addEach(cfg.Layouts, c.addLayout); err != nil {
		return nil, err
	}
	if _, ok := c.layouts[ShellKey]; !ok {
		c.layouts[ShellKey] = DefaultShell{}
	}
	for key, l := range c.layouts {
		r, err := findLayoutResolver(l)
		if err != nil {
			return nil, err
		}
		if r != nil {
			c.layoutResolvers[key] = r
		}
	}
	c.layoutOrder = append([]string{ShellKey}, slices.DeleteFunc(c.layoutOrder, func(k string) bool { return k == ShellKey })...)
	if err := c.addSystemPages(cfg.SystemPages); err != nil {
		return nil, err
	}
	if err := addEach(cfg.SettingsGroups, c.addSettingsGroup); err != nil {
		return nil, err
	}
	if err := c.addSchemaTypes(cfg.SchemaTypes); err != nil {
		return nil, err
	}
	if err := addEach(cfg.PageTypes, c.addPageType); err != nil {
		return nil, err
	}
	if err := c.checkSubtypes(); err != nil {
		return nil, err
	}
	if err := c.checkHostSystemPages(); err != nil {
		return nil, err
	}
	if err := c.checkSchemaKeys(); err != nil {
		return nil, err
	}
	if err := c.addAuditTypes(cfg); err != nil {
		return nil, err
	}
	if err := c.addNotifications(cfg); err != nil {
		return nil, err
	}
	if err := c.checkCollectionFields(); err != nil {
		return nil, err
	}
	if err := c.addOGTemplates(cfg.OGImage); err != nil {
		return nil, err
	}

	return c, nil
}

// withDefaults is c with every unset option at its default.
func (c Config) withDefaults() Config {
	if c.Component == "" {
		c.Component = "Cms/Page"
	}
	if c.RootKind == "" {
		c.RootKind = "Fragment"
	}
	if c.AdminPath == "" {
		c.AdminPath = "/admin"
	}
	if c.MediaDisks == nil {
		c.MediaDisks = map[string]string{"public": "/storage"}
	}
	if c.UsersTable == "" {
		c.UsersTable = "users"
	}
	if c.API.PerMinute == 0 {
		c.API.PerMinute = 60
	}
	if c.API.TokenableType == "" {
		c.API.TokenableType = `App\Models\User`
	}
	if c.NotFoundIgnore == nil {
		c.NotFoundIgnore = defaultNotFoundIgnore
	}
	if c.Languages == nil {
		c.Languages = defaultLanguages()
	}
	if c.Revisions.Keep <= 0 {
		c.Revisions.Keep = 25
	}
	if c.Preview.LinkTTL <= 0 {
		c.Preview.LinkTTL = 72 * time.Hour
	}

	return c
}

// addEach registers each of items with add, stopping at the first error.
func addEach[T any](items []T, add func(T) error) error {
	for _, item := range items {
		if err := add(item); err != nil {
			return err
		}
	}

	return nil
}

func checkKey(what, key string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("%s key [%s] must not be empty", what, key)
	}

	return nil
}

func (c *CMS) addBlock(b Block) error {
	entry, err := newBlockEntry(b)
	if err != nil {
		return err
	}
	if err := checkKey("Block", entry.kind); err != nil {
		return err
	}
	if _, taken := c.blockMap()[entry.kind]; taken {
		return fmt.Errorf("Block [%s] is already registered", entry.kind)
	}
	if named, ok := b.(NamedForm); ok {
		if err := c.addNamedForm(entry, named); err != nil {
			return err
		}
	}
	reg := c.blockReg.Load()
	reg.byKind[entry.kind] = entry
	reg.order = append(reg.order, entry.kind)

	return nil
}

func (c *CMS) addFieldType(t FieldType) error {
	if err := checkKey("Field type", t.Kind()); err != nil {
		return err
	}
	if _, taken := c.fieldTypes[t.Kind()]; taken {
		return fmt.Errorf("Field type [%s] is already registered", t.Kind())
	}
	entry, err := newFieldTypeEntry(t)
	if err != nil {
		return err
	}
	c.fieldTypes[t.Kind()] = entry

	return nil
}

func (c *CMS) addLayout(l Layout) error {
	if err := checkKey("Layout", l.Key()); err != nil {
		return err
	}
	if _, taken := c.layouts[l.Key()]; taken {
		return fmt.Errorf("Layout [%s] is already registered", l.Key())
	}
	c.layouts[l.Key()] = l
	c.layoutOrder = append(c.layoutOrder, l.Key())

	return nil
}

func (c *CMS) addPageType(t PageType) error {
	if err := checkKey("Page type", t.Key()); err != nil {
		return err
	}
	if _, taken := c.pageTypes[t.Key()]; taken {
		return fmt.Errorf("Page type [%s] is already registered", t.Key())
	}
	entry := &pageTypeEntry{key: t.Key(), pageType: t}
	resolver, err := findFormMethod(t, "ResolveFields", "page type ["+t.Key()+"]", resolveFieldsSignature, t.Fields(admin.NewS(nil)), false)
	if err != nil {
		return err
	}
	entry.fields = resolver
	if l, ok := t.(InLayout); ok {
		entry.layout = l.Layout()
		if _, known := c.layouts[entry.layout]; entry.layout != "" && !known {
			return fmt.Errorf("Page type [%s] names layout [%s], which is not registered", t.Key(), entry.layout)
		}
	}
	c.pageTypes[t.Key()] = entry
	c.typeOrder = append(c.typeOrder, t.Key())

	return nil
}

// Register installs the package in an application.
func (c *CMS) Register(app *laravel.Registrar) error {
	app.Services(c)
	app.Migrations(c.Migrations()...)
	app.Views(ViewNamespace, packageViews())
	app.ViewFuncs(c.viewFuncs)
	app.NotificationChannels(notificationChannels()...)
	app.Mailer("smtp", newSMTPTransport(app.Env()))
	app.Jobs(DeliverSubmission{}, DeliverWebhook{}, SendAnalytics{}, SubmitIndexNow{})
	app.Listeners(c.contentListeners()...)
	app.Listeners(c.indexNowListeners()...)
	app.Listeners(sourcesListeners()...)
	if c.cfg.Webhooks {
		app.Listeners(c.webhookListeners()...)
		app.Commands(&webhookAddCommand{})
	}
	app.Commands(&adminCreateCommand{}, adminGrantCommand{}, adminRevokeCommand{}, adminPasswordCommand{}, &apiTokenCommand{}, notFoundPruneCommand{}, pageRefsRebuildCommand{}, &installCommand{}, systemPagesCommand{}, doctorCommand{}, &blockTypesCommand{}, seoSnapshotCommand{})
	app.Schedule(c.schedule)
	if c.cfg.Backup != nil {
		if err := c.registerBackup(app); err != nil {
			return err
		}
	}
	if c.cfg.API.Enabled {
		app.Bare(func(route *routing.Router, _ *config.Config) { c.apiRoutes(route) })
	}
	// Telegram posts the bot's updates with no session or CSRF token.
	app.Bare(func(route *routing.Router, _ *config.Config) {
		route.Post(telegramWebhookPath, c.telegramWebhook).Name("tbtop-cms.telegram.webhook")
	})
	// The admin client reads and writes its theme cookie in JS.
	app.Middleware(func(m *laravel.Middleware) {
		m.Web.Append(c.trackSources())
		if c.cfg.Live {
			m.Web.Append(c.liveMiddleware())
		}
		for _, mw := range m.Web {
			if enc, ok := mw.(middleware.EncryptCookies); ok && !slices.Contains(enc.Except, themeCookie) {
				enc.Except = append(slices.Clone(enc.Except), themeCookie)
				m.Replace(enc)

				break
			}
		}
	})
	app.Web(func(route *routing.Router, cfg *config.Config) {
		c.appURL = strings.TrimRight(cfg.App.URL, "/")
		c.appDebug = cfg.App.Debug
		c.infra = newInfraInfo(cfg)
		c.routes(route)
	})

	return nil
}

// From returns the CMS that ctx's application installed.
func From(ctx context.Context) *CMS { return laravel.ServicesOf[*CMS](ctx) }

// baseURL is the site's absolute base URL, no trailing slash.
func (c *CMS) baseURL() string {
	if c.cfg.BaseURL != "" {
		return strings.TrimRight(c.cfg.BaseURL, "/")
	}

	return c.appURL
}

// securityHeaders are Config.SecurityHeaders without the blank ones, by name.
func (c *CMS) securityHeaders() [][2]string {
	headers := c.cfg.SecurityHeaders
	if headers == nil {
		headers = DefaultSecurityHeaders
	}
	var out [][2]string
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		if value := headers[name]; strings.TrimSpace(value) != "" {
			out = append(out, [2]string{name, value})
		}
	}

	return out
}

func (c *CMS) debug() bool {
	if c.cfg.Debug != nil {
		return *c.cfg.Debug
	}

	return c.appDebug
}

// BlockKinds are the registered block kinds, in registration order.
func (c *CMS) BlockKinds() []string { return append([]string(nil), c.blockOrderList()...) }

// PageTypeKeys are the registered page type keys, built-ins first.
func (c *CMS) PageTypeKeys() []string { return append([]string(nil), c.typeOrder...) }
