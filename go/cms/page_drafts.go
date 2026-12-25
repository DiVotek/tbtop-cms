package cms

import (
	"context"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
)

/* Drafts over a published page (Config.Drafts): the edits of a page the site
shows wait in tbtop_page_drafts, one row per page holding only what differs
from the page, until they are published. The page's own row stays as it is, so
nothing that listens to it (the content cache, IndexNow, webhooks) hears a
draft. A draft save moves the page's lock_version past the model: the page
and its draft share one version. */

const tablePageDrafts = "tbtop_page_drafts"

// draftColumns are the page columns a draft may hold. The status is not one:
// publishing and unpublishing are actions of their own.
var draftColumns = []string{
	"name", "title", "heading", "summary", "body", "image", "content", "fields", "seo", "is_indexable",
	"type", "subtype", "parent_id", "published_at", "unpublish_at", "sort_order",
}

func createPageDrafts(key UserKey) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		return createIfMissing(ctx, tablePageDrafts, func(t *schema.Blueprint) {
			t.ID()
			t.BigInteger("page_id").Unsigned().Unique()
			// The changed columns, what the page held in them when the draft
			// was saved, and the changed slugs by locale.
			t.JSON("payload")
			t.JSON("base")
			t.JSON("slugs")
			userKeyColumn(t, key, "user_id").Nullable()
			// When the draft publishes itself, and why it last could not.
			t.Timestamp("publish_at").Nullable().Index()
			t.Text("publish_error").Nullable()
			t.Timestamp("created_at").Nullable()
			t.Timestamp("updated_at").Nullable()
		})
	}
}

// pageDraft is a tbtop_page_drafts row.
type pageDraft struct {
	ID         int64   `db:"id"`
	PageID     int64   `db:"page_id"`
	RawPayload *string `db:"payload"`
	RawBase    *string `db:"base"`
	RawSlugs   *string `db:"slugs"`
	UserID     *string `db:"user_id"`
	// PublishAt is when the draft publishes itself, PublishError why it last
	// could not (draftProblem list).
	PublishAt    *time.Time `db:"publish_at"`
	PublishError *string    `db:"publish_error"`
	CreatedAt    *time.Time `db:"created_at"`
	UpdatedAt    *time.Time `db:"updated_at"`
}

// draftOf is page id's draft, nil when it has none or the site keeps none.
func (c *CMS) draftOf(ctx context.Context, id int64) (*pageDraft, error) {
	if !c.cfg.Drafts {
		return nil, nil
	}

	return firstRow[pageDraft](ctx, db.Table(tablePageDrafts).WhereEq("page_id", id))
}

// draftIDs are the pages with a draft.
func (c *CMS) draftIDs(ctx context.Context) ([]int64, error) {
	if !c.cfg.Drafts {
		return nil, nil
	}

	return db.Table(tablePageDrafts).Pluck[int64](ctx, "page_id")
}

// drafting reports whether an edit of page goes to its draft: the site shows
// the page, or it has a draft already.
func (c *CMS) drafting(page *PageRow, draft *pageDraft, at time.Time) bool {
	return c.cfg.Drafts && (draft != nil || page.IsLive(at))
}

// values are the draft's columns as a page write takes them; none for nil.
func (d *pageDraft) values() db.Values {
	if d == nil {
		return db.Values{}
	}

	return draftValues(d.RawPayload)
}

func draftValues(raw *string) db.Values {
	out := db.Values{}
	for column, v := range asMap(decodeJSON(raw)) {
		if slices.Contains(draftColumns, column) {
			out[column] = draftValue(column, v)
		}
	}

	return out
}

// base is what the page held in the draft's columns when they were edited, as
// stored; none for nil.
func (d *pageDraft) base() map[string]any {
	if d == nil {
		return nil
	}

	return asMap(decodeJSON(d.RawBase))
}

// slugs are the draft's slugs by locale.
func (d *pageDraft) slugs() map[string]string {
	if d == nil {
		return map[string]string{}
	}

	return translatedSlugs(decodeJSON(d.RawSlugs))
}

// over is page as it reads with the draft published; page itself without one.
func (d *pageDraft) over(page *PageRow) (*PageRow, error) {
	if d == nil {
		return page, nil
	}
	after, _, err := pageAfter(page, d.values())

	return after, err
}

// movedUnder reports that someone changed on the page itself, after the draft
// was saved, a column the draft holds: publishing would write over it.
func (d *pageDraft) movedUnder(page *PageRow) (bool, error) {
	if d == nil {
		return false, nil
	}
	base := draftValues(d.RawBase)
	was, _, err := pageAfter(page, base)
	if err != nil {
		return false, err
	}
	for column := range base {
		if !sameColumn(column, pageColumn(was, column), pageColumn(page, column)) {
			return true, nil
		}
	}

	return false, nil
}

