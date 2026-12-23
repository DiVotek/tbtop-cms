package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/schema"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* The site-wide SEO audit behind Content → SEO report: every live page (no
service page) in every frontend-active locale, checked for a missing title,
description, OG image or translation, duplicate rendered titles and
descriptions, and noindex. One page query, then plain Go; the title and
description cascades are the checklist's. Each run upserts today's snapshot, the
report's history; cms:seo:snapshot writes one from cron. */

const tableSeoSnapshots = "tbtop_seo_audit_snapshots"

// SeoIssue is one problem the audit found, its strings in the audit's locale.
type SeoIssue struct {
	// Severity is "fail" or "warn".
	Severity string
	// Key is the stable issue key (missing_title …), Label its name.
	Key, Label string
	PageID     int64
	// Page names the page; Locale is "" for a check that is not per locale.
	Page, Locale, Detail string
	sortKey              string
}

// seoAudit is one run: the pages, their locales and the UI locale.
type seoAudit struct {
	c        *CMS
	ctx      context.Context
	ui       string
	pages    []PageRow
	locales  []string
	def      string
	all      []string
	settings map[string]any
}

// SeoAudit checks every live page; its strings are in locale (the admin's).
func (c *CMS) SeoAudit(ctx context.Context, locale string) ([]SeoIssue, int, error) {
	a, err := c.newSeoAudit(ctx, locale)
	if err != nil {
		return nil, 0, err
	}
	issues := a.missingTexts()
	duplicates, err := a.duplicates()
	if err != nil {
		return nil, 0, err
	}
	issues = append(issues, duplicates...)
	issues = append(issues, a.missingOgImages()...)
	issues = append(issues, a.noindexed()...)
	slices.SortStableFunc(issues, func(x, y SeoIssue) int { return strings.Compare(x.sortKey, y.sortKey) })

	return issues, len(a.pages), nil
}

func (c *CMS) newSeoAudit(ctx context.Context, ui string) (*seoAudit, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := pagesQuery().OrderBy("id").Get[PageRow](ctx)
	if err != nil {
		return nil, err
	}
	at := now(ctx)
	rows = slices.DeleteFunc(rows, func(p PageRow) bool { return !p.IsLive(at) || p.isErrorPage() || p.isService() })
	settings, err := c.frontendSettings(ctx)
	if err != nil {
		return nil, err
	}
	a := &seoAudit{c: c, ctx: ctx, ui: ui, pages: rows, def: defaultLocale(languages), all: localeList(languages), settings: settings}
	for _, l := range languages {
		if l.IsFrontendActive {
			a.locales = append(a.locales, l.Locale)
		}
	}

	return a, nil
}

func (a *seoAudit) issue(severity, key string, page *PageRow, label, locale, detail string) SeoIssue {
	rank := "1"
	if severity == "fail" {
		rank = "0"
	}

	return SeoIssue{
		Severity: severity, Key: key, Label: lang.T(a.ctx, a.ui, "seo_report.issues."+key+".label"),
		PageID: page.ID, Page: label, Locale: locale, Detail: detail,
		sortKey: rank + "-" + label + "-" + key + "-" + locale,
	}
}

func (a *seoAudit) detail(key string, pairs ...string) string {
	return lang.With(a.ctx, a.ui, "seo_report.issues."+key+".detail", pairs...)
}

// text is the page's column in locale, else (fallback) in the default.
func (a *seoAudit) text(page *PageRow, column, locale string, fallback bool) string {
	m := page.Translations(column)
	if s := asString(m[locale]); s != "" || !fallback {
		return s
	}

	return asString(m[a.def])
}

// label names the page in a row: its title, else its name.
func (a *seoAudit) label(page *PageRow, locale string) string {
	if s := orString(a.text(page, "title", locale, true), a.text(page, "name", locale, true)); s != "" {
		return s
	}

	return lang.With(a.ctx, a.ui, "seo_report.untitled_page", "id", fmt.Sprint(page.ID))
}

func (a *seoAudit) localesOf(locale string) Locales {
	return Locales{Locale: locale, Fallback: a.def, All: a.all}
}

