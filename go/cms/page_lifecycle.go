package cms

import (
	"context"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"go.laravel.com/db"
	"go.laravel.com/storage"
)

/* A page's life in the admin: create, duplicate, trash, restore and delete for
good. */

// syncSlugs writes page's slugs in every frontend locale (see slugWriter.sync).
func (c *CMS) syncSlugs(ctx context.Context, before, page *PageRow, overrides map[string]string) error {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return err
	}
	l := newAPILocales(languages)

	return slugWriter{c: c, frontend: l.active, def: l.def}.sync(ctx, before, page, overrides)
}

// newPage is the create form: a draft of typ under parentID.
type newPage struct {
	Name     map[string]any
	Slugs    map[string]string
	Type     string
	Subtype  *string
	ParentID *int64
}

// createPage inserts a draft and writes its slugs, both or neither; the
// placement is checked first.
func (c *CMS) createPage(ctx context.Context, t translate, in newPage, userID string) (id int64, msg string, err error) {
	err = db.Transaction(ctx, func(ctx context.Context) error {
		id, msg, err = c.insertNewPage(ctx, t, in, userID)

		return err
	})

	return id, msg, err
}

func (c *CMS) insertNewPage(ctx context.Context, t translate, in newPage, userID string) (int64, string, error) {
	if msg := c.sourceTypeRefusal(t, in.Type); msg != "" {
		return 0, msg, nil
	}
	msg, err := c.checkPlacement(ctx, t, placement{typ: in.Type, parentID: in.ParentID})
	if msg != "" || err != nil {
		return 0, msg, err
	}
	w := newPageWrite(&PageRow{Type: in.Type, Subtype: in.Subtype, ParentID: in.ParentID, Status: "draft", IsIndexable: true})
	if w.content, err = c.starterContent(ctx, in.Type, in.ParentID); err != nil {
		return 0, "", err
	}
	if len(w.content) == 0 {
		w.content = c.templateContent(&PageRow{Type: in.Type, Subtype: in.Subtype, ParentID: in.ParentID, Status: "draft"})
	}
	for locale, name := range in.Name {
		if s, ok := name.(string); ok && s != "" {
			w.set("name", locale, s)
		}
	}
	id, err := c.store.insertPage(ctx, w, userID)
	if err != nil {
		return 0, "", err
	}
	if err := c.recordRevision(ctx, id, "create", userID); err != nil {
		return 0, "", err
	}
	page, err := c.store.page(ctx, id)
	if err != nil || page == nil {
		return id, "", err
	}
	if err := c.syncSlugs(ctx, nil, page, in.Slugs); err != nil {
		return id, "", err
	}

	return id, "", auditCreated(ctx, auditPage, id, "created", nil)
}

// translate is a lang lookup in the editor's locale.
type translate = func(key string, pairs ...string) string

// duplicatePage copies a page as an ordinary draft named "… (copy)", last among
// its siblings. The copy's place is checked as a new page's is; the message is
// why it is refused, "" when it is made.
func (c *CMS) duplicatePage(ctx context.Context, t translate, id int64, userID string) (copyID int64, msg string, err error) {
	err = db.Transaction(ctx, func(ctx context.Context) error {
		copyID, msg, err = c.insertCopy(ctx, t, id, userID)

		return err
	})

	return copyID, msg, err
}

