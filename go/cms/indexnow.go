package cms

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	neturl "net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/schema"
)

/* IndexNow: search engines that take part (Bing, Yandex, …; not Google) hear
about a public page change within minutes. A write queues the page (or a
host's URL) in tbtop_indexnow_urls; one debounced job submits whatever is
pending, so a bulk import is one request, not one per row. Off by default;
only in production, and only while the site is open to search engines. */

const (
	tableIndexNow = "tbtop_indexnow_urls"

	// IndexNowEndpoint is where submissions go unless SEOConfig.IndexNowEndpoint
	// says otherwise: it shares them with every participating engine.
	IndexNowEndpoint = "https://api.indexnow.org/indexnow"

	indexNowEnabledKey = "seo.indexnow.enabled"
	indexNowKeyKey     = "seo.indexnow.key"
	// indexNowMaxURLs is the protocol's ceiling per request.
	indexNowMaxURLs = 10_000
	// indexNowKeep is how long a submitted row stays, for the status line.
	indexNowKeep = 30 * 24 * time.Hour
	// indexNowScheduledKey keeps the end of the last schedule scan; a scan
	// looks back at most indexNowScheduledMax.
	indexNowScheduledKey = "tbtop-cms:indexnow:scheduled-at"
	indexNowScheduledMax = 24 * time.Hour
)

// indexNowKeyPattern is the key this package generates: 32 lowercase hex.
var indexNowKeyPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// IndexNowRow is a tbtop_indexnow_urls row: a page (its URLs taken when the
// job runs) or an absolute URL, pending until SubmittedAt.
type IndexNowRow struct {
	ID             int64      `db:"id"`
	PageID         *int64     `db:"page_id"`
	URL            *string    `db:"url"`
	CreatedAt      *time.Time `db:"created_at"`
	SubmittedAt    *time.Time `db:"submitted_at"`
	ResponseStatus *int       `db:"response_status"`
	// URLCount is how many URLs the submission that took the row sent.
	URLCount *int    `db:"url_count"`
	Error    *string `db:"error"`
}

func createIndexNow(ctx context.Context) error {
	return createIfMissing(ctx, tableIndexNow, func(t *schema.Blueprint) {
		t.ID()
		t.BigInteger("page_id").Unsigned().Nullable()
		t.String("url").Length(2048).Nullable()
		t.Timestamp("created_at").Nullable()
		t.Timestamp("submitted_at").Nullable().Index()
		t.Integer("response_status").Nullable()
		t.Integer("url_count").Nullable()
		t.Text("error").Nullable()
	})
}

// indexNowState is what the switches say now.
type indexNowState struct {
	active bool
	key    string
}

// indexNowState reads the switch, the site's indexing switch, the app's
// environment and the stored key (not created here).
func (c *CMS) indexNowState(ctx context.Context) (indexNowState, error) {
	settings, err := c.frontendSettings(ctx)
	if err != nil {
		return indexNowState{}, err
	}
	key := asString(settings[indexNowKeyKey])
	if !indexNowKeyPattern.MatchString(key) {
		key = ""
	}
	active := Truthy(settings[indexNowEnabledKey]) && newDiscovery(settings).indexing &&
		config.From(ctx).App.Env == config.Production

	return indexNowState{active: active, key: key}, nil
}

