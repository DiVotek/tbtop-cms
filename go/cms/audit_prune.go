package cms

import (
	"context"
	"fmt"

	"github.com/DiVotek/tbtop-cms/go/activitylog"
	"go.laravel.com/console"
	"go.laravel.com/db"
)

// auditRetentionDays is what cms:audit:prune keeps when
// Config.AuditRetentionDays is not set, as the PHP cms's audit.retention_days.
const auditRetentionDays = 365

// PruneAudit deletes the audit-log entries older than Config.AuditRetentionDays
// (365 by default); how many, and the days kept.
func (c *CMS) PruneAudit(ctx context.Context) (int64, int, error) {
	days := c.cfg.AuditRetentionDays
	if days < 1 {
		days = auditRetentionDays
	}
	n, err := db.Table(activitylog.Table()).WhereEq("log_name", auditLog).
		Where("created_at", "<", now(ctx).AddDate(0, 0, -days)).Delete(ctx)

	return n, days, err
}

// auditPruneCommand is cms:audit:prune; the cms schedules it daily.
type auditPruneCommand struct{}

func (auditPruneCommand) Name() string { return "cms:audit:prune" }
func (auditPruneCommand) Description() string {
	return "Delete audit-log entries older than the configured retention"
}

func (auditPruneCommand) Run(ctx context.Context, cmd *console.Console) error {
	n, days, err := From(ctx).PruneAudit(ctx)
	if err != nil {
		return err
	}
	entries := "entries"
	if n == 1 {
		entries = "entry"
	}
	cmd.Info(fmt.Sprintf("Deleted %d audit-log %s older than %d days.", n, entries, days))

	return nil
}
