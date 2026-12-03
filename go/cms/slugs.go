package cms

import (
	"context"
	"fmt"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/str"
)

/* A page's slugs and paths per frontend locale, written after each API save.
A port of the part of PHP PageSlugWriter a page write runs: a slug from the
author's override or the name, a numbered suffix when the path is taken, and
the children's paths moved along, and a 301 from a page's old path to its
new one (PHP PageSlugRedirects + RedirectWriter). */

const maxSlug = 120

// Slugify is PHP's Str::slug: transliterated to ASCII as Laravel does
// (Третій допис → tretii-dopis), "@" as "at", at most 120 characters.
func Slugify(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r == '@' {
			b.WriteString(" at ")

			continue
		}
		if s, ok := phpASCII[r]; ok {
			b.WriteString(s)

			continue
		}
		b.WriteString(str.ASCII(string(r)))
	}
	slug := str.Slug(strings.ReplaceAll(b.String(), "_", " "))
	if len(slug) > maxSlug {
		slug = slug[:maxSlug]
	}

	return strings.TrimRight(slug, "-")
}

func joinPath(parent, slug string) string {
	switch {
	case parent == "":
		return slug
	case slug == "":
		return parent
	}

	return parent + "/" + slug
}

// slugWriter writes slugs for one save.
type slugWriter struct {
	c        *CMS
	frontend []string
	def      string
}

// sync writes page's slug in every frontend locale; overrides are
// author-chosen slugs by locale. The children's paths follow a change.
func (w slugWriter) sync(ctx context.Context, page *PageRow, overrides map[string]string) error {
	// An error page is found by its key, never by a path.
	if page.isErrorPage() {
		return nil
	}
	stored, err := w.c.store.slugs(ctx, []int64{page.ID})
	if err != nil {
		return err
	}
	var parents []SlugRow
	if page.ParentID != nil {
		if parents, err = w.c.store.slugs(ctx, []int64{*page.ParentID}); err != nil {
			return err
		}
	}
	changed := false
	for _, locale := range w.frontend {
		existing := findSlug(stored, locale)
		base := Slugify(overrides[locale])
		switch {
		case base != "" && !page.IsHome():
		case existing != nil:
			base = existing.Slug
		default:
			base = slugBase(page, locale, w.def)
		}
		parent := ""
		if p := findSlug(parents, locale); p != nil {
			parent = p.Path
		}
		did, err := w.write(ctx, page.ID, locale, base, parent, existing)
		if err != nil {
			return err
		}
		changed = changed || did
	}
	if changed {
		return w.moveChildren(ctx, page.ID)
	}

	return nil
}

func findSlug(rows []SlugRow, locale string) *SlugRow {
	for i := range rows {
		if rows[i].Locale == locale {
			return &rows[i]
		}
	}

	return nil
}

// moveChildren re-paths the pages under parentID (their slugs kept), level by level.
func (w slugWriter) moveChildren(ctx context.Context, parentID int64) error {
	parents := []int64{parentID}
	for len(parents) > 0 {
		parent := parents[len(parents)-1]
		parents = parents[:len(parents)-1]
		parentSlugs, err := w.c.store.slugs(ctx, []int64{parent})
		if err != nil {
			return err
		}
		children, err := w.c.store.children(ctx, parent)
		if err != nil {
			return err
		}
		for i := range children {
			child := &children[i]
			if child.isErrorPage() {
				continue
			}
			stored, err := w.c.store.slugs(ctx, []int64{child.ID})
			if err != nil {
				return err
			}
			changed := false
			for _, locale := range w.frontend {
				existing := findSlug(stored, locale)
				base := slugBase(child, locale, w.def)
				if existing != nil {
					base = existing.Slug
				}
				path := ""
				if p := findSlug(parentSlugs, locale); p != nil {
					path = p.Path
				}
				did, err := w.write(ctx, child.ID, locale, base, path, existing)
				if err != nil {
					return err
				}
				changed = changed || did
			}
			if changed {
				parents = append(parents, child.ID)
			}
		}
	}

	return nil
}