func (a *seoAudit) missingTexts() []SeoIssue {
	var out []SeoIssue
	for i := range a.pages {
		page := &a.pages[i]
		for _, locale := range a.locales {
			label := a.label(page, locale)
			if ownSeoTitle(page, a.localesOf(locale)) == "" {
				out = append(out, a.issue("fail", "missing_title", page, label, locale, a.detail("missing_title")))
			}
			if ownSeoDescription(page, a.localesOf(locale)) == "" && a.c.seoDescribed(page) == nil {
				out = append(out, a.issue("fail", "missing_description", page, label, locale, a.detail("missing_description")))
			}
			// The locale's own words: a fallback is another locale's.
			if a.text(page, "title", locale, false) == "" && a.text(page, "name", locale, false) == "" {
				out = append(out, a.issue("warn", "missing_translation", page, label, locale, a.detail("missing_translation")))
			}
		}
	}

	return out
}

// duplicates compares the rendered titles and descriptions per locale, as
// the checklist does: a template without {title} makes distinct bases one.
func (a *seoAudit) duplicates() ([]SeoIssue, error) {
	var out []SeoIssue
	for _, locale := range a.locales {
		rc := a.c.newResolveContext(a.ctx, a.localesOf(locale), now(a.ctx))
		templates := seoTemplates{settings: a.settings, locale: locale, fallback: rc.Locales.Fallback}
		byTitle, byDescription := map[string][]*PageRow{}, map[string][]*PageRow{}
		var titles, descriptions []string
		for i := range a.pages {
			page := &a.pages[i]
			title, description, err := a.c.renderedSeoTexts(rc, page, templates, a.settings)
			if err != nil {
				return nil, err
			}
			if title != "" {
				if byTitle[title] == nil {
					titles = append(titles, title)
				}
				byTitle[title] = append(byTitle[title], page)
			}
			if description != "" {
				if byDescription[description] == nil {
					descriptions = append(descriptions, description)
				}
				byDescription[description] = append(byDescription[description], page)
			}
		}
		out = append(out, a.duplicateIssues(titles, byTitle, locale, "duplicate_title")...)
		out = append(out, a.duplicateIssues(descriptions, byDescription, locale, "duplicate_description")...)
	}

	return out, nil
}

// duplicatesNamed is how many of a page's duplicates its issue names: a shop's
// products may all share one description, and naming them all is quadratic.
const duplicatesNamed = 5

func (a *seoAudit) duplicateIssues(order []string, groups map[string][]*PageRow, locale, key string) []SeoIssue {
	var out []SeoIssue
	for _, value := range order {
		group := groups[value]
		if len(group) < 2 {
			continue
		}
		for _, page := range group {
			var others []string
			for _, other := range group {
				if len(others) == duplicatesNamed {
					break
				}
				if other.ID != page.ID {
					others = append(others, a.label(other, locale))
				}
			}
			if rest := len(group) - 1 - len(others); rest > 0 {
				others = append(others, fmt.Sprintf("+%d", rest))
			}
			out = append(out, a.issue("warn", key, page, a.label(page, locale), locale, a.detail(key, "pages", strings.Join(others, ", "))))
		}
	}

	return out
}

// missingOgImages: one row per page, the og:image cascade is not per
// locale. A page that named an image keeps it, broken or not; with
// generation on, no other page misses one.
func (a *seoAudit) missingOgImages() []SeoIssue {
	var out []SeoIssue
	rc := a.c.newResolveContext(a.ctx, a.localesOf(a.def), now(a.ctx))
	for i := range a.pages {
		page := &a.pages[i]
		var image any = a.settings["seo.default_og_image"]
		if over := asString(page.Seo()["og_image"]); over != "" {
			image = over
		} else if ogGenerates(a.settings) {
			// A generated image stands in for every page without one.
			continue
		} else if page.Image != nil && *page.Image != "" {
			image = *page.Image
		}
		url := ""
		if image != nil && image != "" {
			if details, ok := rc.MediaDetails(image); ok {
				url = details.URL
			}
		}
		if strings.TrimSpace(url) == "" {
			out = append(out, a.issue("warn", "missing_og_image", page, a.label(page, a.def), "", a.detail("missing_og_image")))
		}
	}

	return out
}

func (a *seoAudit) noindexed() []SeoIssue {
	var out []SeoIssue
	for i := range a.pages {
		if page := &a.pages[i]; !page.IsIndexable {
			out = append(out, a.issue("warn", "noindex", page, a.label(page, a.def), "", a.detail("noindex")))
		}
	}

	return out
}

