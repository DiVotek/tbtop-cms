package cms

import (
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* Settings → Site health: one row per health check, run again on every
load (the checks are cheap: file reads, a few settings, one probe write on
the media disk). No actions; cms:doctor is the same report for scripts. A
port of PHP SiteHealthPage, its rows served from memory as PHP serves them
from a throwaway sqlite table. */

func (c *CMS) siteHealthPage() *admin.Page {
	return &admin.Page{
		Path: "cms/site-health", Name: "cms.site-health", Title: "Site health", TitleFn: trFn("health.title"), SubtitleFn: trFn("health.subtitle"),
		Nav:  &admin.NavEntry{Label: "Site health", LabelFn: navFn("nav.items.site_health"), Group: "Settings", Icon: "heart-pulse", Order: 50},
		View: c.siteHealthView,
	}
}

func (c *CMS) siteHealthView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	t := func(key string) string { return tr(ctx.Ctx, "health."+key) }
	results, err := c.Health(ctx, ui(ctx.Ctx))
	if err != nil {
		return nil, err
	}
	// PHP's defaultSort('check_id', 'asc').
	slices.SortFunc(results, func(a, b HealthResult) int { return strings.Compare(a.ID, b.ID) })
	rows := make([]admin.Row, 0, len(results))
	for i, r := range results {
		var hint any
		if r.Hint != "" {
			hint = r.Hint
		}
		rows = append(rows, admin.Row{
			"id": i + 1, "check_id": r.ID, "status": string(r.Status), "label": r.Label, "message": r.Message, "hint": hint,
		})
	}
	status := func(v any) any {
		switch v {
		case string(HealthWarning), string(HealthError):
			return t("statuses." + v.(string))
		}

		return t("statuses.ok")
	}
	table := s.Table("siteHealth").
		Driver(rowsDriver{}).
		Query(func(*admin.Ctx) (any, error) { return rows, nil }).
		Columns(
			admin.Col("status").Label(t("columns.status")).
				FormatUsing(func(v any, _ admin.Row) any { return status(v) }).
				Badge(admin.Badges{
					t("statuses.ok"):      {Color: admin.ColorSuccess},
					t("statuses.warning"): {Color: admin.ColorWarning},
					t("statuses.error"):   {Color: admin.ColorDanger},
				}),
			admin.Col("label").Label(t("columns.check")).Emphasized(),
			admin.Col("message").Label(t("columns.message")).Wrap(),
			admin.Col("hint").Label(t("columns.hint")).Muted().Wrap(),
		).
		Toolbar(false).
		Paginate(25, 25)

	return s.Stack(table), nil
}
