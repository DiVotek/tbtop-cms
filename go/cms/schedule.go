package cms

import (
	"context"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/schedule"
)

/* The tasks the cms puts on the host's scheduler (PHP ScheduleWiring): the
daily 404-log prune, unless Config.NoNotFoundPrune, and the scheduler
heartbeat cms:doctor reads. Not ported: the audit-log prune (Go has no
audit log). laravel-go's cache has no Forever, so the heartbeat is kept a
year: past five minutes doctor calls it stale long before it expires. */

const (
	heartbeatKey   = "tbtop-cms:health:scheduler-heartbeat"
	heartbeatKeep  = 365 * 24 * time.Hour
	heartbeatStale = 5 * time.Minute
)

func (c *CMS) schedule(_ context.Context, s *schedule.Schedule) {
	if !c.cfg.NoNotFoundPrune {
		s.Command(notFoundPruneCommand{}.Name()).Daily().Name("tbtop-cms:not-found:prune")
	}
	s.Call("tbtop-cms:health:scheduler-heartbeat", func(ctx context.Context) error {
		return cache.Put(ctx, heartbeatKey, now(ctx).UTC().Format(time.RFC3339), heartbeatKeep)
	}).EveryMinute()
}
