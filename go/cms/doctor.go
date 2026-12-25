package cms

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

/* cms:doctor: the health checks that apply to a Go host, one line each and a
summary; exit 1 on an error. With the checks of the database and the registries
(owner and default language, system pages, block rows the site skips, page
types, Shell block lists, the pages API), the host's wiring (media disk,
notification settings, scheduler heartbeat, APP_URL, session driver:
doctor_wiring.go) and static robots.txt / llms.txt under public/. Schema type
keys, subtype pairs and bases have no check: the cms refuses them at start. */

// HealthStatus is a check's outcome.
type HealthStatus string

// The health check outcomes.
const (
	HealthOK      HealthStatus = "ok"
	HealthWarning HealthStatus = "warning"
	HealthError   HealthStatus = "error"
)

// HealthResult is one check's outcome, its strings in the report's locale.
type HealthResult struct {
	ID      string
	Status  HealthStatus
	Label   string
	Message string
	Hint    string
}

// healthCheck is one check: its id and its run in locale.
type healthCheck struct {
	id  string
	run func(ctx context.Context, locale string) (HealthResult, error)
}

// Health runs every check, in locale.
func (c *CMS) Health(ctx context.Context, locale string) ([]HealthResult, error) {
	var out []HealthResult
	for _, check := range c.healthChecks() {
		r, err := check.run(ctx, locale)
		if err != nil {
			return out, fmt.Errorf("%s: %w", check.id, err)
		}
		r.ID = check.id
		if r.Label == "" {
			r.Label = lang.T(ctx, locale, "health.checks."+check.id+".label")
		}
		out = append(out, r)
	}

	return out, nil
}

func (c *CMS) healthChecks() []healthCheck {
	return []healthCheck{
		{"media_disk_writable", c.checkMediaDisk},
		{"notifications_configured", c.checkNotifications},
		{"scheduler_heartbeat", checkSchedulerHeartbeat},
		{"app_url", c.checkAppURL},
		{"indexnow", c.checkIndexNow},
		{"backups", c.checkBackups},
		{"owner_and_default_language", c.checkOwnerAndLanguage},
		{"system_pages", c.checkSystemPages},
		{"unregistered_block_rows", c.checkBlockRows(false)},
		{"broken_shared_references", c.checkBlockRows(true)},
		{"page_types", c.checkPageTypes},
		{"orphaned_shell_blocks", c.checkShellBlocks},
		{"pages_api", c.checkPagesAPI},
		{"page_drafts", c.checkPageDrafts},
		{"robots_txt", staticFileCheck("robots_txt", "robots.txt", HealthError)},
		{"llms_txt", staticFileCheck("llms_txt", "llms.txt", HealthWarning)},
		{"session_driver", checkSessionDriver},
	}
}

// checkSessionDriver warns on a session store the admin cannot rely on:
// cookie (4KB, outlives sign-out when copied) and
// memory (laravel-go's array: per process, gone on restart).
func checkSessionDriver(ctx context.Context, locale string) (HealthResult, error) {
	const id = "session_driver"
	driver := config.From(ctx).Session.Driver
	if driver == "cookie" || driver == "memory" {
		return result(ctx, locale, id, HealthWarning, driver, "hints."+driver), nil
	}
	if driver == "" {
		driver = "(empty)"
	}

	return result(ctx, locale, id, HealthOK, "ok", "", "driver", driver), nil
}

// result builds a result from keys under health.checks.{id}.
func result(ctx context.Context, locale, id string, status HealthStatus, message, hint string, pairs ...string) HealthResult {
	r := HealthResult{Status: status, Message: lang.With(ctx, locale, "health.checks."+id+"."+message, pairs...)}
	if hint != "" {
		r.Hint = lang.With(ctx, locale, "health.checks."+id+"."+hint, pairs...)
	}

	return r
}

func (c *CMS) checkOwnerAndLanguage(ctx context.Context, locale string) (HealthResult, error) {
	const id = "owner_and_default_language"
	owners, err := db.Table(tableProfiles).WhereEq("is_owner", true).Count(ctx)
	if err != nil {
		return HealthResult{}, err
	}
	languages, err := c.store.languages(ctx)
	if err != nil {
		return HealthResult{}, err
	}
	hasDefault := slices.ContainsFunc(languages, func(l LanguageRow) bool { return l.IsDefault && l.IsFrontendActive })
	switch {
	case owners == 0 && !hasDefault:
		return result(ctx, locale, id, HealthError, "missing", "hints.both_missing"), nil
	case owners == 0:
		return result(ctx, locale, id, HealthError, "missing", "hints.owner_missing"), nil
	case !hasDefault:
		return result(ctx, locale, id, HealthError, "missing", "hints.language_missing"), nil
	}

	return result(ctx, locale, id, HealthOK, "ok", ""), nil
}

func (c *CMS) checkSystemPages(ctx context.Context, locale string) (HealthResult, error) {
	const id = "system_pages"
	if invalid := c.InvalidSystemPages(); len(invalid) > 0 {
		return result(ctx, locale, id, HealthError, "invalid", "hints.invalid", "pages", strings.Join(invalid, "; ")), nil
	}
	var missing []string
	for _, p := range c.systemPages {
		n, err := db.Table(tablePages).WhereEq("system_key", p.Key).Count(ctx)
		if err != nil {
			return HealthResult{}, err
		}
		if n == 0 {
			missing = append(missing, p.Key)
		}
	}
	if len(missing) > 0 {
		return result(ctx, locale, id, HealthError, "missing", "hints.missing", "pages", strings.Join(missing, ", ")), nil
	}

	return result(ctx, locale, id, HealthOK, "ok", ""), nil
}

