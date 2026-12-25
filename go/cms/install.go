package cms

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/console"
	"go.laravel.com/db"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

/* cms:install and cms:system-pages: seed the languages from Config.Languages
and create the system pages that do not exist yet
(system pages: system_pages.go). The config is the host's cms.Config, so
install runs the migrations, seeds and prints the host wiring. */

// Installed is what [CMS.Install] created; empty on a re-run.
type Installed struct {
	// Languages are the locales added.
	Languages []string
	// NotDefault are the added locales configured as the default that went
	// in as non-default: the database already had KeptDefault as its default
	// (changing it stays an admin's choice, in Languages).
	NotDefault  []string
	KeptDefault string
	// SystemPages are the system page keys created.
	SystemPages []string
	// Subtypes are the keys of existing system pages whose empty subtype was
	// set to the declared one.
	Subtypes []string
}

// Install adds each configured language whose locale is missing, then the
// missing system pages. Safe to re-run: what exists is left as it is. A
// configured default goes in as non-default while the database has another
// default, so a site never has two.
func (c *CMS) Install(ctx context.Context) (Installed, error) {
	var out Installed
	for i, l := range c.cfg.Languages {
		var kept *LanguageRow
		if l.IsDefault {
			current, err := defaultLanguage(ctx)
			if err != nil {
				return out, err
			}
			if current != nil && current.Locale != l.Locale {
				kept, l.IsDefault = current, false
			}
		}
		added, err := c.store.insertLanguage(ctx, l, int64(i))
		if err != nil {
			return out, err
		}
		if added {
			out.Languages = append(out.Languages, l.Locale)
		}
		if added && kept != nil {
			out.NotDefault, out.KeptDefault = append(out.NotDefault, l.Locale), kept.Locale
		}
	}
	pages, err := c.SyncSystemPages(ctx)
	out.SystemPages = pages
	if err != nil {
		return out, err
	}
	out.Subtypes, err = c.fillSystemPageSubtypes(ctx)

	return out, err
}

// fillSystemPageSubtypes sets the declared subtype on each existing system
// page whose subtype is empty (one created before SystemPage.Subtype was
// declared) and returns their keys; a subtype an editor set is kept.
func (c *CMS) fillSystemPageSubtypes(ctx context.Context) ([]string, error) {
	var filled []string
	for _, p := range c.systemPages {
		if p.Subtype == "" {
			continue
		}
		page, err := c.store.pageBySystemKey(ctx, p.Key)
		if err != nil {
			return filled, err
		}
		if page == nil || page.Subtype != nil || page.Type != p.Type {
			continue
		}
		set, err := updateRow[PageRow](ctx, page.ID, db.Values{
			"subtype": p.Subtype, "updated_at": now(ctx), "lock_version": db.Raw("lock_version + 1"),
		}, func(row *PageRow) bool { return row.Subtype == nil })
		if err := c.store.bumped(ctx, err); err != nil {
			return filled, err
		}
		if set {
			filled = append(filled, p.Key)
		}
	}

	return filled, nil
}

// InvalidSystemPages are the declared system pages sync would fail on, their
// type unregistered or needing a parent, as "home → page".
func (c *CMS) InvalidSystemPages() []string {
	var out []string
	for _, p := range c.systemPages {
		if _, ok := c.pageTypes[p.Type]; !ok {
			out = append(out, p.Key+" → "+p.Type)

			continue
		}
		if _, requiresParent, _ := c.nesting(p.Type); requiresParent {
			out = append(out, p.Key+" → "+p.Type)
		}
	}

	return out
}