// indexNowKey is the stored key, generated and stored on first need.
func (c *CMS) indexNowKey(ctx context.Context) (string, error) {
	state, err := c.indexNowState(ctx)
	if err != nil || state.key != "" {
		return state.key, err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	key := hex.EncodeToString(raw)

	return key, c.store.saveSettings(ctx, map[string]any{indexNowKeyKey: key})
}

// indexNowKeyFile answers /{key}.txt: only the stored key, only while
// IndexNow is active; nil for any other path. A guessed path never mints a key.
func (c *CMS) indexNowKeyFile(ctx context.Context, path string) (*answer, error) {
	name, ok := strings.CutSuffix(path, ".txt")
	if !ok || !indexNowKeyPattern.MatchString(name) {
		return nil, nil
	}
	state, err := c.indexNowState(ctx)
	if err != nil || !state.active || state.key != name {
		return nil, err
	}

	return textAnswer(plainText, name), nil
}

// IndexNow queues urls for the next IndexNow submission, beside the pages the
// cms queues itself: for a page whose content lives outside its page row (a
// product's price, its stock), which a write of that content does not touch.
// A path ("/plaid") is made absolute on the site's base URL. Nothing is
// queued while IndexNow is off, the site is closed to search engines or the
// app is not in production. Inside a transaction the job is dispatched after
// it commits.
func (c *CMS) IndexNow(ctx context.Context, urls ...string) error {
	if len(urls) == 0 {
		return nil
	}
	state, err := c.indexNowState(ctx)
	if err != nil || !state.active {
		return err
	}
	at := now(ctx)
	rows := make([]db.Values, 0, len(urls))
	for _, u := range urls {
		if u = strings.TrimSpace(u); u == "" {
			continue
		}
		if strings.HasPrefix(u, "/") {
			u = c.absolute(u)
		}
		if !isWebURL(u) {
			return fmt.Errorf("cms: IndexNow takes an absolute http(s) URL or a path, not %q", u)
		}
		rows = append(rows, db.Values{"url": u, "created_at": at})
	}

	return c.queueIndexNow(ctx, rows)
}

// indexNowPage queues page when IndexNow is on.
func (c *CMS) indexNowPage(ctx context.Context, page *PageRow) error {
	if page.isErrorPage() {
		return nil
	}
	state, err := c.indexNowState(ctx)
	if err != nil || !state.active {
		return err
	}

	return c.queueIndexNow(ctx, []db.Values{{"page_id": page.ID, "created_at": now(ctx)}})
}

func (c *CMS) queueIndexNow(ctx context.Context, rows []db.Values) error {
	if len(rows) == 0 {
		return nil
	}
	for _, row := range rows {
		if err := db.Table(tableIndexNow).Insert(ctx, row); err != nil {
			return err
		}
	}
	// On the sync driver the submission runs here: an engine that is down
	// must not fail the editor's save. The rows stay for the next job.
	if _, err := queue.Dispatch(ctx, SubmitIndexNow{}); err != nil {
		slog.WarnContext(ctx, "indexnow.failed", "error", err)
	}

	return nil
}

// indexNowPublic reports a page the engines should list: live at at,
// indexable, not trashed, not an error page.
func indexNowPublic(p *PageRow, at time.Time) bool {
	return p.DeletedAt == nil && p.IsIndexable && p.IsLive(at) && !p.isErrorPage()
}

// indexNowBefore is the page as it was before e: the changed columns put back.
func indexNowBefore(e model.Updated[PageRow]) PageRow {
	before := e.Model
	for _, ch := range e.Changes {
		switch ch.Column {
		case "status":
			before.Status, _ = ch.Old.(string)
		case "is_indexable":
			before.IsIndexable, _ = ch.Old.(bool)
		case "published_at":
			before.PublishedAt, _ = ch.Old.(*time.Time)
		case "unpublish_at":
			before.UnpublishAt, _ = ch.Old.(*time.Time)
		case "deleted_at":
			before.DeletedAt, _ = ch.Old.(*time.Time)
		}
	}

	return before
}

// indexNowListeners queue a page that is public after a write, or was public
// before it (unpublished, trashed, set to noindex, scheduled out). A draft
// that stays one, a noindex page and an error page are never queued. An
// editor's redirect queues its from address when it is made, changed or
// removed.
func (c *CMS) indexNowListeners() []laravel.Listener {
	return []laravel.Listener{
		laravel.Listen(func(ctx context.Context, e model.Created[PageRow]) error {
			if !indexNowPublic(&e.Model, now(ctx)) {
				return nil
			}

			return c.indexNowPage(ctx, &e.Model)
		}),
		laravel.Listen(func(ctx context.Context, e model.Created[RedirectRow]) error {
			return c.indexNowRedirect(ctx, &e.Model)
		}),
		laravel.Listen(func(ctx context.Context, e model.Updated[RedirectRow]) error {
			return c.indexNowRedirect(ctx, &e.Model)
		}),
		laravel.Listen(func(ctx context.Context, e model.Deleted[RedirectRow]) error {
			return c.indexNowRedirect(ctx, &e.Model)
		}),
		laravel.Listen(func(ctx context.Context, e model.Updated[PageRow]) error {
			at := now(ctx)
			before := indexNowBefore(e)
			if !indexNowPublic(&e.Model, at) && !indexNowPublic(&before, at) {
				return nil
			}

			return c.indexNowPage(ctx, &e.Model)
		}),
	}
}

// indexNowPathChanged queues a public page whose path in locale was just
// written (the slugs follow the page row's write, so a page created live
// has none when its row is), and its old path, so the engines see the
// redirect there.
func (c *CMS) indexNowPathChanged(ctx context.Context, pageID int64, locale, oldPath string) error {
	if state, err := c.indexNowState(ctx); err != nil || !state.active {
		return err
	}
	page, err := c.store.page(ctx, pageID)
	if err != nil || page == nil || !indexNowPublic(page, now(ctx)) {
		return err
	}
	if oldPath != "" {
		languages, err := c.store.languages(ctx)
		if err != nil {
			return err
		}
		if err := c.IndexNow(ctx, c.absolute(c.urlPath(oldPath, locale, defaultLocale(languages)))); err != nil {
			return err
		}
	}

	return c.indexNowPage(ctx, page)
}

// SubmitIndexNow submits every pending URL: one request per host, at most
// 10 000 URLs each. Debounced, so the writes of a minute go out together; a
// rate limit, a server error or no answer is retried.
type SubmitIndexNow struct{}

// JobName names the job on the queue.
func (SubmitIndexNow) JobName() string { return "tbtop-cms.indexnow.submit" }

// JobOptions: waits 30 seconds for more writes (at most 5 minutes in all),
// then 5 attempts over about two hours.
func (SubmitIndexNow) JobOptions() queue.Options {
	return queue.Options{
		Tries: 5, Backoff: []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, time.Hour},
		DebounceFor: 30 * time.Second, MaxWait: 5 * time.Minute,
	}
}

