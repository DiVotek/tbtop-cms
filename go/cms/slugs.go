package cms

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/str"
)

/* A page's slugs and paths per frontend locale, written after each API save. */

const maxSlug = 120

// Slugify is Laravel's Str::slug(text, '-', language): transliterated to ASCII
// as Laravel does for that language (uk: Щастя → shchastia, ru: schastya, en:
// shhastia), "@" as "at", every other character that is not a letter, digit,
// space or dash dropped, and runs of spaces and dashes joined by one dash.
// language "" keeps the text's letters as they are (Щастя → щастя); a language
// voku/portable-ascii has no table for slugs as "en". Use the page's locale for
// a heading anchor.
func Slugify(text, language string) string {
	if language != "" {
		text = phpASCIIFor(text, language)
	}
	text = underscoreRun.ReplaceAllString(text, "-")
	text = strings.ReplaceAll(text, "@", "-at-")
	text = notSlugChar.ReplaceAllString(strings.ToLower(text), "")
	text = slugSeparatorRun.ReplaceAllString(text, "-")

	return strings.Trim(text, "-")
}

var (
	underscoreRun    = regexp.MustCompile(`_+`)
	notSlugChar      = regexp.MustCompile(`[^-\pL\pN\s]+`)
	slugSeparatorRun = regexp.MustCompile(`[-\s]+`)
)

// pageSlug is a page's slug from a name or an override written in language:
// Slugify in that language (uk: Чохол → chokhol), cut to 120 characters.
func pageSlug(text, language string) string {
	slug := Slugify(text, language)
	if len(slug) > maxSlug {
		slug = slug[:maxSlug]
	}

	return strings.TrimRight(slug, "-")
}

// phpASCIIFor is Laravel's Str::ascii(text, language): one strtr over every
// language's table with the language's own on top, so at each position the
// longest key wins, the language's entry (own) before a run every language
// reads (phpASCIIRuns); a character neither has goes through the "en" table.
// It runs before Slugify lowers the case: "Ьо" and "ьо" are
// separate keys.
func phpASCIIFor(text, language string) string {
	own := phpASCIIByLanguage[asciiLanguage(language)]
	runes := []rune(text)
	var b strings.Builder
	for i := 0; i < len(runes); {
		if n, to, ok := matchKey(own, runes[i:]); ok {
			b.WriteString(to)
			i += n

			continue
		}
		r := runes[i]
		i++
		if s, ok := phpASCII[r]; ok {
			b.WriteString(s)

			continue
		}
		b.WriteString(str.ASCII(string(r)))
	}

	return b.String()
}

// matchKey is the longest key that starts runes, own's or phpASCIIRuns'
// (own wins a key both have).
func matchKey(own map[string]string, runes []rune) (int, string, bool) {
	for n := min(longestASCIIKey, len(runes)); n >= 1; n-- {
		key := string(runes[:n])
		if to, ok := own[key]; ok {
			return n, to, true
		}
		if to, ok := phpASCIIRuns[key]; ok && n > 1 {
			return n, to, true
		}
	}

	return 0, "", false
}

// longestASCIIKey is the most characters a key of the generated tables has.
var longestASCIIKey = func() int {
	longest := 1
	for key := range phpASCIIRuns {
		longest = max(longest, utf8.RuneCountInString(key))
	}
	for _, own := range phpASCIIByLanguage {
		for key := range own {
			longest = max(longest, utf8.RuneCountInString(key))
		}
	}

	return longest
}()

// asciiLanguage is voku ASCII::get_language: lower case, "-" as "_", and a
// doubled code folded (de_DE → de; uk_UA stays uk_ua, a language with no table).
func asciiLanguage(language string) string {
	if !strings.ContainsAny(language, "_-") {
		return strings.ToLower(language)
	}
	language = strings.ReplaceAll(strings.ToLower(language), "-", "_")
	if first, rest, _ := strings.Cut(language, "_"); first == rest {
		return first
	}

	return language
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
// author-chosen slugs by locale. The children's paths follow a change. before
// is the page as it was until this save (nil for a new one): a path nobody
// could open leaves no redirect. A live page's paths lose theirs.
func (w slugWriter) sync(ctx context.Context, before, page *PageRow, overrides map[string]string) error {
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
		base := pageSlug(overrides[locale], locale)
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
		did, err := w.write(ctx, before, page, locale, base, parent, existing)
		if err != nil {
			return err
		}
		changed = changed || did
	}
	if !changed {
		return nil
	}
	if err := w.c.store.refuseCycle(ctx, page); err != nil {
		return err
	}

	return w.moveChildren(ctx, page.ID)
}

// errPageCycle: the page stands under itself.
var errPageCycle = errors.New("cms: the page sits under one of its own subpages")

