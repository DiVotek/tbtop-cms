package cms

import (
	"context"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/schedule"
)

/* The tasks the cms puts on the host's scheduler: the daily 404-log prune,
unless Config.NoNotFoundPrune, the daily audit-log prune, unless
Config.NoAuditPrune, the backups with Config.Backup (backup.go), the
scheduler heartbeat cms:doctor reads, IndexNow for the pages whose
schedule went by, and with Config.Drafts the drafts whose publish time came. laravel-go's cache has no Forever, so the heartbeat is kept
a year: past five minutes doctor calls it stale long before it expires. */

const (
	heartbeatKey   = "tbtop-cms:health:scheduler-heartbeat"
	heartbeatKeep  = 365 * 24 * time.Hour
	heartbeatStale = 5 * time.Minute
)

func (c *CMS) schedule(_ context.Context, s *schedule.Schedule) {
	if !c.cfg.NoNotFoundPrune {
		s.Command(notFoundPruneCommand{}.Name()).Daily().Name("tbtop-cms:not-found:prune")
	}
	if !c.cfg.NoAuditPrune {
		s.Command(auditPruneCommand{}.Name()).Daily().Name("tbtop-cms:audit:prune")
	}
	if c.cfg.Backup != nil {
		c.scheduleBackup(s)
	}
	s.Call("tbtop-cms:health:scheduler-heartbeat", func(ctx context.Context) error {
		return cache.Put(ctx, heartbeatKey, now(ctx).UTC().Format(time.RFC3339), heartbeatKeep)
	}).EveryMinute()
	if c.cfg.Drafts {
		s.Call("tbtop-cms:drafts:publish", c.publishDueDrafts).EveryMinute().WithoutOverlapping().OnOneRunner()
	}
	s.Call("tbtop-cms:indexnow:scheduled", c.indexNowScheduled).EveryMinute().WithoutOverlapping().OnOneRunner()
}