// Handle submits what is pending with the settings as they are now.
func (SubmitIndexNow) Handle(ctx context.Context) error {
	return From(ctx).submitIndexNow(ctx)
}

// Failed logs the batch the last attempt lost; its rows stay pending for the
// next write's job.
func (SubmitIndexNow) Failed(ctx context.Context, err error) error {
	slog.WarnContext(ctx, "indexnow.failed", "error", err)

	return nil
}

func (c *CMS) submitIndexNow(ctx context.Context) error {
	at := now(ctx)
	if _, err := db.Table(tableIndexNow).WhereNotNull("submitted_at").Where("submitted_at", "<", at.Add(-indexNowKeep)).Delete(ctx); err != nil {
		return err
	}
	pending, err := db.Table(tableIndexNow).WhereNull("submitted_at").OrderBy("id").Get[IndexNowRow](ctx)
	if err != nil || len(pending) == 0 {
		return err
	}
	ids := make([]int64, len(pending))
	for i, r := range pending {
		ids[i] = r.ID
	}
	state, err := c.indexNowState(ctx)
	if err != nil {
		return err
	}
	// Turned off since: what waited is dropped, not sent later.
	if !state.active {
		_, err := db.Table(tableIndexNow).WhereIn("id", ids).Delete(ctx)

		return err
	}
	urls, err := c.indexNowURLs(ctx, pending)
	if err != nil {
		return err
	}
	key, err := c.indexNowKey(ctx)
	if err != nil {
		return err
	}
	status, refusal, sent := 0, "", 0
	for _, origin := range slices.Sorted(maps.Keys(urls)) {
		list := urls[origin]
		for chunk := range slices.Chunk(list, indexNowMaxURLs) {
			code, body, err := c.postIndexNow(ctx, origin, key, chunk)
			if err != nil {
				return err
			}
			// 429 and 5xx: the engine may take it later.
			if code == 429 || code >= 500 {
				return fmt.Errorf("indexnow: HTTP %d", code)
			}
			status = max(status, code)
			sent += len(chunk)
			if code >= 300 && refusal == "" {
				refusal = fmt.Sprintf("HTTP %d: %.300s", code, body)
				slog.WarnContext(ctx, "indexnow.refused", "status", code, "body", fmt.Sprintf("%.300s", body), "urls", len(chunk))
			}
		}
	}
	// Nothing to say (a page without a path yet): no request, no status.
	if sent == 0 && status == 0 {
		_, err := db.Table(tableIndexNow).WhereIn("id", ids).Delete(ctx)

		return err
	}
	values := db.Values{"submitted_at": at, "response_status": nil, "error": nil, "url_count": sent}
	if status > 0 {
		values["response_status"] = status
	}
	if refusal != "" {
		values["error"] = refusal
	}
	_, err = db.Table(tableIndexNow).WhereIn("id", ids).Update(ctx, values)

	return err
}

