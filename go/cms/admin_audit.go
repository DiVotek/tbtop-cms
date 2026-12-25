package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/DiVotek/tbtop-cms/go/activitylog"
	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* The audit log: every tbtop-cms activity, newest first, filtered by type,
subject, event, author and period, and a page per activity with its before,
after and context. */

const auditTable = "cms_audit"

// auditTypes are the subject types the log names, in the filter's order.
var auditTypes = []string{"page", "redirect", "language", "layout", "shared_block", "entry", "setting", "submission", "not_found", "user"}

// auditEvents are the events the log names, in the filter's order.
var auditEvents = []string{
	"created", "updated", "deleted", "restored", "force_deleted", "published", "unpublished", "duplicated",
	"revision_restored", "draft_discarded", "starter_blocks_applied", "default_changed", "status_changed", "delivery_retried",
	"comment_added", "password_changed", "access_granted", "access_revoked", "profile_updated", "ignored", "unignored",
}

func (c *CMS) auditLogPage() *admin.Page {
	return &admin.Page{
		Path: "cms/audit-log", Name: "cms.audit", Title: "Audit log", TitleFn: trFn("audit.title"), SubtitleFn: trFn("audit.subtitle"),
		Nav:  &admin.NavEntry{Label: "Audit log", LabelFn: navFn("nav.items.audit_log"), Group: "System", Icon: "history", Order: 20},
		View: c.auditLogView,
	}
}

// auditLabel names a subject type (group "types") or an event ("events"):
// the cms's own, else a host's AuditType's, else the value itself.
func (c *CMS) auditLabel(ctx *admin.Ctx, group, value string) string {
	if key := "audit." + group + "." + value; value != "" && tr(ctx, key) != key {
		return tr(ctx, key)
	}
	if label := c.hostAuditLabel(group, value, ctx.Locale); label != "" {
		return label
	}

	return value
}

func (c *CMS) auditChoices(ctx *admin.Ctx, group string, values []string) []admin.Choice {
	out := make([]admin.Choice, 0, len(values))
	for _, v := range values {
		out = append(out, admin.Opt(v, c.auditLabel(ctx, group, v)))
	}

	return out
}

func (c *CMS) auditLogView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	authors, err := c.auditAuthorChoices(ctx)
	if err != nil {
		return nil, err
	}
	table := s.Table(auditTable).
		Source(admin.TableSource{Table: activitylog.Table()}).
		Driver(auditDriver{c: c}).
		Query(func(*admin.Ctx) (any, error) { return db.Table(activitylog.Table()).WhereEq("log_name", auditLog), nil }).
		Columns(
			admin.Col("created_at").Label(tr(ctx.Ctx, "audit.columns.time")).Datetime().Sortable(),
			admin.Col("author").Label(tr(ctx.Ctx, "audit.columns.author")).Muted(),
			admin.Col("event").Label(tr(ctx.Ctx, "audit.columns.event")).
				FormatUsing(func(v any, _ admin.Row) any { return c.auditLabel(ctx.Ctx, "events", asString(v)) }),
			admin.Col("subject_type").Label(tr(ctx.Ctx, "audit.columns.type")).
				FormatUsing(func(v any, _ admin.Row) any { return c.auditLabel(ctx.Ctx, "types", asString(v)) }),
			admin.Col("subject").Label(tr(ctx.Ctx, "audit.columns.subject")).Emphasized(),
			admin.Col("changes").Label(tr(ctx.Ctx, "audit.columns.changes")),
		).
		Filters(
			s.Select("subject_type").Label(tr(ctx.Ctx, "audit.columns.type")).Options(c.auditChoices(ctx.Ctx, "types", c.auditTypeKeys())...),
			s.Text("subject_id").Label(tr(ctx.Ctx, "audit.filters.subject_id")),
			s.Select("event").Label(tr(ctx.Ctx, "audit.columns.event")).Options(c.auditChoices(ctx.Ctx, "events", c.auditEventKeys())...),
			s.Select("causer_id").Label(tr(ctx.Ctx, "audit.columns.author")).Options(authors...),
			s.Daterange("created_at").Label(tr(ctx.Ctx, "audit.filters.period")),
		).
		FiltersFormColumns(2).
		DefaultSort("created_at", admin.Desc).
		Paginate(25).
		RecordURL(func(row admin.Row) string { return ctx.URL("cms.audit.show", row["id"]) }).
		EmptyState(tr(ctx.Ctx, "audit.empty.title"), tr(ctx.Ctx, "audit.empty.description"), "history")

	return s.Stack(table), nil
}

// auditAuthorChoices are the cms admins and everyone the log names.
func (c *CMS) auditAuthorChoices(ctx context.Context) ([]admin.Choice, error) {
	admins, err := db.Table(tableProfiles).Pluck[string](ctx, "user_id")
	if err != nil {
		return nil, err
	}
	causers, err := db.Table(activitylog.Table()).WhereEq("log_name", auditLog).WhereNotNull("causer_id").Distinct().Pluck[string](ctx, "causer_id")
	if err != nil {
		return nil, err
	}
	ids := append(admins, causers...)
	names, err := c.authorNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := []admin.Choice{}
	seen := map[string]bool{}
	for _, id := range ids {
		if name, ok := names[id]; ok && !seen[id] {
			seen[id] = true
			out = append(out, admin.Opt(id, name))
		}
	}

	return out, nil
}

// auditDriver adds the author's name, the subject's label and the changed
// fields to each row.
type auditDriver struct {
	admin.SQLDriver
	c *CMS
}