// refuseCycle is errPageCycle when page's parents lead back to it: two moves
// at once can each be fine alone. The rows are read locked, so that the later
// of the two sees the other's.
func (store) refuseCycle(ctx context.Context, page *PageRow) error {
	seen := map[int64]bool{}
	for next := page.ParentID; next != nil && !seen[*next]; {
		if *next == page.ID {
			return errPageCycle
		}
		seen[*next] = true
		rows, err := db.Table(tablePages).WhereEq("id", *next).LockForUpdate().Pluck[*int64](ctx, "parent_id")
		if err != nil || len(rows) == 0 {
			return err
		}
		next = rows[0]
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
	// A loop in the stored tree ends the walk instead of growing its paths.
	seen := map[int64]bool{parentID: true}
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
			if child.isErrorPage() || seen[child.ID] {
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
				did, err := w.write(ctx, child, child, locale, base, path, existing)
				if err != nil {
					return err
				}
				changed = changed || did
			}
			if changed {
				seen[child.ID] = true
				parents = append(parents, child.ID)
			}
		}
	}

	return nil
}

// write stores base under parent, numbered (-2, -3, …) when another page
// holds the path; false when the row already says so.
func (w slugWriter) write(ctx context.Context, before, page *PageRow, locale, base, parent string, existing *SlugRow) (bool, error) {
	slug, at := base, now(ctx)
	// A draft leaves the redirect at its path to the visitors until it is live.
	clearAt := func(path string) error {
		if !page.IsLive(at) {
			return nil
		}

		return w.c.store.clearRedirectAt(ctx, locale, path)
	}
	for suffix := 2; ; suffix++ {
		path := joinPath(parent, slug)
		holder, found, err := w.c.store.pageIDByPath(ctx, locale, path)
		if err != nil {
			return false, err
		}
		if !found || holder == page.ID {
			if existing != nil && existing.Slug == slug && existing.Path == path {
				return false, clearAt(path)
			}

			if err := w.c.store.saveSlug(ctx, SlugRow{PageID: page.ID, Locale: locale, Slug: slug, Path: path}); err != nil {
				return false, err
			}
			oldPath := ""
			if existing != nil && existing.Path != path {
				if before != nil && before.wasOnSite(at) {
					if err := w.c.store.recordMove(ctx, locale, existing.Path, path); err != nil {
						return false, err
					}
				}
				oldPath = existing.Path
			}
			if err := w.c.indexNowPathChanged(ctx, page.ID, locale, oldPath); err != nil {
				return false, err
			}

			return true, clearAt(path)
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
	name, language := asString(names[locale]), locale
	if name == "" {
		name, language = asString(names[def]), def
	}
	if slug := pageSlug(name, language); slug != "" {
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

// recordMove makes the automatic redirects that led to from lead to to, and
// from itself redirect (301) to to.
func (store) recordMove(ctx context.Context, locale, from, to string) error {
	from, to = redirectPath(from), redirectPath(to)
	if from == "" || from == to {
		return nil
	}
	at := now(ctx)
	if _, err := db.Table(tableRedirects).WhereEq("locale", locale).WhereEq("is_auto", true).WhereEq("to_path", from).
		Update(ctx, db.Values{"to_path": to, "updated_at": at}); err != nil {
		return err
	}
	// Those that led to from with a query ("?variant=…") keep it on to.
	if !strings.Contains(to, "?") {
		withQuery, err := db.Table(tableRedirects).Select("id", "to_path").WhereEq("locale", locale).WhereEq("is_auto", true).
			WhereLike("to_path", from+"?%", true).Get[RedirectRow](ctx)
		if err != nil {
			return err
		}
		for _, r := range withQuery {
			if !strings.HasPrefix(r.ToPath, from+"?") { // LIKE's _ matches any one character
				continue
			}
			if _, err := db.Table(tableRedirects).WhereEq("id", r.ID).
				Update(ctx, db.Values{"to_path": to + strings.TrimPrefix(r.ToPath, from), "updated_at": at}); err != nil {
				return err
			}
		}
	}
	// One that now leads from to to itself ("b" → "b", "b" → "b?variant=x"), or
	// back to from, would loop: it goes.
	if base, _, _ := strings.Cut(to, "?"); base != "" {
		loops, err := db.Table(tableRedirects).Select("id", "to_path").WhereEq("locale", locale).
			WhereEq("from_path", base).Get[RedirectRow](ctx)
		if err != nil {
			return err
		}
		for _, r := range loops {
			if leads, _, _ := strings.Cut(r.ToPath, "?"); leads != base && leads != from {
				continue
			}
			if _, err := db.Table(tableRedirects).WhereEq("id", r.ID).Delete(ctx); err != nil {
				return err
			}
		}
	}
	n, err := db.Table(tableRedirects).WhereEq("locale", locale).WhereEq("from_path", from).
		Update(ctx, db.Values{"to_path": to, "status_code": 301, "is_auto": true, "updated_at": at})
	if err != nil || n > 0 {
		return err
	}

	id, err := createRow[RedirectRow](ctx, db.Values{
		"locale": locale, "from_path": from, "to_path": to, "status_code": 301, "is_auto": true, "created_at": at, "updated_at": at,
	})
	if err != nil {
		return err
	}

	return auditCreated(ctx, auditRedirect, id, "", nil)
}

// clearRedirectAt drops the redirects from path in locale: a page lives there now.
func (store) clearRedirectAt(ctx context.Context, locale, path string) error {
	_, err := db.Table(tableRedirects).WhereEq("locale", locale).WhereEq("from_path", redirectPath(path)).Delete(ctx)

	return err
}