// indexNowURLs are the pending rows' URLs by origin, each once: a page's in
// every frontend locale it has a path in.
func (c *CMS) indexNowURLs(ctx context.Context, rows []IndexNowRow) (map[string][]string, error) {
	var pageIDs []int64
	var urls []string
	for _, r := range rows {
		switch {
		case r.PageID != nil:
			pageIDs = append(pageIDs, *r.PageID)
		case r.URL != nil:
			urls = append(urls, *r.URL)
		}
	}
	pageIDs = slices.Compact(slices.Sorted(slices.Values(pageIDs)))
	if len(pageIDs) > 0 {
		pages, err := pagesQuery().WhereIn("id", pageIDs).OrderBy("id").Get[PageRow](ctx)
		if err != nil {
			return nil, err
		}
		ids := make([]int64, 0, len(pages))
		for i := range pages {
			if !pages[i].isErrorPage() {
				ids = append(ids, pages[i].ID)
			}
		}
		languages, err := c.store.languages(ctx)
		if err != nil {
			return nil, err
		}
		def := defaultLocale(languages)
		for _, l := range languages {
			if !l.IsFrontendActive {
				continue
			}
			paths, err := c.store.paths(ctx, l.Locale, ids)
			if err != nil {
				return nil, err
			}
			for _, id := range ids {
				if path, ok := paths[id]; ok {
					urls = append(urls, c.absolute(c.urlPath(path, l.Locale, def)))
				}
			}
		}
	}
	out := map[string][]string{}
	seen := map[string]bool{}
	for _, u := range urls {
		parsed, err := neturl.Parse(u)
		if err != nil || parsed.Host == "" || seen[u] {
			continue
		}
		seen[u] = true
		origin := parsed.Scheme + "://" + parsed.Host
		out[origin] = append(out[origin], u)
	}

	return out, nil
}

// postIndexNow sends one request; an error is no answer at all.
func (c *CMS) postIndexNow(ctx context.Context, origin, key string, urls []string) (int, string, error) {
	parsed, err := neturl.Parse(origin)
	if err != nil {
		return 0, "", err
	}
	raw, err := json.Marshal(map[string]any{
		"host": parsed.Hostname(), "key": key, "keyLocation": origin + "/" + key + ".txt", "urlList": urls,
	})
	if err != nil {
		return 0, "", err
	}
	res, err := httpclient.Body(raw, "application/json; charset=utf-8").
		Headers(map[string]string{"User-Agent": "tbtop-cms-indexnow"}).Timeout(10*time.Second).
		Post(ctx, cmp.Or(c.cfg.SEO.IndexNowEndpoint, IndexNowEndpoint))
	if err != nil {
		return 0, "", err
	}

	return res.Status, string(res.Body), nil
}

// indexNowLast is the last submission: when, how many URLs, the answer.
type indexNowLast struct {
	at     time.Time
	urls   int
	status int
	err    string
}

