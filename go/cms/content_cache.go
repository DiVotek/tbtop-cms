package cms

import (
	"context"
	"fmt"
	"slices"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

// CacheConfig configures the cross-request cache of the site's content
// reads. Admin reads are always live.
type CacheConfig struct {
	// Off reads the database on every request.
	Off bool
	// TTL is how long a cached read lives before it is computed again (an hour).
	TTL time.Duration
	// Store names the cache store; "" takes the application's default.
	Store string
}

// contentVersionKey is the counter every cached content read is keyed under.
const contentVersionKey = "tbtop-cms:content-version"

// contentVersionKeep is how long the counter lives: ten years, as good as
// forever (laravel-go's cache has no Forever).
const contentVersionKeep = 10 * 365 * 24 * time.Hour

// contentCache caches content reads under the content version instead of
// invalidating them one by one. Every write that changes what the site shows
// bumps the version, which makes every key cached before it unreachable
// without knowing which keys exist. The version is read once per request (the
// cache's memo).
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
		return cache.Use(cc.cfg.Store).Memo()
	}

	return cache.Memo()
}

// version is the current content version; a missing counter reads as 0.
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
		report(ctx, err, "moving the content cache version")
	}
}

// rememberContent is fn's value cached under key and the content version.
func rememberContent[T any](ctx context.Context, cc contentCache, key string, fn func(ctx context.Context) (T, error)) (T, error) {
	return remember(ctx, cc, key, false, fn)
}

// rememberLive is rememberContent whose entry never outlives the next publish
// or unpublish of a page: content that depends on which pages are live must not
// read stale past that instant.
func rememberLive[T any](ctx context.Context, cc contentCache, key string, fn func(ctx context.Context) (T, error)) (T, error) {
	return remember(ctx, cc, key, true, fn)
}

// remember reads past a cache that fails, as a miss, and keeps only a whole
// value: one computed in a request that reported a failure, or that its visitor
// left, is served to that request alone.
func remember[T any](ctx context.Context, cc contentCache, key string, live bool, fn func(ctx context.Context) (T, error)) (T, error) {
	if cc.cfg.Off {
		return fn(ctx)
	}
	v, err := cc.version(ctx)
	if err != nil {
		report(ctx, err, "reading the content cache version")

		return fn(ctx)
	}
	store, versioned := cc.store(ctx), fmt.Sprintf("tbtop-cms:v%d:%s", v, key)
	if value, ok, err := store.Get[T](ctx, versioned); err == nil && ok {
		return value, nil
	}
	// Read before fn: a page that goes live while fn runs ends the entry.
	var next *time.Time
	if live {
		if next, err = cc.nextTransition(ctx, v); err != nil {
			report(ctx, err, "reading the next schedule transition")
		}
	}
	value, err := fn(ctx)
	if err != nil || ctx.Err() != nil {
		return value, err
	}
	if rc := resolvingFrom(ctx); rc != nil && rc.failed.Load() {
		return value, nil
	}
	ttl := cc.ttl()
	if next != nil {
		ttl = min(ttl, max(time.Second, next.Sub(now(ctx)).Truncate(time.Second)))
	}
	if err := store.Put(ctx, versioned, value, ttl); err != nil {
		report(ctx, err, "caching a content read", "cms.cache_key", key)
	}

	return value, nil
}

// bumped moves the content version after a write that succeeded, and
// passes its error on.
func (s store) bumped(ctx context.Context, err error) error {
	if err == nil {
		s.content.bump(ctx)
	}

	return err
}

// contentListeners move the content version on every model write of a row
// the site shows, so a host that writes a PageRow (or another content row)
// through the model, not through the cms, sees it on the next request. A
// cms write that already bumped moves it twice, which costs nothing.
func (c *CMS) contentListeners() []laravel.Listener {
	cc := c.store.content

	return slices.Concat(
		bumpOnWrite[PageRow](cc), bumpOnWrite[EntryRow](cc), bumpOnWrite[LayoutRow](cc),
		bumpOnWrite[SharedBlockRow](cc), bumpOnWrite[SettingRow](cc), bumpOnWrite[LanguageRow](cc),
		bumpOnWrite[RedirectRow](cc),
	)
}

// bumpOnWrite moves the content version on a create, update or delete of T.
func bumpOnWrite[T any](cc contentCache) []laravel.Listener {
	bump := func(ctx context.Context) error {
		cc.bump(ctx)

		return nil
	}

	return []laravel.Listener{
		laravel.Listen(func(ctx context.Context, _ model.Created[T]) error { return bump(ctx) }),
		laravel.Listen(func(ctx context.Context, _ model.Updated[T]) error { return bump(ctx) }),
		laravel.Listen(func(ctx context.Context, _ model.Deleted[T]) error { return bump(ctx) }),
	}
}

// scheduleTransition is the next instant a published page goes live or
// stops being live; At nil for none (boxed, so none is cached too).
type scheduleTransition struct {
	At *time.Time `json:"at"`
}

// nextTransition is the earliest future published_at or unpublish_at of a
// published page, cached under the version until it passes.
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
