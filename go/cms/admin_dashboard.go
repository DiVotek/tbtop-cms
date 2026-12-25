package cms

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* The dashboard: the alerts, four stat cards with a 14-day sparkline, the submissions
charts, the recently updated pages and latest submissions, and the System
section. It is the panel's home when the host has none. */

// trendDays is the stat cards' sparkline span.
const trendDays = 14

// chartPeriods are the submissions chart's spans in days; the second is the default.
var chartPeriods = []int{7, 30, 90}

// dashboardPath is the dashboard under the panel prefix (/admin/dashboard).
const dashboardPath = "dashboard"

// dashboardPage is "cms.dashboard". Its keys, for a host's panel.Modify: the
// rows alerts (dashboard_alerts.go), stats, charts (only for a user who may read the inbox), recent and the
// section system; a host puts its own tiles first with View.Prepend.
func (c *CMS) dashboardPage() *admin.Page {
	return &admin.Page{
		Path: dashboardPath, Name: "cms.dashboard", Title: "Dashboard", TitleFn: trFn("dashboard.title"),
		SubtitleFn: trFn("dashboard.welcome"),
		Breadcrumbs: func(ctx *admin.PageCtx) []admin.Crumb {
			return []admin.Crumb{{Label: tr(ctx.Ctx, "dashboard.title")}}
		},
		HeaderActions: func(s *admin.S, ctx *admin.PageCtx) []admin.Node {
			return []admin.Node{
				s.Action("dashboardNewPage").Label(tr(ctx.Ctx, "dashboard.actions.new_page")).Color(admin.ColorPrimary).URL(ctx.URL("cms.pages")),
			}
		},
		View: c.dashboardView,
	}
}

func (c *CMS) dashboardView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	inbox := c.mayReadInbox(ctx.Ctx)
	stats, err := c.dashboardStats(s, ctx.Ctx, inbox)
	if err != nil {
		return nil, err
	}
	rows := []admin.Node{c.alertsRow(s, ctx), s.Grid(admin.Breakpoints{SM: 1, MD: 2, LG: 4}, stats...).Gap(4).Key("stats")}
	recent := []admin.Node{c.recentPagesCard(s, ctx.Ctx)}
	if inbox {
		rows = append(rows, s.Grid(admin.Breakpoints{SM: 1, LG: 2}, c.leadsChart(s, ctx.Ctx), c.submissionsChart(s, ctx.Ctx)).Gap(4).Key("charts"))
		recent = append(recent, c.latestSubmissionsCard(s, ctx.Ctx))
	}
	rows = append(rows, s.Grid(admin.Breakpoints{SM: 1, LG: 2}, recent...).Gap(4).Key("recent"))

	return s.Stack(append(rows,
		s.Section(
			s.Grid(admin.Breakpoints{SM: 1, LG: 3}, c.systemMetrics(s, ctx.Ctx)...).Gap(4),
			s.Grid(admin.Breakpoints{SM: 1, LG: 2}, c.versionsCard(s, ctx.Ctx), c.infrastructureCard(s, ctx.Ctx)).Gap(4),
		).Title(tr(ctx.Ctx, "dashboard.system.title")).Key("system"),
	)...).Gap(6), nil
}

// dashboardStats are the stat cards; the submissions card only with inbox.
func (c *CMS) dashboardStats(s *admin.S, ctx *admin.Ctx, inbox bool) ([]admin.Node, error) {
	t := func(key string, pairs ...string) string { return tr(ctx, key, pairs...) }
	statuses, err := countBy(ctx, db.Table(tablePages).WhereNull("deleted_at"), "status")
	if err != nil {
		return nil, err
	}
	published, draft := statuses["published"], statuses["draft"]
	pageTrend, err := dailyCounts(ctx, db.Table(tablePages).WhereNull("deleted_at"))
	if err != nil {
		return nil, err
	}
	pages := s.Stat(t("dashboard.stats.pages")).Value(published+draft).Icon("file-text").Sparkline(pageTrend, "bottom").
		Description(t("dashboard.stats.pages_description", "published", strconv.Itoa(published), "draft", strconv.Itoa(draft)))

	cards := []admin.Node{pages}
	if inbox {
		leads, err := c.leadsStat(s, ctx)
		if err != nil {
			return nil, err
		}
		cards = append(cards, leads)
	}

	media, err := c.mediaStat(s, ctx)
	if err != nil {
		return nil, err
	}
	layouts, err := db.Table(tableLayouts).Count(ctx)
	if err != nil {
		return nil, err
	}
	layoutTrend, err := dailyCounts(ctx, db.Table(tableLayouts))
	if err != nil {
		return nil, err
	}
	layoutCard := s.Stat(t("dashboard.stats.layouts")).Value(layouts).Icon("layout-template").Sparkline(layoutTrend, "bottom").
		Description(t("dashboard.stats.layouts_description", "layouts", strconv.Itoa(layouts)))

	return append(cards, media, layoutCard), nil
}