func (c *CMS) indexNowLast(ctx context.Context) (*indexNowLast, error) {
	row, err := firstRow[IndexNowRow](ctx, db.Table(tableIndexNow).WhereNotNull("submitted_at").OrderByDesc("submitted_at").OrderByDesc("id"))
	if err != nil || row == nil {
		return nil, err
	}
	last := &indexNowLast{at: *row.SubmittedAt}
	if row.URLCount != nil {
		last.urls = *row.URLCount
	}
	if row.ResponseStatus != nil {
		last.status = *row.ResponseStatus
	}
	if row.Error != nil {
		last.err = *row.Error
	}

	return last, nil
}

// checkIndexNow reports the last submission: a refusal (a key file the
// engine could not read, a URL of another host) is a warning.
func (c *CMS) checkIndexNow(ctx context.Context, locale string) (HealthResult, error) {
	const id = "indexnow"
	state, err := c.indexNowState(ctx)
	if err != nil {
		return HealthResult{}, err
	}
	if !state.active {
		return result(locale, id, HealthOK, "off", ""), nil
	}
	last, err := c.indexNowLast(ctx)
	if err != nil || last == nil {
		return result(locale, id, HealthOK, "never", ""), err
	}
	at := last.at.UTC().Format("2006-01-02 15:04 UTC")
	if last.err != "" {
		return result(locale, id, HealthWarning, "refused", "hints.refused", "at", at, "error", last.err), nil
	}

	return result(locale, id, HealthOK, "ok", "", "at", at, "status", strconv.Itoa(last.status)), nil
}

// indexNowScheduled queues the pages whose publish or unpublish time went by
// since the last scan: no write marks that moment, yet the page appeared or
// went away. Run every minute by the cms's schedule.
func (c *CMS) indexNowScheduled(ctx context.Context) error {
	at := now(ctx).UTC()
	from := at.Add(-time.Minute)
	if raw, ok, err := cache.Get[string](ctx, indexNowScheduledKey); err != nil {
		return err
	} else if last, perr := time.Parse(time.RFC3339Nano, raw); ok && perr == nil && last.Before(at) {
		from = last
		if floor := at.Add(-indexNowScheduledMax); from.Before(floor) {
			from = floor
		}
	}
	if err := cache.Put(ctx, indexNowScheduledKey, at.Format(time.RFC3339Nano), 2*indexNowScheduledMax); err != nil {
		return err
	}
	state, err := c.indexNowState(ctx)
	if err != nil || !state.active {
		return err
	}
	pages, err := pagesQuery().WhereEq("status", "published").WhereEq("is_indexable", true).WhereGroup(func(q *db.Query) *db.Query {
		return q.WhereGroup(func(q *db.Query) *db.Query {
			return q.Where("published_at", ">", from).Where("published_at", "<=", at)
		}).OrWhereGroup(func(q *db.Query) *db.Query {
			return q.Where("unpublish_at", ">", from).Where("unpublish_at", "<=", at)
		})
	}).OrderBy("id").Get[PageRow](ctx)
	if err != nil {
		return err
	}
	rows := []db.Values{}
	for i := range pages {
		if pages[i].DeletedAt == nil && !pages[i].isErrorPage() {
			rows = append(rows, db.Values{"page_id": pages[i].ID, "created_at": at})
		}
	}

	return c.queueIndexNow(ctx, rows)
}

// indexNowRedirect queues an editor's redirect's from address, in its locale
// or, for one in every locale, in each frontend locale. A slug change's own
// redirect goes with its page (indexNowPathChanged).
func (c *CMS) indexNowRedirect(ctx context.Context, r *RedirectRow) error {
	if r.IsAuto {
		return nil
	}
	if state, err := c.indexNowState(ctx); err != nil || !state.active {
		return err
	}
	languages, err := c.store.languages(ctx)
	if err != nil {
		return err
	}
	def := defaultLocale(languages)
	var urls []string
	for _, l := range languages {
		if l.IsFrontendActive && (r.Locale == nil || *r.Locale == l.Locale) {
			urls = append(urls, c.absolute(c.urlPath(normalizePath(r.FromPath), l.Locale, def)))
		}
	}

	return c.IndexNow(ctx, urls...)
}