// SyncSystemPages creates each system page that has no row yet (a trashed
// row counts: restore it, don't duplicate it), published, in the default
// locale; it returns their keys. A page whose type is not registered is
// skipped ([CMS.InvalidSystemPages] names it).
func (c *CMS) SyncSystemPages(ctx context.Context) ([]string, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, err
	}
	locale, frontend := "en", []string{}
	for _, l := range languages {
		if l.IsDefault {
			locale = l.Locale
		}
		if l.IsFrontendActive {
			frontend = append(frontend, l.Locale)
		}
	}
	var created []string
	invalid := c.InvalidSystemPages()
	for _, p := range c.systemPages {
		if slices.ContainsFunc(invalid, func(s string) bool { return strings.HasPrefix(s, p.Key+" → ") }) {
			continue
		}
		n, err := db.Table(tablePages).WhereEq("system_key", p.Key).Count(ctx)
		if err != nil {
			return created, err
		}
		if n > 0 {
			continue
		}
		// Whole or not at all: a key that has a row is never made again.
		if err := db.Transaction(ctx, func(ctx context.Context) error { return c.createSystemPage(ctx, p, locale, frontend) }); err != nil {
			return created, err
		}
		created = append(created, p.Key)
	}

	return created, nil
}

func (c *CMS) createSystemPage(ctx context.Context, p systemPage, locale string, frontend []string) error {
	at := now(ctx)
	name := jsonColumn(map[string]any{locale: p.Name})
	values := db.Values{
		"type": p.Type, "subtype": nullable(p.Subtype), "status": "published", "published_at": at, "is_system": true, "system_key": p.Key,
		"name": name, "title": name, "is_indexable": !p.NoIndex,
		"sort_order": 0, "lock_version": 0, "created_at": at, "updated_at": at,
	}
	if p.errorClass != "" {
		values["error_class"] = p.errorClass
		values["heading"] = jsonColumn(map[string]any{locale: tr0(ctx, locale, "errors."+p.errorClass+".heading")})
	}
	content := normalizeTemplate(p.Content, func(int) string { return newBlockID() })
	if p.Content == nil {
		content = c.templateContent(&PageRow{Type: p.Type})
	}
	if content == nil {
		content = []any{}
	}
	values["content"] = jsonColumn(content)
	id, err := c.store.createPage(ctx, values)
	if err := c.store.bumped(ctx, err); err != nil {
		return err
	}
	if err := c.recordRevision(ctx, id, "create", ""); err != nil {
		return err
	}
	page, err := c.store.page(ctx, id)
	if err != nil || page == nil {
		return err
	}
	var slugs map[string]string
	if p.Slug != "" {
		slugs = map[string]string{locale: p.Slug}
	}

	return slugWriter{c: c, frontend: frontend, def: locale}.sync(ctx, nil, page, slugs)
}

// tr0 is a cms string in locale (the bundled one nearest it).
func tr0(ctx context.Context, locale, key string) string { return lang.T(ctx, locale, key) }

// insertLanguage adds l unless its locale exists (a trashed row counts).
func (s store) insertLanguage(ctx context.Context, l LanguageRow, sort int64) (bool, error) {
	n, err := db.Table(tableLanguages).WhereEq("locale", l.Locale).Count(ctx)
	if err != nil || n > 0 {
		return false, err
	}
	// A seeded language gets its og:locale, as a saved one does.
	if l.OgLocale == nil || *l.OgLocale == "" {
		l.OgLocale = defaultOgLocale(l.Locale)
	}
	at := now(ctx)
	_, err = createRow[LanguageRow](ctx, db.Values{
		"name": l.Name, "locale": l.Locale, "og_locale": l.OgLocale, "is_default": l.IsDefault,
		"is_admin_active": l.IsAdminActive, "is_frontend_active": l.IsFrontendActive, "sort_order": sort,
		"created_at": at, "updated_at": at,
	})

	return err == nil, s.bumped(ctx, err)
}

type installCommand struct{ skipMigrations bool }

func (*installCommand) Name() string { return "cms:install" }
func (*installCommand) Description() string {
	return "Install the CMS: run the migrations, seed the languages and create the system pages"
}

func (cmd *installCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.skipMigrations, "skip-migrations", false, "Do not run the database migrations")
}