// leadsStat counts the new submissions, warning while there are any.
func (c *CMS) leadsStat(s *admin.S, ctx *admin.Ctx) (admin.Node, error) {
	t := func(key string, pairs ...string) string { return tr(ctx, key, pairs...) }
	fresh, err := db.Table(tableSubmissions).WhereEq("lead_status", string(LeadNew)).Count(ctx)
	if err != nil {
		return nil, err
	}
	leadTrend, err := dailyCounts(ctx, db.Table(tableSubmissions))
	if err != nil {
		return nil, err
	}
	leads := s.Stat(t("dashboard.stats.submissions_new")).Value(fresh).Icon("inbox").Sparkline(leadTrend, "bottom").
		URL(ctx.URL("cms.submissions"))
	if fresh > 0 {
		leads = leads.Description(t("dashboard.stats.submissions_needs_review")).Color(admin.ColorWarning)
	}

	return leads, nil
}

// mediaStat counts the media library; zero when the host has no media table.
func (c *CMS) mediaStat(s *admin.S, ctx *admin.Ctx) (admin.Node, error) {
	var count int
	var size int64
	trend := make([]float64, trendDays)
	if ok, err := hasTable(ctx, tableMedia); err != nil {
		return nil, err
	} else if ok {
		if count, err = db.Table(tableMedia).Count(ctx); err != nil {
			return nil, err
		}
		if size, err = db.Table(tableMedia).Sum[int64](ctx, "size"); err != nil {
			return nil, err
		}
		if trend, err = dailyCounts(ctx, db.Table(tableMedia)); err != nil {
			return nil, err
		}
	}

	return s.Stat(tr(ctx, "dashboard.stats.media")).Value(count).Icon("image").Sparkline(trend, "bottom").
		Description(tr(ctx, "dashboard.stats.media_description", "size", fileSize(size))), nil
}

// countBy counts q's rows by their value of column.
func countBy(ctx context.Context, q *db.Query, column string) (map[string]int, error) {
	type count struct {
		Value string `db:"value"`
		N     int    `db:"n"`
	}
	rows, err := q.Select(column + " as value").SelectRaw("count(*) as n").GroupBy(column).Get[count](ctx)
	out := make(map[string]int, len(rows))
	for _, r := range rows {
		out[r.Value] = r.N
	}

	return out, err
}

// dailyCounts are q's rows created on each of the last trendDays days, oldest first.
func dailyCounts(ctx context.Context, q *db.Query) ([]float64, error) {
	days, err := countByDay(ctx, q, trendDays)
	out := make([]float64, len(days))
	for i, d := range days {
		out[i] = float64(d.count)
	}

	return out, err
}

type dayCount struct {
	date  string
	count int
}

// countByDay counts q's rows by the day, in the app's zone, they were created
// on, for the last n days including today.
func countByDay(ctx context.Context, q *db.Query, n int) ([]dayCount, error) {
	tz := admin.Timezone(ctx)
	today := now(ctx).In(tz)
	since := time.Date(today.Year(), today.Month(), today.Day()-(n-1), 0, 0, 0, 0, tz)
	stamps, err := q.WhereGe("created_at", since.UTC()).Pluck[time.Time](ctx, "created_at")
	if err != nil {
		return nil, err
	}
	byDay := map[string]int{}
	for _, at := range stamps {
		byDay[at.In(tz).Format(time.DateOnly)]++
	}
	out := make([]dayCount, n)
	for i := range n {
		date := since.AddDate(0, 0, i).Format(time.DateOnly)
		out[i] = dayCount{date: date, count: byDay[date]}
	}

	return out, nil
}

func (c *CMS) leadsChart(s *admin.S, ctx *admin.Ctx) admin.Node {
	return s.Chart("leads-by-status", "donut").Set("title", tr(ctx, "dashboard.charts.leads_by_status")).
		NameKey("label").Series(map[string]any{"dataKey": "value"}).
		Query(func(actx *admin.Ctx, _ map[string]any) ([]map[string]any, error) {
			counts, err := countBy(actx, db.Table(tableSubmissions), "lead_status")
			if err != nil {
				return nil, err
			}
			out := make([]map[string]any, 0, len(LeadStatuses))
			for _, st := range LeadStatuses {
				out = append(out, map[string]any{"label": tr(actx, "dashboard.lead_status."+string(st)), "value": counts[string(st)]})
			}

			return out, nil
		})
}