func (d auditDriver) Rows(ctx *admin.Ctx, query any, window admin.Window) ([]admin.Row, error) {
	window.Select = nil
	rows, err := d.SQLDriver.Rows(ctx, query, window)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, asString(row["causer_id"]))
	}
	names, err := d.c.authorNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		row["author"] = names[asString(row["causer_id"])]
		props := jsonObject(row["properties"])
		row["subject"] = asString(props["subject_label"])
		fields := []string{}
		if list, ok := props["changed_fields"].([]any); ok {
			for _, f := range list {
				fields = append(fields, asString(f))
			}
		}
		row["changes"] = strings.Join(fields, ", ")
	}

	return rows, nil
}

// jsonObject is a JSON column read as an object, empty when it is not one.
func jsonObject(v any) map[string]any {
	out := map[string]any{}
	switch raw := v.(type) {
	case string:
		_ = json.Unmarshal([]byte(raw), &out)
	case []byte:
		_ = json.Unmarshal(raw, &out)
	case map[string]any:
		return raw
	}

	return out
}

func (c *CMS) auditActivityPage() *admin.Page {
	return &admin.Page{
		Path: "cms/audit-log/{activity}", Name: "cms.audit.show", Title: "Activity",
		TitleFn: func(ctx *admin.PageCtx) string {
			row, _ := c.activity(ctx)
			if row == nil {
				return tr(ctx.Ctx, "audit.title")
			}

			return c.auditLabel(ctx.Ctx, "events", derefString(row.Event))
		},
		Breadcrumbs: func(ctx *admin.PageCtx) []admin.Crumb {
			return []admin.Crumb{
				{Label: tr(ctx.Ctx, "nav.groups.settings")},
				{Label: tr(ctx.Ctx, "nav.items.audit_log"), URL: ctx.URL("cms.audit")},
				{Label: "#" + ctx.Params["activity"]},
			}
		},
		View: c.auditActivityView,
	}
}

// activityRow is one tbtop-cms activity.
type activityRow struct {
	ID               int64      `db:"id"`
	SubjectType      *string    `db:"subject_type"`
	Event            *string    `db:"event"`
	CauserID         *string    `db:"causer_id"`
	AttributeChanges *string    `db:"attribute_changes"`
	Properties       *string    `db:"properties"`
	CreatedAt        *time.Time `db:"created_at"`
}

func (c *CMS) activity(ctx *admin.PageCtx) (*activityRow, error) {
	id, ok := idParam(ctx, "activity")
	if !ok {
		return nil, nil
	}
	return firstRow[activityRow](ctx, db.Table(activitylog.Table()).
		Select("id", "subject_type", "event", "causer_id", "attribute_changes", "properties", "created_at").
		WhereEq("log_name", auditLog).WhereEq("id", id))
}

func (c *CMS) auditActivityView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	row, err := c.activity(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, notFoundError(tr(ctx.Ctx, "audit.empty.title"))
	}
	author := tr(ctx.Ctx, "audit.system")
	if id := derefString(row.CauserID); id != "" {
		author = c.userLabel(ctx, id)
	}
	at := ""
	if row.CreatedAt != nil {
		at = row.CreatedAt.In(zone(ctx.Timezone)).Format("02.01.2006 15:04:05")
	}
	props := jsonObject(derefString(row.Properties))
	changes := jsonObject(derefString(row.AttributeChanges))
	summary := s.Section(s.DisplayKeyValue(
		admin.KV(tr(ctx.Ctx, "audit.columns.time"), at),
		admin.KV(tr(ctx.Ctx, "audit.columns.author"), author),
		admin.KV(tr(ctx.Ctx, "audit.columns.event"), c.auditLabel(ctx.Ctx, "events", derefString(row.Event))),
		admin.KV(tr(ctx.Ctx, "audit.columns.type"), c.auditLabel(ctx.Ctx, "types", derefString(row.SubjectType))),
		admin.KV(tr(ctx.Ctx, "audit.columns.subject"), asString(props["subject_label"])),
	)).Title(tr(ctx.Ctx, "audit.detail.summary")).Variant("card")

	return s.Stack(
		summary,
		auditValues(s, ctx.Ctx, "audit.detail.before", changes["old"]),
		auditValues(s, ctx.Ctx, "audit.detail.after", changes["attributes"]),
		auditValues(s, ctx.Ctx, "audit.detail.context", props["context"]),
	), nil
}

// auditValues is a card of values, by key, each formatted.
func auditValues(s *admin.S, ctx *admin.Ctx, title string, values any) admin.Node {
	m, _ := values.(map[string]any)
	var body admin.Node = muted(s, tr(ctx, "audit.detail.none"))
	if len(m) > 0 {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		entries := make([]admin.Entry, 0, len(keys))
		for _, k := range keys {
			entries = append(entries, admin.KV(k, auditFormat(ctx, m[k])))
		}
		body = s.DisplayKeyValue(entries...)
	}

	return s.Section(body).Title(tr(ctx, title)).Variant("card")
}

func auditFormat(ctx *admin.Ctx, v any) string {
	switch value := v.(type) {
	case bool:
		if value {
			return tr(ctx, "audit.yes")
		}

		return tr(ctx, "audit.no")
	case nil:
		return "—"
	case string:
		return value
	case float64, int, int64:
		return fmt.Sprint(value)
	}
	out, _ := json.Marshal(v)

	return string(out)
}