func (c *CMS) insertCopy(ctx context.Context, t translate, id int64, userID string) (int64, string, error) {
	src, err := c.store.page(ctx, id)
	if err != nil || src == nil {
		return 0, "", err
	}
	// A copy would stand for the same source object.
	if msg := c.sourceTypeRefusal(t, src.Type); msg != "" {
		return 0, msg, nil
	}
	// The site has one of each, found by its key: a copy would do nothing.
	if src.isService() {
		return 0, t("pages.validation.duplicate_system"), nil
	}
	if msg, err := c.checkPlacement(ctx, t, placement{typ: src.Type, parentID: src.ParentID}); msg != "" || err != nil {
		return 0, msg, err
	}
	extra, err := db.Table(tablePages).Select("source_id", "starter_blocks").WhereEq("id", id).Limit(1).Get[struct {
		SourceID      *string `db:"source_id"`
		StarterBlocks *string `db:"starter_blocks"`
	}](ctx)
	if err != nil || len(extra) == 0 {
		return 0, "", err
	}
	names := src.Translations("name")
	for locale, v := range names {
		if s, _ := v.(string); s != "" {
			names[locale] = s + " " + lang.T(ctx, locale, "pages.duplicate.name_suffix")
		}
	}
	sort, err := c.store.nextSortOrder(ctx, src.ParentID)
	if err != nil {
		return 0, "", err
	}
	at := now(ctx)
	copyID, err := c.store.createPage(ctx, db.Values{
		"type": src.Type, "subtype": src.Subtype, "source_id": extra[0].SourceID, "parent_id": src.ParentID,
		"status": "draft", "published_at": nil, "unpublish_at": nil,
		"content": src.RawContent, "starter_blocks": extra[0].StarterBlocks, "fields": src.RawFields,
		"name": jsonColumn(names), "title": src.RawTitle, "heading": src.RawHeading, "summary": src.RawSummary,
		"body": src.RawBody, "image": src.Image, "seo": src.RawSeo, "is_indexable": src.IsIndexable,
		"is_system": false, "system_key": nil, "error_class": nil, "sort_order": sort, "lock_version": 0,
		"created_by": userKeyValue(userID), "updated_by": userKeyValue(userID), "created_at": at, "updated_at": at,
	})
	if err != nil {
		return 0, "", err
	}
	if err := c.writePageRefs(ctx, copyID); err != nil {
		return 0, "", err
	}
	if err := c.recordRevision(ctx, copyID, "create", userID); err != nil {
		return 0, "", err
	}
	page, err := c.store.page(ctx, copyID)
	if err != nil || page == nil {
		return copyID, "", err
	}
	if err := c.syncSlugs(ctx, nil, page, nil); err != nil {
		return copyID, "", err
	}

	return copyID, "", auditCreated(ctx, auditPage, copyID, "duplicated", map[string]any{"source_page_id": id})
}

// nextSortOrder is one past the largest sort_order of the live pages under
// parent, 0 for the first: one aggregate, not every sibling's order, so a
// sync creating thousands of top-level pages stays linear.
func (store) nextSortOrder(ctx context.Context, parent *int64) (int64, error) {
	q := db.Table(tablePages).WhereNull("deleted_at")
	if parent == nil {
		q = q.WhereNull("parent_id")
	} else {
		q = q.WhereEq("parent_id", *parent)
	}
	top, err := q.Max[*int64](ctx, "sort_order")
	if err != nil || top == nil {
		return 0, err
	}

	return *top + 1, nil
}

// trashPageChecked moves a page to the trash: never a system page or one
// with live children. It keeps its slugs, so its paths stay taken.
// The message is why it is refused, "" when it is done.
func (c *CMS) trashPageChecked(ctx context.Context, t translate, page *PageRow, userID string) (string, error) {
	if page.IsSystem {
		return t("pages.validation.delete_system"), nil
	}
	has, err := db.Table(tablePages).WhereEq("parent_id", page.ID).WhereNull("deleted_at").Exists(ctx)
	if err != nil {
		return "", err
	}
	if has {
		return t("pages.validation.delete_has_children"), nil
	}

	return "", audited(ctx, auditPage, page.ID, "deleted", nil, func() error { return c.store.trashPage(ctx, page.ID, userID) })
}