func (c *CMS) submissionsChart(s *admin.S, ctx *admin.Ctx) admin.Node {
	options := make([]admin.Choice, 0, len(chartPeriods))
	for _, days := range chartPeriods {
		options = append(options, admin.Opt(strconv.Itoa(days), tr(ctx, fmt.Sprintf("dashboard.charts.period_%d", days))))
	}

	return s.Chart("submissions-daily", "area").Set("title", tr(ctx, "dashboard.charts.submissions_daily")).
		XKey("date").Series(map[string]any{"dataKey": "value", "label": tr(ctx, "dashboard.charts.series_submissions")}).
		Params(s.Select("period").Label(tr(ctx, "dashboard.charts.period")).Default(strconv.Itoa(chartPeriods[1])).Options(options...)).
		Query(func(actx *admin.Ctx, params map[string]any) ([]map[string]any, error) {
			days, _ := strconv.Atoi(asString(params["period"]))
			if days != chartPeriods[0] && days != chartPeriods[2] {
				days = chartPeriods[1]
			}
			counts, err := countByDay(actx, db.Table(tableSubmissions), days)
			out := make([]map[string]any, len(counts))
			for i, d := range counts {
				out[i] = map[string]any{"date": d.date, "value": d.count}
			}

			return out, err
		})
}

// recentLimit is how many rows the recent cards list.
const recentLimit = 5

func (c *CMS) recentPagesCard(s *admin.S, ctx *admin.Ctx) admin.Node {
	list := s.List("dashboardRecentPages").Items(func(actx *admin.Ctx) ([]*admin.ListItem, error) {
		rows, err := pagesQuery().OrderByDesc("updated_at").Limit(recentLimit).Get[PageRow](actx)
		if err != nil {
			return nil, err
		}
		at := now(actx)
		items := make([]*admin.ListItem, 0, len(rows))
		for i := range rows {
			color := admin.ColorMuted
			if displayState(&rows[i], at) == "published" {
				color = admin.ColorSuccess
			}
			items = append(items, s.ListItem(rows[i].NameIn(ui(actx))).Meta(ago(actx, rows[i].UpdatedAt, at)).Color(color).
				URL(actx.URL("cms.pages.edit", rows[i].ID)))
		}

		return items, nil
	})

	return s.Section(list).Title(tr(ctx, "dashboard.recent.pages_title")).Variant("card").
		Actions(s.Action("dashboardOpenPages").Label(tr(ctx, "dashboard.recent.open_pages")).URL(ctx.URL("cms.pages")).Link().Size(admin.SizeSm))
}

func (c *CMS) latestSubmissionsCard(s *admin.S, ctx *admin.Ctx) admin.Node {
	colors := map[LeadStatus]admin.Color{LeadNew: admin.ColorDanger, LeadProcessed: admin.ColorSuccess, LeadRead: admin.ColorMuted, LeadDiscarded: admin.ColorMuted}
	list := s.List("dashboardLatestSubmissions").Items(func(actx *admin.Ctx) ([]*admin.ListItem, error) {
		rows, err := db.Table(tableSubmissions).OrderByDesc("created_at").OrderByDesc("id").Limit(recentLimit).Get[SubmissionRow](actx)
		if err != nil {
			return nil, err
		}
		at := now(actx)
		items := make([]*admin.ListItem, 0, len(rows))
		for i := range rows {
			title := LeadLabel(rows[i].Payload())
			if title == "" {
				title = rows[i].Kind
			}
			color, ok := colors[rows[i].LeadStatus]
			if !ok {
				color = admin.ColorMuted
			}
			items = append(items, s.ListItem(title).Meta(rows[i].Kind+" · "+ago(actx, rows[i].CreatedAt, at)).Color(color).
				URL(actx.URL("cms.submissions.show", rows[i].ID)))
		}

		return items, nil
	})

	return s.Section(list).Title(tr(ctx, "dashboard.recent.submissions_title")).Variant("card").
		Actions(s.Action("dashboardOpenSubmissions").Label(tr(ctx, "dashboard.recent.open_submissions")).URL(ctx.URL("cms.submissions")).Link().Size(admin.SizeSm))
}

// ago is Carbon's diffForHumans for a past time ("5 minutes ago"), "" for none.
func ago(ctx *admin.Ctx, at *time.Time, current time.Time) string {
	if at == nil {
		return ""
	}
	d := current.Sub(*at)
	if d < 0 {
		d = 0
	}
	steps := []struct {
		unit string
		size time.Duration
	}{
		{"years", 365 * 24 * time.Hour}, {"months", 30 * 24 * time.Hour}, {"weeks", 7 * 24 * time.Hour},
		{"days", 24 * time.Hour}, {"hours", time.Hour}, {"minutes", time.Minute},
	}
	for _, step := range steps {
		if n := int(d / step.size); n >= 1 {
			return choice(ctx, "dashboard.port.ago_"+step.unit, n)
		}
	}

	return choice(ctx, "dashboard.port.ago_seconds", max(1, int(d/time.Second)))
}

// fileSize is Laravel's Number::fileSize: 1024-based, no decimals.
func fileSize(bytes int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	value := float64(bytes)
	i := 0
	for value >= 1024 && i < len(units)-1 {
		value /= 1024
		i++
	}

	return fmt.Sprintf("%.0f %s", value, units[i])
}