// draftJSON is p's column as a draft stores it.
func draftJSON(p *PageRow, column string) any {
	switch v := pageColumn(p, column).(type) {
	case *string:
		if pageJSONColumns[column] {
			return decodeJSON(v)
		}
		if v != nil {
			return *v
		}
	case *time.Time:
		if v != nil {
			return v.UTC().Format(time.RFC3339)
		}
	case *int64:
		if v != nil {
			return *v
		}
	default:
		return v
	}

	return nil
}

// draftValue is draftJSON's value as a page write takes it.
func draftValue(column string, v any) any {
	if v == nil {
		return nil
	}
	switch column {
	case "published_at", "unpublish_at":
		if at, err := time.Parse(time.RFC3339, asString(v)); err == nil {
			return at.UTC()
		}

		return nil
	case "parent_id", "sort_order":
		if n, ok := asInteger(v); ok {
			return n
		}

		return nil
	case "is_indexable":
		return truthy(v)
	}
	if pageJSONColumns[column] {
		return jsonColumn(v)
	}

	return asString(v)
}

// draftSave is what a save puts into a page's draft: the page as it should
// read, slugs over the draft's own, and with reschedule when it publishes
// itself (nil for never); without, the date stays.
type draftSave struct {
	next       *PageRow
	slugs      map[string]string
	userID     string
	reschedule bool
	publishAt  *time.Time
}

// saveDraft keeps in.next as the draft of page, which the caller read at its
// lock_version: only the columns that differ from the page, and the slugs
// (over the draft's own) that differ from its stored ones. A draft with
// nothing left in it goes. errPageConflict when the page or its draft moved
// on since page was read, errNothingToSchedule for a new date on a page with
// no edits. A save that changes nothing writes nothing.
func (c *CMS) saveDraft(ctx context.Context, page *PageRow, in draftSave) error {
	next := in.next

	return c.lockedPage(ctx, page, func(ctx context.Context, live *PageRow) error {
		draft, err := c.draftOf(ctx, live.ID)
		if err != nil {
			return err
		}
		before, err := draft.over(live)
		if err != nil {
			return err
		}
		payload, base := map[string]any{}, map[string]any{}
		held := draft.base()
		for _, column := range draftColumns {
			if sameColumn(column, pageColumn(live, column), pageColumn(next, column)) {
				continue
			}
			payload[column], base[column] = draftJSON(next, column), draftJSON(live, column)
			// A column this save leaves as the draft had it keeps what it was
			// based on, or the save would hide that the page changed since.
			// A new time takes the page as it is (scheduleDraft).
			if was, ok := held[column]; ok && !(in.reschedule && in.publishAt != nil) &&
				sameColumn(column, pageColumn(before, column), pageColumn(next, column)) {
				base[column] = was
			}
		}
		kept, err := c.draftSlugs(ctx, live, draft, in.slugs)
		if err != nil {
			return err
		}
		var publishAt *time.Time
		if draft != nil {
			publishAt = draft.PublishAt
		}
		moved := in.reschedule && !sameTime(publishAt, in.publishAt)
		if moved {
			publishAt = in.publishAt
		}
		if len(payload) == 0 && len(kept) == 0 {
			if moved && publishAt != nil {
				return errNothingToSchedule
			}
			if draft == nil {
				return nil
			}

			return c.dropDraft(ctx, live.ID)
		}
		at := now(ctx)
		values := db.Values{
			"payload": jsonColumn(payload), "base": jsonColumn(base), "slugs": jsonColumn(kept),
			"user_id": userKeyValue(in.userID), "updated_at": at,
			"publish_at": publishAt, "publish_error": nil,
		}
		if draft == nil {
			values["page_id"], values["created_at"] = live.ID, at
			err = db.Table(tablePageDrafts).Insert(ctx, values)
		} else {
			same := !moved && jsonColumn(decodeJSON(draft.RawPayload)) == jsonColumn(decodeJSON(ptr(jsonColumn(payload)))) &&
				jsonColumn(decodeJSON(draft.RawBase)) == jsonColumn(decodeJSON(ptr(jsonColumn(base)))) &&
				jsonColumn(draft.slugs()) == jsonColumn(kept)
			if same {
				return nil
			}
			_, err = db.Table(tablePageDrafts).WhereEq("id", draft.ID).Update(ctx, values)
		}
		if err != nil {
			return err
		}

		return bumpPageLock(ctx, live.ID)
	})
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}

	return a.Equal(*b)
}