// moveStatus is a publish or an unpublish of page, logged as one: write moves
// the row to status. A page taken off the site does not come back by itself:
// its draft stays, without a date.
func (c *CMS) moveStatus(ctx context.Context, page *PageRow, status string, write func(ctx context.Context) error) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		return audited(ctx, auditPage, page.ID, statusEvent(page.Status, status), nil, func() error {
			if err := write(ctx); err != nil || status == "published" {
				return err
			}

			return c.unscheduleDraft(ctx, page.ID)
		})
	})
}

// trashedPage is a page in the trash, nil when there is none.
func (store) trashedPage(ctx context.Context, id int64) (*PageRow, error) {
	return firstRow[PageRow](ctx, db.Table(tablePages).Select(pageColumns...).WhereEq("id", id).WhereNotNull("deleted_at"))
}

// restorePage takes a page out of the trash: refused while its parent is
// there, and checked against the tree as it is now. It kept its slugs: sync
// puts them under the parent's current path and adds locales opened since,
// and a redirect someone saved on its paths meanwhile goes once it is live.
func (c *CMS) restorePage(ctx context.Context, t translate, page *PageRow) (msg string, err error) {
	trashed := page.DeletedAt
	err = db.Transaction(ctx, func(ctx context.Context) error {
		msg, err = c.untrashPage(ctx, t, page)

		return err
	})
	if err != nil {
		page.DeletedAt = trashed
	}

	return msg, err
}

func (c *CMS) untrashPage(ctx context.Context, t translate, page *PageRow) (string, error) {
	if page.ParentID != nil {
		parentTrashed, err := db.Table(tablePages).WhereEq("id", *page.ParentID).WhereNotNull("deleted_at").Exists(ctx)
		if err != nil {
			return "", err
		}
		if parentTrashed {
			return t("pages.validation.restore_parent_trashed"), nil
		}
	}
	msg, err := c.checkPlacement(ctx, t, placement{id: page.ID, typ: page.Type, parentID: page.ParentID, parentChanged: true})
	if msg != "" || err != nil {
		return msg, err
	}
	err = c.store.bumped(ctx, audited(ctx, auditPage, page.ID, "restored", nil, func() error {
		_, err := c.store.updatePageRow(ctx, page.ID, db.Values{"deleted_at": nil, "updated_at": now(ctx)})

		return err
	}))
	if err != nil {
		return "", err
	}
	page.DeletedAt = nil

	return "", c.syncSlugs(ctx, page, page, nil)
}

// clearRedirectsAtPage drops the redirects from the paths of a page that went
// live with its slugs as they were.
func (c *CMS) clearRedirectsAtPage(ctx context.Context, id int64) error {
	rows, err := c.store.slugs(ctx, []int64{id})
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := c.store.clearRedirectAt(ctx, row.Locale, row.Path); err != nil {
			return err
		}
	}

	return nil
}

// forceDeletePage removes a trashed page for good: never a system page or
// one with children, trashed ones included.
func (c *CMS) forceDeletePage(ctx context.Context, t translate, page *PageRow) (string, error) {
	if page.IsSystem {
		return t("pages.validation.delete_system"), nil
	}
	has, err := db.Table(tablePages).WhereEq("parent_id", page.ID).Exists(ctx)
	if err != nil {
		return "", err
	}
	if has {
		return t("pages.validation.delete_has_children"), nil
	}

	return "", c.store.bumped(ctx, audited(ctx, auditPage, page.ID, "force_deleted", nil, func() error {
		for _, table := range []string{tableSlugs, tablePageRefs, tablePageDrafts} {
			if _, err := db.Table(table).WhereEq("page_id", page.ID).Delete(ctx); err != nil {
				return err
			}
		}
		if err := c.store.deletePageRow(ctx, page.ID); err != nil {
			return err
		}

		return db.AfterCommit(ctx, func(ctx context.Context) error {
			if err := storage.Use(c.mediaDisk()).DeleteDirectory(ctx, ogPageDir(page.ID)); err != nil {
				report(ctx, err, "deleting a page's OG images", "cms.page.id", page.ID)
			}

			return nil
		})
	}))
}
