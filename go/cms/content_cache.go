package cms

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/db"
)

// CacheConfig configures the cross-request cache of the site's content
// reads, PHP tbtop-cms.cache. Admin reads are always live.
type CacheConfig struct {
	// Off reads the database on every request (PHP enabled false).
	Off bool
	// TTL is how long a cached read lives before it is computed again (an hour).
	TTL time.Duration
	// Store names the cache store; "" takes the application's default.
	Store string
}

// contentVersionKey is the counter every cached content read is keyed
// under (PHP CmsCache::VERSION_KEY).
const contentVersionKey = "tbtop-cms:content-version"

// contentVersionKeep is how long the counter lives: the ten years PHP's
// DatabaseStore::forever() means (laravel-go's cache has no Forever).
const contentVersionKeep = 10 * 365 * 24 * time.Hour

/*
	contentCache is PHP's CmsCache: content reads are cached under the

content version instead of being invalidated one by one. Every write that
changes what the site shows bumps the version, which makes every key cached
before it unreachable without knowing which keys exist. The version is read
once per request (the cache's memo).
*/
type contentCache struct{ cfg CacheConfig }

func (cc contentCache) ttl() time.Duration {
	if cc.cfg.TTL > 0 {
		return cc.cfg.TTL
	}

	return time.Hour
}

// store is the configured store, memoized for the request.
func (cc contentCache) store(ctx context.Context) *cache.Cache {
	if cc.cfg.Store != "" {
		return cache.Named(ctx, cc.cfg.Store).Memo()
	}

	return cache.Memo(ctx)
}

// version is the current content version; a missing counter reads as 0, as
// PHP's readVersion.
func (cc contentCache) version(ctx context.Context) (int64, error) {
	v, _, err := cc.store(ctx).Get[int64](ctx, contentVersionKey)

	return v, err
}

// bump moves the version once the caller's transaction commits (at once
// outside one), so a read between the write and the commit cannot cache
// the old content under the new version. A failed bump is logged: the
// write itself has happened, and the cache only lags by its TTL.
func (cc contentCache) bump(ctx context.Context) {
	err := db.AfterCommit(ctx, func(ctx context.Context) error {
		_, err := cc.store(ctx).IncrementOrAdd(ctx, contentVersionKey, 1, contentVersionKeep)

		return err
	})
	if err != nil {
		slog.WarnContext(ctx, "tbtop-cms: the content cache version did not move", "error", err)
	}
}

// rememberContent is fn's value cached under key and the content version
// (PHP CmsCache::remember). A cache that fails is read past, as a miss.
func rememberContent[T any](ctx context.Context, cc contentCache, key string, fn func(ctx context.Context) (T, error)) (T, error) {
	if cc.cfg.Off {
		return fn(ctx)
	}
	v, err := cc.version(ctx)
	if err != nil {
		slog.WarnContext(ctx, "tbtop-cms: the content cache is unreadable", "error", err)

		return fn(ctx)
	}

	return cc.store(ctx).Remember[T](ctx, fmt.Sprintf("tbtop-cms:v%d:%s", v, key), cc.ttl(), fn)
}

// bumped moves the content version after a write that succeeded, and
// passes its error on.
func (s store) bumped(ctx context.Context, err error) error {
	if err == nil {
		s.content.bump(ctx)
	}

	return err
}

// rememberLive is rememberContent whose entry never outlives the next
// publish or unpublish of a page (PHP CmsCache::rememberLive): content that
// depends on which pages are live must not read stale past that instant.
func rememberLive[T any](ctx context.Context, cc contentCache, key string, fn func(ctx context.Context) (T, error)) (T, error) {
	if cc.cfg.Off {
		return fn(ctx)
	}
	v, err := cc.version(ctx)
	if err != nil {
		slog.WarnContext(ctx, "tbtop-cms: the content cache is unreadable", "error", err)

		return fn(ctx)
	}
	store, versioned := cc.store(ctx), fmt.Sprintf("tbtop-cms:v%d:%s", v, key)
	if value, ok, err := store.Get[T](ctx, versioned); err == nil && ok {
		return value, nil
	}
	value, err := fn(ctx)
	if err != nil {
		return value, err
	}
	ttl := cc.ttl()
	if next, err := cc.nextTransition(ctx, v); err != nil {
		slog.WarnContext(ctx, "tbtop-cms: the next schedule transition is unreadable", "error", err)
	} else if next != nil {
		ttl = min(ttl, max(time.Second, next.Sub(now(ctx)).Truncate(time.Second)))
	}
	if err := store.Put(ctx, versioned, value, ttl); err != nil {
		slog.WarnContext(ctx, "tbtop-cms: a content read was not cached", "key", key, "error", err)
	}

	return value, nil
}

// scheduleTransition is the next instant a published page goes live or
// stops being live; At nil for none (boxed, so none is cached too).
type scheduleTransition struct {
	At *time.Time `json:"at"`
}

// nextTransition is the earliest future published_at or unpublish_at of a
// published page, cached under the version until it passes (PHP
// NextScheduleTransition).
func (cc contentCache) nextTransition(ctx context.Context, version int64) (*time.Time, error) {
	store, key := cc.store(ctx), fmt.Sprintf("tbtop-cms:v%d:tbtop-cms:next-schedule-transition", version)
	at := now(ctx)
	if cached, ok, err := store.Get[scheduleTransition](ctx, key); err == nil && ok && (cached.At == nil || cached.At.After(at)) {
		return cached.At, nil
	}
	var next *time.Time
	for _, column := range []string{"published_at", "unpublish_at"} {
		rows, err := db.Table(tablePages).Select(column).WhereNull("deleted_at").WhereEq("status", "published").
			Where(column, ">", at).OrderBy(column).Limit(1).Pluck[time.Time](ctx, column)
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 && (next == nil || rows[0].Before(*next)) {
			t := rows[0]
			next = &t
		}
	}
	ttl := cc.ttl()
	if next != nil {
		ttl = max(time.Second, next.Sub(at).Truncate(time.Second))
	}

	return next, store.Put(ctx, key, scheduleTransition{At: next}, ttl)
}
