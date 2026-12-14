package cms

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* Content → SEO report: an Overview tab (summary, four counters with their last
30 days, issues by severity and type, 90 days of history) and a Details tab (a
collapsible list of issues per page, failing pages first, the worst 100). Every load runs the
audit and upserts today's snapshot. */

func (c *CMS) seoReportPage() *admin.Page {
	return &admin.Page{
		Path: "cms/seo-report", Name: "cms.seo-report", Title: "SEO report", TitleFn: trFn("seo_report.title"), SubtitleFn: trFn("seo_report.subtitle"),
		Nav:  &admin.NavEntry{Label: "SEO report", LabelFn: navFn("nav.items.seo_report"), Group: "Content", Icon: "search-check", Order: 40},
		View: c.seoReportView,
	}
}

func (c *CMS) seoReportView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	issues, scanned, err := c.SeoAudit(ctx, ui(ctx.Ctx))
	if err != nil {
		return nil, err
	}
	if _, err := writeSeoSnapshot(ctx, issues, scanned); err != nil {
		return nil, err
	}
	overview, err := c.seoOverview(s, ctx.Ctx, issues, scanned)
	if err != nil {
		return nil, err
	}

	return s.Tabs(
		s.Tab(tr(ctx.Ctx, "seo_report.tabs.overview")).Children(overview),
		s.Tab(tr(ctx.Ctx, "seo_report.tabs.details")).Children(seoDetails(s, ctx.Ctx, issues)),
	), nil
}

func (c *CMS) seoOverview(s *admin.S, ctx *admin.Ctx, issues []SeoIssue, scanned int) (admin.Node, error) {
	t := func(key string) string { return tr(ctx, "seo_report."+key) }
	fails := countFails(issues)
	stats := []*admin.StatBuilder{
		s.Stat(t("stats.pages_scanned")).Value(scanned),
		s.Stat(t("stats.pages_with_issues")).Value(pagesWithIssues(issues)),
		s.Stat(t("severities.fail")).Value(fails),
		s.Stat(t("severities.warn")).Value(len(issues) - fails),
	}
	// A trend needs two points; the latest 30 snapshots, oldest first.
	recent, err := seoSnapshots(ctx, "", 30)
	if err != nil {
		return nil, err
	}
	if len(recent) >= 2 {
		pick := []func(seoSnapshot) int64{
			func(r seoSnapshot) int64 { return r.PagesScanned }, func(r seoSnapshot) int64 { return r.PagesWithIssues },
			func(r seoSnapshot) int64 { return r.FailCount }, func(r seoSnapshot) int64 { return r.WarnCount },
		}
		for i, stat := range stats {
			line := make([]float64, len(recent))
			for j, r := range recent {
				line[j] = float64(pick[i](r))
			}
			stat.Sparkline(line)
		}
	}
	cards := make([]admin.Node, len(stats))
	for i, stat := range stats {
		cards[i] = stat
	}

	return s.Stack(
		seoSummary(s, ctx, issues),
		s.Grid(admin.Cols(4), cards...),
		s.Grid(admin.Cols(2), seoSeverityChart(s, ctx, issues), seoTypeChart(s, ctx, issues)),
		seoHistoryChart(s, ctx),
		muted(s, t("charts.history_caption")),
	), nil
}

func seoSummary(s *admin.S, ctx *admin.Ctx, issues []SeoIssue) admin.Node {
	if len(issues) == 0 {
		return s.DisplayAlert(tr(ctx, "seo_report.summary.clean")).Color(admin.ColorSuccess)
	}
	color := admin.ColorWarning
	if countFails(issues) > 0 {
		color = admin.ColorDanger
	}

	return s.DisplayAlert(tr(ctx, "seo_report.summary.problems",
		"count", strconv.Itoa(len(issues)), "pages", strconv.Itoa(pagesWithIssues(issues)))).Color(color)
}

func seoSeverityChart(s *admin.S, ctx *admin.Ctx, issues []SeoIssue) admin.Node {
	fails := countFails(issues)
	rows := []map[string]any{
		{"label": tr(ctx, "seo_report.severities.fail"), "value": fails},
		{"label": tr(ctx, "seo_report.severities.warn"), "value": len(issues) - fails},
	}

	return s.Chart("seo-report-by-severity", "donut").Set("title", tr(ctx, "seo_report.charts.by_severity")).
		NameKey("label").Series(map[string]any{"dataKey": "value"}).
		Query(func(*admin.Ctx, map[string]any) ([]map[string]any, error) { return rows, nil })
}