// checkBlockRows counts, per page (trashed too: a restore brings the row
// back) and layout slot, the rows the site skips: of an unregistered kind,
// or (shared) placed by reference to a missing shared block or one of
// another kind.
func (c *CMS) checkBlockRows(shared bool) func(ctx context.Context, locale string) (HealthResult, error) {
	id := "unregistered_block_rows"
	if shared {
		id = "broken_shared_references"
	}

	return func(ctx context.Context, locale string) (HealthResult, error) {
		blocks, err := c.store.sharedBlocks(ctx)
		if err != nil {
			return HealthResult{}, err
		}
		kinds := map[int64]string{}
		for _, b := range blocks {
			kinds[b.ID] = b.Kind
		}
		count := func(raw *string) int {
			n := 0
			for _, value := range asList(decodeJSON(raw)) {
				row := asMap(value)
				if row == nil {
					continue
				}
				kind := rowKind(row)
				_, registered := c.blocks[kind]
				if !shared {
					if !registered {
						n++
					}

					continue
				}
				if ref, ok := sharedRef(row); registered && ok && kinds[ref] != kind {
					n++
				}
			}

			return n
		}
		var containers []string
		pages, err := db.Table(tablePages).Select("id", "name", "content").OrderBy("id").Get[contentScan](ctx)
		if err != nil {
			return HealthResult{}, err
		}
		for _, p := range pages {
			if n := count(p.Content); n > 0 {
				containers = append(containers, fmt.Sprintf("page #%d: %d", p.ID, n))
			}
		}
		layouts, err := c.store.layouts(ctx)
		if err != nil {
			return HealthResult{}, err
		}
		slices.SortFunc(layouts, func(a, b LayoutRow) int { return strings.Compare(a.Slot, b.Slot) })
		for _, l := range layouts {
			if n := count(l.RawContent); n > 0 {
				containers = append(containers, fmt.Sprintf("layout %s: %d", l.Slot, n))
			}
		}
		if len(containers) > 0 {
			return result(ctx, locale, id, HealthWarning, "warning", "hints.warning", "containers", strings.Join(containers, "; ")), nil
		}

		return result(ctx, locale, id, HealthOK, "ok", ""), nil
	}
}

func (c *CMS) checkPageTypes(ctx context.Context, locale string) (HealthResult, error) {
	const id = "page_types"
	// Trashed pages too: a restore brings the page back.
	types, err := db.Table(tablePages).Distinct().OrderBy("type").Pluck[string](ctx, "type")
	if err != nil {
		return HealthResult{}, err
	}
	var unknown []string
	for _, t := range types {
		if _, ok := c.pageTypes[t]; !ok {
			unknown = append(unknown, t)
		}
	}
	if len(unknown) > 0 {
		return result(ctx, locale, id, HealthWarning, "warning", "hints.warning", "pairs", strings.Join(unknown, ", ")), nil
	}

	return result(ctx, locale, id, HealthOK, "ok", ""), nil
}

func (c *CMS) checkPagesAPI(ctx context.Context, locale string) (HealthResult, error) {
	if !c.cfg.API.Enabled {
		return result(ctx, locale, "pages_api", HealthOK, "off", ""), nil
	}

	return result(ctx, locale, "pages_api", HealthOK, "ok", ""), nil
}

// staticFileCheck reports public/{name} at status: the host's static file
// server answers it before the cms route does. A static robots.txt is an error
// (it hides the sitemap and the indexing switch), llms.txt a warning.
func staticFileCheck(id, name string, status HealthStatus) func(context.Context, string) (HealthResult, error) {
	return func(ctx context.Context, locale string) (HealthResult, error) {
		if _, err := os.Stat(filepath.Join("public", name)); err == nil {
			return result(ctx, locale, id, status, "present", "hints.present"), nil
		}

		return result(ctx, locale, id, HealthOK, "ok", ""), nil
	}
}

type doctorCommand struct{}

func (doctorCommand) Name() string { return "cms:doctor" }
func (doctorCommand) Description() string {
	return "Run the CMS health checks and report anything that needs attention"
}

func (doctorCommand) Run(ctx context.Context, out *console.Console) error {
	locale := lang.Fallback
	results, err := From(ctx).Health(ctx, locale)
	if err != nil {
		return err
	}
	counts := map[HealthStatus]int{}
	for _, r := range results {
		counts[r.Status]++
		out.Line("[" + lang.T(ctx, locale, "health.console."+string(r.Status)) + "] " + r.Label + ": " + r.Message)
		if r.Hint != "" {
			out.Line("  " + r.Hint)
		}
	}
	out.NewLine()
	summary := lang.With(ctx, locale, "health.console.summary",
		"ok", fmt.Sprint(counts[HealthOK]), "warnings", fmt.Sprint(counts[HealthWarning]), "errors", fmt.Sprint(counts[HealthError]))
	if counts[HealthError] > 0 {
		out.Error(summary)

		return console.Exit(1)
	}
	out.Info(summary)

	return nil
}