// seoSnapshot is a tbtop_seo_audit_snapshots row.
type seoSnapshot struct {
	CapturedOn      string `db:"captured_on"`
	PagesScanned    int64  `db:"pages_scanned"`
	PagesWithIssues int64  `db:"pages_with_issues"`
	FailCount       int64  `db:"fail_count"`
	WarnCount       int64  `db:"warn_count"`
}

func countFails(issues []SeoIssue) int {
	n := 0
	for _, i := range issues {
		if i.Severity == "fail" {
			n++
		}
	}

	return n
}

func pagesWithIssues(issues []SeoIssue) int {
	seen := map[int64]bool{}
	for _, i := range issues {
		seen[i.PageID] = true
	}

	return len(seen)
}

// writeSeoSnapshot upserts today's counters (issue counts by stable key).
func writeSeoSnapshot(ctx context.Context, issues []SeoIssue, scanned int) (seoSnapshot, error) {
	counts := map[string]int{}
	for _, i := range issues {
		counts[i.Key]++
	}
	raw, err := json.Marshal(counts)
	if err != nil {
		return seoSnapshot{}, err
	}
	fails := countFails(issues)
	snap := seoSnapshot{
		CapturedOn: now(ctx).In(admin.Timezone(ctx)).Format(time.DateOnly), PagesScanned: int64(scanned),
		PagesWithIssues: int64(pagesWithIssues(issues)), FailCount: int64(fails), WarnCount: int64(len(issues) - fails),
	}
	at := now(ctx)
	values := db.Values{
		"pages_scanned": snap.PagesScanned, "pages_with_issues": snap.PagesWithIssues,
		"fail_count": snap.FailCount, "warn_count": snap.WarnCount, "issue_counts": string(raw), "updated_at": at,
	}
	n, err := db.Table(tableSeoSnapshots).WhereEq("captured_on", snap.CapturedOn).Update(ctx, values)
	if err != nil || n > 0 {
		return snap, err
	}
	values["captured_on"], values["created_at"] = snap.CapturedOn, at

	return snap, db.Table(tableSeoSnapshots).Insert(ctx, values)
}

// seoSnapshots are the snapshots since a day, oldest first.
func seoSnapshots(ctx context.Context, since string, limit int) ([]seoSnapshot, error) {
	q := db.Table(tableSeoSnapshots).Select("captured_on", "pages_scanned", "pages_with_issues", "fail_count", "warn_count")
	if since != "" {
		q = q.WhereGe("captured_on", since)
	}
	rows, err := q.OrderByDesc("captured_on").Limit(limit).Get[seoSnapshot](ctx)
	slices.Reverse(rows)
	for i := range rows {
		// A date column may come back as a timestamp.
		if len(rows[i].CapturedOn) > 10 {
			rows[i].CapturedOn = rows[i].CapturedOn[:10]
		}
	}

	return rows, err
}

func createSeoSnapshots(ctx context.Context) error {
	return createIfMissing(ctx, tableSeoSnapshots, func(t *schema.Blueprint) {
		t.ID()
		t.Date("captured_on").Unique()
		t.Integer("pages_scanned").Unsigned()
		t.Integer("pages_with_issues").Unsigned()
		t.Integer("fail_count").Unsigned()
		t.Integer("warn_count").Unsigned()
		t.JSON("issue_counts")
		t.Timestamps()
	})
}

type seoSnapshotCommand struct{}

func (seoSnapshotCommand) Name() string { return "cms:seo:snapshot" }
func (seoSnapshotCommand) Description() string {
	return "Capture today's SEO audit snapshot (pages scanned, issue counts)."
}

func (seoSnapshotCommand) Run(ctx context.Context, out *console.Console) error {
	issues, scanned, err := From(ctx).SeoAudit(ctx, lang.Fallback)
	if err != nil {
		return err
	}
	snap, err := writeSeoSnapshot(ctx, issues, scanned)
	if err != nil {
		return err
	}
	out.Info(fmt.Sprintf("SEO snapshot for %s: %d pages scanned, %d fail(s), %d warning(s).", snap.CapturedOn, scanned, snap.FailCount, snap.WarnCount))

	return nil
}
