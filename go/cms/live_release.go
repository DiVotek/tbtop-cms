package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

/* Releases of live components (experimental): every publish records the
published source of every component, so the site can go back to how it was
with cms_rollback_components. The server render keeps the last errors it met
for the agent (cms_component_errors). */

const tableLiveReleases = "tbtop_live_releases"

// LiveReleaseRow is one publish: the source of every published component.
type LiveReleaseRow struct {
	ID        int64      `db:"id"`
	Note      string     `db:"note"`
	Manifest  string     `db:"manifest"`
	CreatedAt *time.Time `db:"created_at"`
}

// TableName is the model's table.
func (LiveReleaseRow) TableName() string { return tableLiveReleases }

func createLiveReleases(ctx context.Context) error {
	return createIfMissing(ctx, tableLiveReleases, func(t *schema.Blueprint) {
		t.ID()
		t.String("note")
		t.LongText("manifest")
		t.Timestamp("created_at").Nullable()
	})
}

// recordLiveRelease writes the published sources as they stand now.
func (c *CMS) recordLiveRelease(ctx context.Context, note string) (int64, error) {
	rows, err := db.Table(tableLiveComponents).WhereNotNull("published_source").OrderBy("name").Get[LiveComponentRow](ctx)
	if err != nil {
		return 0, err
	}
	manifest := map[string]string{}
	for _, row := range rows {
		manifest[row.Name] = *row.PublishedSource
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return 0, err
	}

	return db.Table(tableLiveReleases).InsertGetID(ctx, db.Values{"note": note, "manifest": string(raw), "created_at": now(ctx)})
}

func (a *apiCall) liveReleases() (apiAnswer, error) {
	rows, err := db.Table(tableLiveReleases).OrderByDesc("id").Limit(20).Get[LiveReleaseRow](a)
	if err != nil {
		return apiAnswer{}, err
	}
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		var manifest map[string]string
		_ = json.Unmarshal([]byte(row.Manifest), &manifest)
		components := map[string]string{}
		for name, source := range manifest {
			components[name] = liveSrc(liveHash(source, a.c.liveEntry()))
		}
		out = append(out, map[string]any{"id": row.ID, "note": row.Note, "created_at": row.CreatedAt, "components": components})
	}

	return apiJSON(200, map[string]any{"data": out}), nil
}

// liveRollback puts every component of a release back as it was published
// then; a component the release did not have stays as it is.
func (a *apiCall) liveRollback() (apiAnswer, error) {
	if err := a.c.ensureLive(a); err != nil {
		return apiAnswer{}, err
	}
	id, _ := a.input["release"].(float64)
	row, err := firstRow[LiveReleaseRow](a, db.Table(tableLiveReleases).WhereEq("id", int64(id)))
	if err != nil || row == nil {
		return liveRefused(404, fmt.Sprintf("No release [%v]: list them with cms_list_component_releases.", a.input["release"])), err
	}
	var manifest map[string]string
	if err := json.Unmarshal([]byte(row.Manifest), &manifest); err != nil {
		return apiAnswer{}, err
	}
	names := slices.Sorted(func(yield func(string) bool) {
		for n := range manifest {
			if !yield(n) {
				return
			}
		}
	})
	for _, name := range names {
		source := manifest[name]
		a.c.live.mu.Lock()
		build, errs := a.c.compileLiveLocked(a, name, source)
		a.c.live.mu.Unlock()
		if len(errs) > 0 {
			return liveRefused(422, "["+name+"] of that release no longer compiles; nothing was changed.", errs...), nil
		}
		if _, err := db.Table(tableLiveComponents).WhereEq("name", name).Update(a, db.Values{"published_source": source, "published_at": now(a), "updated_at": now(a)}); err != nil {
			return apiAnswer{}, err
		}
		if err := a.c.registerLive(name, build); err != nil {
			return liveRefused(422, err.Error()), nil
		}
	}
	a.c.live.ssr.invalidate()
	a.c.store.content.bump(a)
	release, err := a.c.recordLiveRelease(a, fmt.Sprintf("rollback to release %d", row.ID))
	if err != nil {
		return apiAnswer{}, err
	}

	return apiJSON(200, map[string]any{"release": release, "restored": names}), nil
}

// liveErrors are the last errors and warnings of the server render.
type liveErrors struct {
	mu   sync.Mutex
	list []liveError
}

type liveError struct {
	At      time.Time `json:"at"`
	URL     string    `json:"url"`
	Message string    `json:"message"`
}

const liveErrorsKept = 50

func (e *liveErrors) add(page []byte, messages ...string) {
	var top struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(page, &top)
	url := top.URL
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, msg := range messages {
		// The component's own frames are on top; the rest is React.
		if lines := strings.Split(msg, "\n"); len(lines) > 4 {
			msg = strings.Join(lines[:4], "\n")
		}
		e.list = append(e.list, liveError{At: time.Now().UTC(), URL: url, Message: msg})
	}
	if over := len(e.list) - liveErrorsKept; over > 0 {
		e.list = slices.Delete(e.list, 0, over)
	}
}

func (a *apiCall) liveErrorList() (apiAnswer, error) {
	a.c.live.errors.mu.Lock()
	list := slices.Clone(a.c.live.errors.list)
	a.c.live.errors.mu.Unlock()
	slices.Reverse(list)

	return apiJSON(200, map[string]any{"data": list, "note": "Newest first, this server process only. A page whose render failed was rendered in the browser instead."}), nil
}
