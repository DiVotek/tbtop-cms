package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/web"
)

/* The dashboard's alerts, on top: only what is wrong, for staff who may open
the site's health. Each alert can be closed for the rest of the session; it
comes back only when its problem changes (a new failed job, a new 404, a
check whose outcome changed): the session keeps each closed alert's
fingerprint. Nothing wrong shows nothing. */

const (
	// sessionDismissed is the session's closed alerts: id → fingerprint.
	sessionDismissed = "tbtop-cms.dashboard.dismissed"
	// alertWindow is how far back failures and new 404s count.
	alertWindow = 24 * time.Hour
	// queueStuck is how long a job may wait before the queue counts as stopped.
	queueStuck = 10 * time.Minute
	// healthKeep is how long the alerts reuse the health checks' outcome: they
	// write a probe to the media disk and scan the blocks, too much for every
	// dashboard render. Site health itself always runs them.
	healthKeep = 2 * time.Minute
)

// dashAlert is one problem: its id, what makes it new, its tint and texts.
type dashAlert struct {
	id, fingerprint string
	color           admin.Color
	title, message  string
}

func (c *CMS) mayReadHealth(ctx *admin.Ctx) bool { return !c.cfg.Roles || allows(ctx, AbilitySettings) }

// alertsRow is the alerts still open in this session, keyed "alerts" for a
// host's panel.Modify; empty when nothing is wrong or all are closed.
func (c *CMS) alertsRow(s *admin.S, ctx *admin.PageCtx) admin.Node {
	var nodes []admin.Node
	if c.mayReadHealth(ctx.Ctx) {
		closed := dismissed(ctx.Request)
		for _, a := range c.dashAlerts(ctx, ctx.Ctx) {
			if closed[a.id] == a.fingerprint {
				continue
			}
			nodes = append(nodes, s.Section(s.DisplayAlert(a.message).Title(a.title).Color(a.color)).
				Actions(s.Action("dashboardDismiss-"+a.id).Label(tr(ctx.Ctx, "dashboard.alerts.dismiss")).Icon("x").
					Link().Size(admin.SizeSm).Handle(c.dismissAlert(a.id))))
		}
	}

	return s.Stack(nodes...).Gap(2).Key("alerts")
}

// dismissAlert closes id at its current fingerprint for the session.
func (c *CMS) dismissAlert(id string) admin.ActionHandler {
	return func(actx *admin.ActionCtx) (admin.Outcome, error) {
		closed := dismissed(actx.Request)
		for _, a := range c.dashAlerts(actx, actx.Ctx) {
			if a.id == id {
				closed[id] = a.fingerprint
			}
		}
		if actx.Request != nil && actx.Request.HasSession() {
			raw, err := json.Marshal(closed)
			if err != nil {
				return nil, err
			}
			actx.Request.Session().Put(sessionDismissed, string(raw))
		}

		return admin.NewEffects().Redirect(actx.URL("cms.dashboard")), nil
	}
}

func dismissed(r *web.Request) map[string]string {
	out := map[string]string{}
	if r == nil || !r.HasSession() {
		return out
	}
	if raw, ok := r.Session().Get(sessionDismissed).(string); ok {
		_ = json.Unmarshal([]byte(raw), &out)
	}

	return out
}

// dashAlerts are the problems now, in the order they show. A source that
// fails (a host that has not migrated its table, a health check that errors)
// is reported and left out: one broken source never takes the dashboard down.
func (c *CMS) dashAlerts(ctx context.Context, actx *admin.Ctx) []dashAlert {
	var out []dashAlert
	t := func(key string, pairs ...string) string { return tr(actx, "dashboard.alerts."+key, pairs...) }
	for _, r := range c.alertHealth(ctx, actx.Locale) {
		color := admin.ColorWarning
		switch r.Status {
		case HealthOK:
			continue
		case HealthError:
			color = admin.ColorDanger
		}
		message := r.Message
		if r.Hint != "" {
			message += " " + r.Hint
		}
		out = append(out, dashAlert{id: "health-" + r.ID, fingerprint: string(r.Status) + ":" + r.Message, color: color, title: r.Label, message: message})
	}
	since := now(ctx).Add(-alertWindow)
	sources := []struct {
		id, table string
		color     admin.Color
		q         func() *db.Query
		newest    string
	}{
		{"failed_jobs", "failed_jobs", admin.ColorDanger, func() *db.Query { return db.Table("failed_jobs").WhereGe("failed_at", since) }, "id"},
		{"queue_stuck", "jobs", admin.ColorDanger, func() *db.Query {
			return db.Table("jobs").WhereNull("reserved_at").WhereLt("available_at", now(ctx).Add(-queueStuck).Unix())
		}, "id"},
		{"submissions_failed", tableSubmissions, admin.ColorWarning, func() *db.Query {
			return db.Table(tableSubmissions).WhereEq("status", string(SubmissionFailed))
		}, "id"},
		{"telegram_blocked", tableTelegramLinks, admin.ColorWarning, func() *db.Query { return db.Table(tableTelegramLinks).WhereNotNull("blocked_at") }, "blocked_at"},
		{"not_found", tableNotFound, admin.ColorWarning, func() *db.Query {
			return db.Table(tableNotFound).WhereEq("is_ignored", false).WhereGe("first_seen_at", since)
		}, "id"},
	}
	for _, src := range sources {
		count, last, err := countAndNewest(ctx, src.table, src.q, src.newest)
		if err != nil {
			report(ctx, err, "dashboard alert", "alert", src.id)

			continue
		}
		if count == 0 {
			continue
		}
		out = append(out, dashAlert{id: src.id, fingerprint: fmt.Sprint(last), color: src.color, title: t(src.id + ".title"),
			message: t(src.id+".message", "count", strconv.Itoa(count))})
	}

	return out
}

// countAndNewest is q's row count and its newest value of column; zero when
// table does not exist.
func countAndNewest(ctx context.Context, table string, q func() *db.Query, column string) (int, any, error) {
	if ok, err := hasTable(ctx, table); err != nil || !ok {
		return 0, nil, err
	}
	count, err := q().Count(ctx)
	if err != nil || count == 0 {
		return 0, nil, err
	}
	last, err := q().Max[any](ctx, column)

	return count, last, err
}

// alertHealth is the health checks' outcome in locale, kept healthKeep. A
// failed run is reported and its partial outcome shown, not kept.
func (c *CMS) alertHealth(ctx context.Context, locale string) []HealthResult {
	key := "tbtop-cms.dashboard.health:" + locale
	if kept, ok, err := cache.Get[[]HealthResult](ctx, key); err == nil && ok {
		return kept
	}
	results, err := c.Health(ctx, locale)
	if err != nil {
		report(ctx, err, "dashboard alerts: health")

		return results
	}
	if err := cache.Put(ctx, key, results, healthKeep); err != nil {
		report(ctx, err, "dashboard alerts: keeping health")
	}

	return results
}
