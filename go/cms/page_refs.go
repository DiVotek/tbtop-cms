package cms

import (
	"context"
	"fmt"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/schema"
)

/* The page references index and empty archives, a port of PHP PageRefIndex,
EmptyArchives and cms:page-refs:rebuild. tbtop_page_refs holds one row per id
a page's type field of the pages kind stores, so "which live pages pick this
one through field X" is an indexed lookup instead of a scan of every page's
fields. Only type fields are indexed, never block data; a trashed source
keeps its rows (a restore brings them back, readers ask for live pages). */

const tablePageRefs = "tbtop_page_refs"

// ArchiveType names the pages field through which other pages pick pages of
// this type ("tags" for a tag type). A page of such a type is an archive:
// while no live page picks it through that field, it is noindex and left out
// of the sitemap, so empty tag pages do not dilute the site. Optional on a
// [PageType]; a subtype answers for its own pages.
type ArchiveType interface{ ArchiveOf() string }

func createPageRefs(ctx context.Context) error {
	return createIfMissing(ctx, tablePageRefs, func(t *schema.Blueprint) {
		t.ID()
		// The referencing page; its rows go with it on a force delete.
		t.BigInteger("page_id").Unsigned()
		t.Foreign("page_id").References(tablePages, "id").CascadeOnDelete()
		// The pages-kind field on the source page's type.
		t.String("field")
		// No foreign key: a stored id may outlive its page, and readers ask for live pages anyway.
		t.BigInteger("target_id").Unsigned()
		t.Integer("position").Unsigned()
		t.Index("target_id", "field")
		t.Index("page_id")
	})
}

// pageRefSource is what the index reads off a page, trashed ones included.
type pageRefSource struct {
	ID        int64   `db:"id"`
	Type      string  `db:"type"`
	Subtype   *string `db:"subtype"`
	RawFields *string `db:"fields"`
}

func (p pageRefSource) row() *PageRow {
	return &PageRow{ID: p.ID, Type: p.Type, Subtype: p.Subtype, RawFields: p.RawFields}
}

// writePageRefs rewrites the index rows of page id after a save.
func (c *CMS) writePageRefs(ctx context.Context, id int64) error {
	sources, err := db.Table(tablePages).Select("id", "type", "subtype", "fields").WhereEq("id", id).Limit(1).Get[pageRefSource](ctx)
	if err != nil || len(sources) == 0 {
		return err
	}
	rows := c.pageRefRows(sources[0].row())

	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Table(tablePageRefs).WhereEq("page_id", id).Delete(ctx); err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}

		return db.Table(tablePageRefs).Insert(ctx, rows...)
	})
}

// RebuildPageRefs recomputes the whole index from every page's type fields,
// trashed pages included; it returns the rows written.
func (c *CMS) RebuildPageRefs(ctx context.Context) (int, error) {
	count := 0
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Table(tablePageRefs).Delete(ctx); err != nil {
			return err
		}
		sources, err := db.Table(tablePages).Select("id", "type", "subtype", "fields").OrderBy("id").Get[pageRefSource](ctx)
		if err != nil {
			return err
		}
		var rows []db.Values
		for _, s := range sources {
			rows = append(rows, c.pageRefRows(s.row())...)
		}
		for start := 0; start < len(rows); start += 500 {
			if err := db.Table(tablePageRefs).Insert(ctx, rows[start:min(start+500, len(rows))]...); err != nil {
				return err
			}
		}
		count = len(rows)

		return nil
	})

	return count, err
}

// pageRefRows are the index rows of page: one per id each pages-kind type
// field stores, in order. A page never references itself.
func (c *CMS) pageRefRows(page *PageRow) []db.Values {
	stored := page.Fields()
	var rows []db.Values
	for _, name := range c.pagesFieldNames(page) {
		for position, target := range pageIDs(stored[name]) {
			if target == page.ID {
				continue
			}
			rows = append(rows, db.Values{"page_id": page.ID, "field": name, "target_id": target, "position": position})
		}
	}

	return rows
}