// seoTypeChart counts the issues per type, most first (ties keep their
// first-seen order).
func seoTypeChart(s *admin.S, ctx *admin.Ctx, issues []SeoIssue) admin.Node {
	counts := map[string]int{}
	var order []string
	for _, i := range issues {
		if counts[i.Label] == 0 {
			order = append(order, i.Label)
		}
		counts[i.Label]++
	}
	slices.SortStableFunc(order, func(a, b string) int { return counts[b] - counts[a] })
	rows := make([]map[string]any, 0, len(order))
	for _, label := range order {
		rows = append(rows, map[string]any{"label": label, "value": counts[label]})
	}

	return s.Chart("seo-report-by-issue-type", "bar").Set("title", tr(ctx, "seo_report.charts.by_issue_type")).
		XKey("label").Series(map[string]any{"dataKey": "value", "label": tr(ctx, "seo_report.charts.issue_count")}).
		Query(func(*admin.Ctx, map[string]any) ([]map[string]any, error) { return rows, nil })
}

func seoHistoryChart(s *admin.S, ctx *admin.Ctx) admin.Node {
	t := func(key string) string { return tr(ctx, "seo_report."+key) }

	return s.Chart("seo-report-history", "line").Set("title", t("charts.history")).XKey("date").
		Series(
			map[string]any{"dataKey": "fail_count", "label": t("severities.fail")},
			map[string]any{"dataKey": "warn_count", "label": t("severities.warn")},
			map[string]any{"dataKey": "pages_with_issues", "label": t("stats.pages_with_issues")},
		).
		Query(func(actx *admin.Ctx, _ map[string]any) ([]map[string]any, error) {
			since := now(actx).In(zone(actx.Timezone)).AddDate(0, 0, -89).Format(time.DateOnly)
			rows, err := seoSnapshots(actx, since, 1000)
			out := make([]map[string]any, len(rows))
			for i, r := range rows {
				out[i] = map[string]any{"date": r.CapturedOn, "fail_count": r.FailCount, "warn_count": r.WarnCount, "pages_with_issues": r.PagesWithIssues}
			}

			return out, err
		})
}

// seoDetailPages is how many pages the Details tab lists.
const seoDetailPages = 100

// seoDetails: a collapsible per page, failing pages first, then the pages
// with the most issues.
func seoDetails(s *admin.S, ctx *admin.Ctx, issues []SeoIssue) admin.Node {
	if len(issues) == 0 {
		return s.Stack(s.DisplayAlert(tr(ctx, "seo_report.empty.description")).Title(tr(ctx, "seo_report.empty.title")).Color(admin.ColorSuccess))
	}
	groups := map[int64][]SeoIssue{}
	var order []int64
	for _, i := range issues {
		if groups[i.PageID] == nil {
			order = append(order, i.PageID)
		}
		groups[i.PageID] = append(groups[i.PageID], i)
	}
	slices.SortStableFunc(order, func(a, b int64) int {
		aFail, bFail := countFails(groups[a]) > 0, countFails(groups[b]) > 0
		if aFail != bFail {
			if aFail {
				return -1
			}

			return 1
		}

		return len(groups[b]) - len(groups[a])
	})
	nodes := make([]admin.Node, 0, seoDetailPages+1)
	if total := len(order); total > seoDetailPages {
		order = order[:seoDetailPages]
		nodes = append(nodes, muted(s, tr(ctx, "seo_report.port.worst_pages", "shown", strconv.Itoa(seoDetailPages), "total", strconv.Itoa(total))))
	}
	for _, id := range order {
		nodes = append(nodes, seoPageGroup(s, ctx, id, groups[id]))
	}

	return s.Stack(nodes...)
}

func seoPageGroup(s *admin.S, ctx *admin.Ctx, id int64, issues []SeoIssue) admin.Node {
	fails := countFails(issues)
	parts := []string{issues[0].Page}
	if fails > 0 {
		parts = append(parts, choice(ctx, "seo_report.page_group.fail_count", fails))
	}
	if warns := len(issues) - fails; warns > 0 {
		parts = append(parts, choice(ctx, "seo_report.page_group.warn_count", warns))
	}
	list := s.List(fmt.Sprintf("page-issues-%d", id)).Items(func(*admin.Ctx) ([]*admin.ListItem, error) {
		items := make([]*admin.ListItem, 0, len(issues))
		for _, i := range issues {
			meta := i.Detail
			if i.Locale != "" {
				meta += " (" + i.Locale + ")"
			}
			color := admin.ColorWarning
			if i.Severity == "fail" {
				color = admin.ColorDanger
			}
			items = append(items, s.ListItem(i.Label).Meta(meta).Color(color))
		}

		return items, nil
	})

	return s.Collapsible(strings.Join(parts, " · "), list).Collapsed()
}
