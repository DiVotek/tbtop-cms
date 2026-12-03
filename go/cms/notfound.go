package cms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/db"
)

/* The 404 log: every path the site answered 404 to (past the redirects),
counted per locale, for the admin's 404 log page and the API. A port of PHP
RecordsNotFoundHit, NotFoundNoise and PruneNotFoundHitsCommand. */

// notFoundRetentionDays is what cms:not-found:prune keeps when
// seo.not_found.retention_days is unset, blank or below one day.
const notFoundRetentionDays = 90

// limitRunes is the first n characters of s; nil for blank.
func limitRunes(s string, n int) any {
	if s == "" {
		return nil
	}

	return truncateRunes(s, n)
}

// recordNotFound adds the hit, or counts one more on the row of its locale
// and path, in one statement.
func (store) recordNotFound(ctx context.Context, hit notFoundHit, at time.Time) error {
	sum := sha256.Sum256([]byte(hit.path))
	referer, agent := limitRunes(hit.referer, 2048), limitRunes(hit.userAgent, 512)
	_, err := db.Table(tableNotFound).UpsertSet(ctx, []db.Values{{
		"locale": hit.locale, "path": hit.path, "path_hash": hex.EncodeToString(sum[:]), "hits": 1,
		"last_referer": referer, "last_user_agent": agent,
		"first_seen_at": at, "last_seen_at": at, "is_ignored": false, "created_at": at, "updated_at": at,
	}}, []string{"locale", "path_hash"}, db.Values{
		"hits":            db.Raw(tableNotFound + ".hits + 1"),
		"last_seen_at":    at,
		"last_referer":    referer,
		"last_user_agent": agent,
		"updated_at":      at,
	})

	return err
}

// setNotFoundIgnored flags the rows among ids; how many there were.
func (store) setNotFoundIgnored(ctx context.Context, ids []int64, ignored bool) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}

	return db.Table(tableNotFound).WhereIn("id", ids).Update(ctx, db.Values{"is_ignored": ignored, "updated_at": now(ctx)})
}

func (store) deleteNotFound(ctx context.Context, ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}

	return db.Table(tableNotFound).WhereIn("id", ids).Delete(ctx)
}

// PruneNotFound deletes the 404 rows not seen within the retention
// (seo.not_found.retention_days, 90 by default); how many, and the days kept.
func (c *CMS) PruneNotFound(ctx context.Context) (int64, int, error) {
	settings, err := c.frontendSettings(ctx)
	if err != nil {
		return 0, 0, err
	}
	days := notFoundRetentionDays
	switch v := settings["seo.not_found.retention_days"].(type) {
	case float64:
		if v >= 1 {
			days = int(v)
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 1 {
			days = n
		}
	}
	n, err := db.Table(tableNotFound).Where("last_seen_at", "<", now(ctx).AddDate(0, 0, -days)).Delete(ctx)

	return n, days, err
}

// notFoundPruneCommand is cms:not-found:prune; schedule it daily (PHP
// schedules it itself).
type notFoundPruneCommand struct{}

func (notFoundPruneCommand) Name() string { return "cms:not-found:prune" }
func (notFoundPruneCommand) Description() string {
	return "Delete 404 log rows not seen within the configured retention window"
}

func (notFoundPruneCommand) Run(ctx context.Context, cmd *console.Console) error {
	n, days, err := From(ctx).PruneNotFound(ctx)
	if err != nil {
		return err
	}
	rows := "rows"
	if n == 1 {
		rows = "row"
	}
	cmd.Info(fmt.Sprintf("Deleted %d 404 log %s older than %d days.", n, rows, days))

	return nil
}