// pagesFieldNames are the page's type fields of the pages kind. A name the
// subtype shares with its base counts as the subtype declares it.
func (c *CMS) pagesFieldNames(page *PageRow) []string {
	declared := map[string]bool{}
	var order []string
	for _, t := range c.typesOf(page) {
		for _, f := range formFields(t.pageType.Fields(admin.NewS(nil))) {
			name := f.FieldName()
			if _, seen := declared[name]; !seen {
				order = append(order, name)
			}
			declared[name] = infoOf(f, false).resolver == (Pages{}).Kind()
		}
	}
	var out []string
	for _, name := range order {
		if declared[name] {
			out = append(out, name)
		}
	}

	return out
}

// archiveField is the pages field page is an archive of: its subtype's,
// else its base type's; "" for a page that is no archive.
func (c *CMS) archiveField(page *PageRow) string {
	field := ""
	for _, t := range c.typesOf(page) {
		if a, ok := t.pageType.(ArchiveType); ok && a.ArchiveOf() != "" {
			field = a.ArchiveOf()
		}
	}

	return field
}

// pickedTargets are the ids live pages (at at) pick through field; only
// target when it is not zero.
func (store) pickedTargets(ctx context.Context, field string, target int64, at time.Time) (map[int64]bool, error) {
	q := db.Table(tablePageRefs).
		Join(tablePages, tablePages+".id", "=", tablePageRefs+".page_id").
		Select(tablePageRefs+".target_id", tablePages+".status", tablePages+".published_at", tablePages+".unpublish_at").
		WhereEq(tablePageRefs+".field", field).
		WhereNull(tablePages+".deleted_at").
		WhereEq(tablePages+".status", "published")
	if target != 0 {
		q = q.WhereEq(tablePageRefs+".target_id", target)
	}
	rows, err := q.Get[struct {
		TargetID    int64      `db:"target_id"`
		Status      string     `db:"status"`
		PublishedAt *time.Time `db:"published_at"`
		UnpublishAt *time.Time `db:"unpublish_at"`
	}](ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for _, r := range rows {
		if (&PageRow{Status: r.Status, PublishedAt: r.PublishedAt, UnpublishAt: r.UnpublishAt}).IsLive(at) {
			out[r.TargetID] = true
		}
	}

	return out, nil
}

// isEmptyArchive reports an archive page no live page picks.
func (c *CMS) isEmptyArchive(ctx context.Context, page *PageRow) (bool, error) {
	field := c.archiveField(page)
	if field == "" {
		return false, nil
	}
	picked, err := c.store.pickedTargets(ctx, field, page.ID, now(ctx))

	return !picked[page.ID], err
}

// withoutEmptyArchives drops the empty archives from pages (the sitemap's).
func (c *CMS) withoutEmptyArchives(ctx context.Context, pages []PageRow, at time.Time) ([]PageRow, error) {
	picked := map[string]map[int64]bool{}
	out := pages[:0]
	for _, p := range pages {
		field := c.archiveField(&p)
		if field == "" {
			out = append(out, p)

			continue
		}
		if picked[field] == nil {
			targets, err := c.store.pickedTargets(ctx, field, 0, at)
			if err != nil {
				return nil, err
			}
			picked[field] = targets
		}
		if picked[field][p.ID] {
			out = append(out, p)
		}
	}

	return out, nil
}

// pageRefsRebuildCommand is cms:page-refs:rebuild.
type pageRefsRebuildCommand struct{}

func (pageRefsRebuildCommand) Name() string { return "cms:page-refs:rebuild" }
func (pageRefsRebuildCommand) Description() string {
	return "Recompute the page references index (tbtop_page_refs) from every page's type fields."
}

func (pageRefsRebuildCommand) Run(ctx context.Context, cmd *console.Console) error {
	n, err := From(ctx).RebuildPageRefs(ctx)
	if err != nil {
		return err
	}
	cmd.Info(fmt.Sprintf("Rebuilt the page references index: %d reference(s).", n))

	return nil
}
