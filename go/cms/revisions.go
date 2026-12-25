package cms

import (
	"context"
	"reflect"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

/* Page revisions: an immutable snapshot of a page's editorial fields on every
create ("create"), on a save that changes one of them ("save"), on a restore
("restore") and of a draft someone discards or restores over ("discard"), the newest
Revisions.Keep kept per page. A restore writes the editorial fields back, into
the page's draft where the site keeps one; status, type, subtype, parent, sort
order and slugs are never touched. */

const tableRevisions = "tbtop_page_revisions"

// revisionDiscarded is the kind of a discarded draft's snapshot: what the page
// never showed.
const revisionDiscarded = "discard"

// revisionTranslatable are the translatable columns a snapshot carries.
var revisionTranslatable = []string{"name", "title", "heading", "summary", "body"}

// revisionEditorial are the columns a save must change to be recorded.
var revisionEditorial = []string{"name", "title", "heading", "summary", "body", "image", "content", "fields", "seo", "is_indexable"}

func createPageRevisions(ctx context.Context, key UserKey) error {
	return createIfMissing(ctx, tableRevisions, func(t *schema.Blueprint) {
		t.ID()
		t.BigInteger("page_id").Unsigned()
		// No foreign key to the users table: a revision outlives its author.
		userKeyColumn(t, key, "user_id").Nullable()
		t.String("kind")
		t.JSON("payload")
		t.Timestamp("created_at").Nullable()
		t.Index("page_id", "created_at")
	})
}

// RevisionRow is a tbtop_page_revisions row.
type RevisionRow struct {
	ID         int64      `db:"id"`
	PageID     int64      `db:"page_id"`
	UserID     *string    `db:"user_id"`
	Kind       string     `db:"kind"`
	RawPayload *string    `db:"payload"`
	CreatedAt  *time.Time `db:"created_at"`
}

func (r *RevisionRow) payload() map[string]any { return asMap(decodeJSON(r.RawPayload)) }

func (c *CMS) revisionsOn() bool { return !c.cfg.Revisions.Off }

// editorial are the page's editorial values as a snapshot holds them.
func editorial(p *PageRow) map[string]any {
	out := map[string]any{}
	for _, column := range revisionTranslatable {
		out[column] = p.json(column)
	}
	var image any
	if p.Image != nil {
		image = *p.Image
	}
	out["image"] = image
	out["content"] = p.json("content")
	out["fields"] = p.json("fields")
	out["seo"] = p.json("seo")
	out["is_indexable"] = p.IsIndexable

	return out
}

// snapshotPayload is the page's editorial fields, its translations as maps
// and its status (shown, never restored).
func snapshotPayload(p *PageRow) map[string]any {
	out := editorial(p)
	for _, column := range revisionTranslatable {
		out[column] = p.Translations(column)
	}
	out["status"] = p.Status

	return out
}

// recordRevision snapshots page id as kind by userID ("" for none).
func (c *CMS) recordRevision(ctx context.Context, id int64, kind, userID string) error {
	if !c.revisionsOn() {
		return nil
	}
	page, err := c.store.page(ctx, id)
	if err != nil || page == nil {
		return err
	}

	return c.insertRevision(ctx, page, kind, userID)
}

// insertRevision snapshots page as given.
func (c *CMS) insertRevision(ctx context.Context, page *PageRow, kind, userID string) error {
	if !c.revisionsOn() {
		return nil
	}
	if err := db.Table(tableRevisions).Insert(ctx, db.Values{
		"page_id": page.ID, "user_id": userKeyValue(userID), "kind": kind, "payload": jsonColumn(snapshotPayload(page)), "created_at": now(ctx),
	}); err != nil {
		return err
	}

	return c.pruneRevisions(ctx, page.ID)
}

// recordSave snapshots a save of before's page when an editorial field changed.
func (c *CMS) recordSave(ctx context.Context, before *PageRow, userID string) error {
	if !c.revisionsOn() || before == nil {
		return nil
	}
	after, err := c.store.page(ctx, before.ID)
	if err != nil || after == nil {
		return err
	}
	if reflect.DeepEqual(editorial(before), editorial(after)) {
		return nil
	}

	return c.recordRevision(ctx, before.ID, "save", userID)
}

// pruneRevisions keeps the newest Keep rows of the page.
func (c *CMS) pruneRevisions(ctx context.Context, pageID int64) error {
	keep, err := c.revisionsQuery(pageID).Pluck[int64](ctx, "id")
	if err != nil || len(keep) == 0 {
		return err
	}
	_, err = db.Table(tableRevisions).WhereEq("page_id", pageID).WhereNotIn("id", keep).Delete(ctx)

	return err
}

// revisionsQuery are the page's revisions, newest first, as many as are kept.
func (c *CMS) revisionsQuery(pageID int64) *db.Query {
	return db.Table(tableRevisions).WhereEq("page_id", pageID).
		OrderByDesc("created_at").OrderByDesc("id").Limit(c.cfg.Revisions.Keep)
}

func (c *CMS) revisions(ctx context.Context, pageID int64) ([]RevisionRow, error) {
	return c.revisionsQuery(pageID).Get[RevisionRow](ctx)
}

// restoreRevision writes revision id's editorial fields back onto the page
// and records the restore, even when nothing changed; a page whose edits go to
// a draft gets them there. false: no such revision of this page.
func (c *CMS) restoreRevision(ctx context.Context, pageID, id int64, userID string) (bool, error) {
	row, err := firstRow[RevisionRow](ctx, db.Table(tableRevisions).WhereEq("page_id", pageID).WhereEq("id", id))
	if err != nil || row == nil {
		return false, err
	}
	payload := row.payload()
	values := db.Values{}
	for _, column := range revisionTranslatable {
		if m, ok := payload[column].(map[string]any); ok {
			values[column] = jsonColumn(m)
		}
	}
	if v, ok := payload["image"]; ok {
		values["image"] = imageColumn(v)
	}
	for _, column := range []string{"content", "fields", "seo"} {
		if v, ok := payload[column]; ok {
			if v == nil {
				values[column] = nil
			} else {
				values[column] = jsonColumn(v)
			}
		}
	}
	if v, ok := payload["is_indexable"]; ok {
		values["is_indexable"] = truthy(v)
	}
	page, err := c.store.page(ctx, pageID)
	if err != nil || page == nil {
		return false, err
	}
	draft, err := c.draftOf(ctx, pageID)
	if err != nil {
		return false, err
	}
	if c.drafting(page, draft, now(ctx)) {
		shown, err := draft.over(page)
		if err != nil {
			return false, err
		}
		next, _, err := pageAfter(shown, values)
		if err != nil {
			return false, err
		}

		return true, db.Transaction(ctx, func(ctx context.Context) error {
			// The edits it replaces were never published: this is their only copy.
			if draft != nil && pageWriteChanges(shown, values) {
				if err := c.insertRevision(ctx, shown, revisionDiscarded, userID); err != nil {
					return err
				}
			}

			return c.saveDraft(ctx, page, draftSave{next: next, userID: userID})
		})
	}
	values["updated_at"] = now(ctx)
	values["lock_version"] = db.Raw("lock_version + 1")
	if userID != "" {
		values["updated_by"] = userKeyValue(userID)
	}
	err = c.store.bumped(ctx, audited(ctx, auditPage, pageID, "revision_restored", map[string]any{"revision_id": id}, func() error {
		_, err := c.store.updatePageRow(ctx, pageID, values)

		return err
	}))
	if err != nil {
		return false, err
	}
	if err := c.writePageRefs(ctx, pageID); err != nil {
		return false, err
	}

	return true, c.recordRevision(ctx, pageID, "restore", userID)
}

// imageColumn is a snapshot's image as the column stores it: a string id or null.
func imageColumn(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		if x == "" {
			return nil
		}

		return x
	}
	if id, ok := positiveID(v); ok {
		return formatNumber(float64(id))
	}

	return nil
}