// draftSlugs are the draft's slugs with overrides laid over them, without
// those the page has already.
func (c *CMS) draftSlugs(ctx context.Context, page *PageRow, draft *pageDraft, overrides map[string]string) (map[string]string, error) {
	out := draft.slugs()
	if page.IsHome() || page.isErrorPage() {
		return map[string]string{}, nil
	}
	for locale, text := range overrides {
		if slug := pageSlug(text, locale); slug != "" {
			out[locale] = slug
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	stored, err := c.store.slugs(ctx, []int64{page.ID})
	if err != nil {
		return nil, err
	}
	for locale, slug := range out {
		if row := findSlug(stored, locale); row != nil && row.Slug == slug {
			delete(out, locale)
		}
	}

	return out, nil
}

// lockedPage runs fn on page's row, locked, in a transaction;
// errPageConflict when the row is gone or no longer at page's version.
func (c *CMS) lockedPage(ctx context.Context, page *PageRow, fn func(ctx context.Context, live *PageRow) error) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		rows, err := model.Query[PageRow]().WhereEq("id", page.ID).LockForUpdate().Get(ctx)
		if err != nil {
			return err
		}
		if len(rows) == 0 || rows[0].LockVersion != page.LockVersion {
			return errPageConflict
		}

		return fn(ctx, &rows[0])
	})
}

// publishDraft writes values (the draft's columns among them) and slugs to
// page at version expected and drops the draft, all of it or none.
// errPageConflict when the page moved on. Values that leave the page as it is
// only drop the draft: its updated_at stays.
func (c *CMS) publishDraft(ctx context.Context, page *PageRow, values db.Values, slugs map[string]string, expected int64, userID string) error {
	if expected < 0 {
		// The draft was read at page's version: a later one is not in values.
		expected = page.LockVersion
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if !pageWriteChanges(page, values) {
			moved, err := c.slugsMove(ctx, page, slugs)
			if err != nil {
				return err
			}
			if !moved {
				return c.lockedPage(ctx, page, func(ctx context.Context, live *PageRow) error { return c.dropDraft(ctx, live.ID) })
			}
		}

		return audited(ctx, auditPage, page.ID, statusEvent(page.Status, asString(values["status"])), nil, func() error {
			written, err := c.store.updatePageIf(ctx, page.ID, values, userID, expected)
			if err != nil {
				return err
			}
			if !written {
				return errPageConflict
			}
			if err := c.writePageRefs(ctx, page.ID); err != nil {
				return err
			}
			if err := c.recordSave(ctx, page, userID); err != nil {
				return err
			}
			fresh, err := c.store.page(ctx, page.ID)
			if err != nil {
				return err
			}
			if fresh == nil {
				return errPageConflict
			}
			if err := c.syncSlugs(ctx, page, fresh, slugs); err != nil {
				return err
			}

			return c.dropDraft(ctx, page.ID)
		})
	})
}

// dropDraft removes page id's draft, if any, and moves the page's version.
func (c *CMS) dropDraft(ctx context.Context, id int64) error {
	if n, err := db.Table(tablePageDrafts).WhereEq("page_id", id).Delete(ctx); err != nil || n == 0 {
		return err
	}

	return bumpPageLock(ctx, id)
}

// bumpPageLock moves a page's version with no model event: the page the site
// shows did not change.
func bumpPageLock(ctx context.Context, id int64) error {
	_, err := db.Table(tablePages).WhereEq("id", id).Update(ctx, db.Values{"lock_version": db.Raw("lock_version + 1")})

	return err
}

// discardDraft drops page's draft; its content stays a revision, so it can be
// brought back.
func (c *CMS) discardDraft(ctx context.Context, page *PageRow, userID string) error {
	return c.lockedPage(ctx, page, func(ctx context.Context, live *PageRow) error {
		draft, err := c.draftOf(ctx, live.ID)
		if err != nil || draft == nil {
			return err
		}
		shown, err := draft.over(live)
		if err != nil {
			return err
		}
		if err := c.insertRevision(ctx, shown, revisionDiscarded, userID); err != nil {
			return err
		}
		if err := c.dropDraft(ctx, live.ID); err != nil {
			return err
		}
		label := auditPage.label(rowMap(*live, "name"), live.ID, auditLocale(ctx))

		return auditEvent(ctx, auditPage.typ, live.ID, "draft_discarded", label, nil, nil, false)
	})
}

// checkPageDrafts warns of drafts left behind by a site that no longer keeps
// them: their edits neither show in the editor nor go live.
func (c *CMS) checkPageDrafts(ctx context.Context, locale string) (HealthResult, error) {
	const id = "page_drafts"
	n, err := db.Table(tablePageDrafts).Count(ctx)
	if err != nil {
		return HealthResult{}, err
	}
	count := strconv.Itoa(int(n))
	switch {
	case !c.cfg.Drafts && n > 0:
		return result(ctx, locale, id, HealthWarning, "left", "hints.left", "count", count), nil
	case !c.cfg.Drafts:
		return result(ctx, locale, id, HealthOK, "off", ""), nil
	}

	return result(ctx, locale, id, HealthOK, "ok", "", "count", count), nil
}