// write stores base under parent, numbered (-2, -3, …) when another page
// holds the path; false when the row already says so.
func (w slugWriter) write(ctx context.Context, pageID int64, locale, base, parent string, existing *SlugRow) (bool, error) {
	slug := base
	for suffix := 2; ; suffix++ {
		path := joinPath(parent, slug)
		holder, found, err := w.c.store.pageIDByPath(ctx, locale, path)
		if err != nil {
			return false, err
		}
		if !found || holder == pageID {
			if existing != nil && existing.Slug == slug && existing.Path == path {
				return false, nil
			}

			if err := w.c.store.saveSlug(ctx, SlugRow{PageID: pageID, Locale: locale, Slug: slug, Path: path}); err != nil {
				return false, err
			}
			if existing != nil && existing.Path != path {
				if err := w.c.store.recordMove(ctx, locale, existing.Path, path); err != nil {
					return false, err
				}
			}

			return true, w.c.store.clearRedirectAt(ctx, locale, path)
		}
		slug = fmt.Sprintf("%s-%d", base, suffix)
	}
}

// slugBase is the slug a page's name gives it in locale (else in the
// default locale); page-{id} when the name gives none, empty for home.
func slugBase(page *PageRow, locale, def string) string {
	if page.IsHome() {
		return ""
	}
	names := page.Translations("name")
	name := asString(names[locale])
	if name == "" {
		name = asString(names[def])
	}
	if slug := Slugify(name); slug != "" {
		return slug
	}

	return fmt.Sprintf("page-%d", page.ID)
}

// saveSlug writes the page's slug row in a locale, inserting or replacing it.
func (s store) saveSlug(ctx context.Context, row SlugRow) error {
	at := now(ctx)
	n, err := db.Table(tableSlugs).WhereEq("page_id", row.PageID).WhereEq("locale", row.Locale).
		Update(ctx, db.Values{"slug": row.Slug, "path": row.Path, "updated_at": at})
	if err != nil || n > 0 {
		return s.bumped(ctx, err)
	}

	return s.bumped(ctx, db.Table(tableSlugs).Insert(ctx, db.Values{
		"page_id": row.PageID, "locale": row.Locale, "slug": row.Slug, "path": row.Path, "created_at": at, "updated_at": at,
	}))
}

// recordMove is PHP RedirectWriter::recordMove: the automatic redirects that
// led to from now lead to to, and from itself redirects (301) to to.
func (store) recordMove(ctx context.Context, locale, from, to string) error {
	from, to = normalizePath(from), normalizePath(to)
	if from == "" || from == to {
		return nil
	}
	at := now(ctx)
	if _, err := db.Table(tableRedirects).WhereEq("locale", locale).WhereEq("is_auto", true).WhereEq("to_path", from).
		Update(ctx, db.Values{"to_path": to, "updated_at": at}); err != nil {
		return err
	}
	n, err := db.Table(tableRedirects).WhereEq("locale", locale).WhereEq("from_path", from).
		Update(ctx, db.Values{"to_path": to, "status_code": 301, "is_auto": true, "updated_at": at})
	if err != nil || n > 0 {
		return err
	}

	id, err := db.Table(tableRedirects).InsertGetID(ctx, db.Values{
		"locale": locale, "from_path": from, "to_path": to, "status_code": 301, "is_auto": true, "created_at": at, "updated_at": at,
	})
	if err != nil {
		return err
	}

	return auditCreated(ctx, auditRedirect, id, "", nil)
}

// clearRedirectAt drops the redirects from path in locale: a page lives there now.
func (store) clearRedirectAt(ctx context.Context, locale, path string) error {
	_, err := db.Table(tableRedirects).WhereEq("locale", locale).WhereEq("from_path", normalizePath(path)).Delete(ctx)

	return err
}
