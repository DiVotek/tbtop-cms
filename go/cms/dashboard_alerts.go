package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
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
func (c *CMS) alertsRow(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	var nodes []admin.Node
	if c.mayReadHealth(ctx.Ctx) {
		alerts, err := c.dashAlerts(ctx, ctx.Ctx)
		if err != nil {
			return nil, err
		}
		closed := dismissed(ctx.Request)
		for _, a := range alerts {
			if closed[a.id] == a.fingerprint {
				continue
			}
			nodes = append(nodes, s.Section(s.DisplayAlert(a.message).Title(a.title).Color(a.color)).
				Actions(s.Action("dashboardDismiss-"+a.id).Label(tr(ctx.Ctx, "dashboard.alerts.dismiss")).Icon("x").
					Link().Size(admin.SizeSm).Handle(c.dismissAlert(a.id))))
		}
	}

	return s.Stack(nodes...).Gap(2).Key("alerts"), nil
}

// dismissAlert closes id at its current fingerprint for the session.
func (c *CMS) dismissAlert(id string) admin.ActionHandler {
	return func(actx *admin.ActionCtx) (admin.Outcome, error) {
		alerts, err := c.dashAlerts(actx, actx.Ctx)
		if err != nil {
			return nil, err
		}
		closed := dismissed(actx.Request)
		for _, a := range alerts {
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

// dashAlerts are the problems now, in the order they show.
func (c *CMS) dashAlerts(ctx context.Context, actx *admin.Ctx) ([]dashAlert, error) {
	var out []dashAlert
	t := func(key string, pairs ...string) string { return tr(actx, "dashboard.alerts."+key, pairs...) }
	results, err := c.Health(ctx, actx.Locale)
	if err != nil {
		return nil, err
	}
	for _, r := range results {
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
	add := func(id string, color admin.Color, q func() *db.Query, newest string) error {
		count, err := q().Count(ctx)
		if err != nil || count == 0 {
			return err
		}
		last, err := q().Max[any](ctx, newest)
		if err != nil {
			return err
		}
		n := strconv.Itoa(count)
		out = append(out, dashAlert{id: id, fingerprint: fmt.Sprint(last), color: color, title: t(id + ".title"), message: t(id+".message", "count", n)})

		return nil
	}
	if ok, err := hasTable(ctx, "failed_jobs"); err != nil {
		return nil, err
	} else if ok {
		if err := add("failed_jobs", admin.ColorDanger, func() *db.Query { return db.Table("failed_jobs").WhereGe("failed_at", since) }, "id"); err != nil {
			return nil, err
		}
	}
	if ok, err := hasTable(ctx, "jobs"); err != nil {
		return nil, err
	} else if ok {
		stuck := func() *db.Query {
			return db.Table("jobs").WhereNull("reserved_at").WhereLt("available_at", now(ctx).Add(-queueStuck).Unix())
		}
		if err := add("queue_stuck", admin.ColorDanger, stuck, "id"); err != nil {
			return nil, err
		}
	}
	checks := []struct {
		id     string
		q      func() *db.Query
		newest string
	}{
		{"submissions_failed", func() *db.Query { return db.Table(tableSubmissions).WhereEq("status", string(SubmissionFailed)) }, "id"},
		{"telegram_blocked", func() *db.Query { return db.Table(tableTelegramLinks).WhereNotNull("blocked_at") }, "blocked_at"},
		{"not_found", func() *db.Query {
			return db.Table(tableNotFound).WhereEq("is_ignored", false).WhereGe("first_seen_at", since)
		}, "id"},
	}
	for _, ch := range checks {
		if err := add(ch.id, admin.ColorWarning, ch.q, ch.newest); err != nil {
			return nil, err
		}
	}

	return out, nil
}