func (cmd *installCommand) Run(ctx context.Context, out *console.Console) error {
	if !cmd.skipMigrations && !migrate(out) {
		out.Error("Migration failed. Resolve the issue above and re-run `cms:install`.")

		return console.Exit(1)
	}
	c := From(ctx)
	installed, err := c.Install(ctx)
	if err != nil {
		return err
	}
	for _, invalid := range c.InvalidSystemPages() {
		out.Warn("System page " + invalid + " is not created: its type is not registered.")
	}
	if len(installed.Languages) == 0 && len(installed.SystemPages) == 0 {
		out.Info("Languages and system pages already exist.")
	} else {
		out.Info(fmt.Sprintf("Seeded languages: %s; created system pages: %s.", listOrNone(installed.Languages), listOrNone(installed.SystemPages)))
	}
	for _, locale := range installed.NotDefault {
		out.Warn(fmt.Sprintf("Added %s as a non-default language: %s is the default already. Make %s the default in the admin (Languages) if you meant to.",
			locale, installed.KeptDefault, locale))
	}
	if len(installed.Subtypes) > 0 {
		out.Info("Set the declared subtype on system pages: " + strings.Join(installed.Subtypes, ", ") + ".")
	}
	out.Line("")
	out.Warn("Then wire the host up:")
	for _, line := range []string{
		"  1. Add the packages: site := cms.New(cms.Config{...}),",
		"     panel := &admin.Panel{..., Packages: []admin.Package{site}},",
		"     laravel.Options{Packages: []laravel.Package{site, admin.New(panel)}}",
		"  2. Register the blocks, page types, layouts and collections in cms.Config",
		"  3. Delete public/robots.txt if the skeleton shipped one: it shadows the dynamic /robots.txt.",
		"",
		"  Then create an admin: cms:admin:create EMAIL",
	} {
		out.Line(line)
	}

	return nil
}

func listOrNone(items []string) string {
	if len(items) == 0 {
		return "none"
	}

	return strings.Join(items, ", ")
}

// migrate runs `migrate --force` in a child process of this binary: a
// package command has no way to call another command. Under `go test` the
// binary is the test binary, which takes `migrate` for an argument and runs
// every test again, each calling cms:install: so a test skips the step, as
// laravel-go's scheduler runs no child there either. Its migrations already
// ran (laraveltest.RefreshDatabase), and in-process migrating can't reach
// the app's migrations nor run inside the test's transaction.
func migrate(out *console.Console) bool {
	if testing.Testing() {
		out.Warn("Skipped the migrations under go test: the test runs them (laraveltest.RefreshDatabase). Pass --skip-migrations to silence this.")

		return true
	}
	binary, err := os.Executable()
	if err != nil {
		out.Error(err.Error())

		return false
	}
	out.Line("Running the migrations...")
	run := exec.Command(binary, "migrate", "--force")
	run.Stdout, run.Stderr = os.Stdout, os.Stderr

	return run.Run() == nil
}

type systemPagesCommand struct{}

func (systemPagesCommand) Name() string { return "cms:system-pages" }
func (systemPagesCommand) Description() string {
	return "Create every declared system page that does not exist yet"
}

func (systemPagesCommand) Run(ctx context.Context, out *console.Console) error {
	c := From(ctx)
	if invalid := c.InvalidSystemPages(); len(invalid) > 0 {
		out.Error("Fix these system pages first (type unregistered): " + strings.Join(invalid, "; "))

		return console.Exit(1)
	}
	created, err := c.SyncSystemPages(ctx)
	if err != nil {
		return err
	}
	if len(created) == 0 {
		out.Info("All system pages exist.")
	} else {
		out.Info("Created: " + strings.Join(created, ", "))
	}
	filled, err := c.fillSystemPageSubtypes(ctx)
	if len(filled) > 0 {
		out.Info("Set the declared subtype on system pages: " + strings.Join(filled, ", ") + ".")
	}

	return err
}
