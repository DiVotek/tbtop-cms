package cms

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* The pages field in the editor: its option search and the page_ref rule.
A port of PHP Pages::search/labelOf and PageRefRule. */

// pagesSearchLimit is how many pages one search offers (PHP SEARCH_LIMIT).
const pagesSearchLimit = 20

// pageRefRule is the host rule that checks each picked page exists.
const pageRefRule = "page_ref"

// Editor gives the select its page search (drafts included: an editor may
// reference a page before publishing it) and the page_ref rule. On a page's
// own type fields the page is left out of both: a page does not reference
// itself.
func (Pages) Editor(f admin.Field, ec *EditorContext) admin.Field {
	sel, ok := f.(*admin.SelectField)
	if !ok || ec.site == nil {
		return f
	}
	c, locale, except := ec.site, ec.Locale, ec.pageID
	sel.Search(func(ctx *admin.Ctx, lookup admin.Lookup) ([]admin.Choice, error) {
		return c.pageChoices(ctx, lookup, locale, except)
	}).SearchLimit(pagesSearchLimit)
	rule := pageRefRule
	if except > 0 {
		rule += ":except=" + strconv.FormatInt(except, 10)
	}
	if !slices.Contains(sel.RuleList(), rule) {
		sel.Rules(rule)
	}

	return sel
}

// pageNameRow is what a page search reads.
type pageNameRow struct {
	ID      int64   `db:"id"`
	RawName *string `db:"name"`
}

func (r pageNameRow) names() map[string]any { return asMap(decodeJSON(r.RawName)) }

// label is the name in locale, else the first non-blank one, else #id.
func (r pageNameRow) label(locale string) string {
	page := &PageRow{ID: r.ID, RawName: r.RawName}
	if name := pageName(page, locale, locale); name != "" {
		return name
	}

	return fmt.Sprintf("#%d", r.ID)
}

// pageChoices answers the pages field: the stored keys' labels, or the
// pages by the editor's order whose name in locale holds the term, case
// folded in every script.
func (c *CMS) pageChoices(ctx context.Context, lookup admin.Lookup, locale string, except int64) ([]admin.Choice, error) {
	q := db.Table(tablePages).Select("id", "name").WhereNull("deleted_at").OrderBy("sort_order").OrderBy("id")
	if lookup.Keys != nil {
		ids := pageIDs(toAnyList(lookup.Keys))
		if len(ids) == 0 {
			return []admin.Choice{}, nil
		}
		q = q.WhereIn("id", ids)
	} else if except > 0 {
		q = q.WhereNe("id", except)
	}
	rows, err := q.Get[pageNameRow](ctx)
	if err != nil {
		return nil, err
	}
	term := strings.ToLower(strings.TrimSpace(lookup.Search))
	limit := cmpOrInt(lookup.Limit, pagesSearchLimit)
	out := []admin.Choice{}
	for _, row := range rows {
		if lookup.Keys == nil && len(out) == limit {
			break
		}
		if lookup.Keys == nil && term != "" && !nameHolds(row.names(), locale, term) {
			continue
		}
		out = append(out, admin.Choice{Value: strconv.FormatInt(row.ID, 10), Label: row.label(locale)})
	}

	return out, nil
}

// nameHolds reports the name in locale contains term (already lower-cased).
func nameHolds(names map[string]any, locale, term string) bool {
	return strings.Contains(strings.ToLower(asString(names[locale])), term)
}

// pageRefCheck is the page_ref rule: each picked id is a page that exists
// (drafts and trashed ones pass, so a page that went away does not lock its
// referrers out of saving), and not the page under except=.
func (c *CMS) pageRefCheck(ctx *admin.Ctx, value any, params []string, _ string) (bool, string, error) {
	var except int64
	for _, p := range params {
		if id, ok := strings.CutPrefix(p, "except="); ok {
			except, _ = positiveID(id)
		}
	}
	items, isList := value.([]any)
	if !isList {
		if IsBlank(value) {
			return true, "", nil
		}
		items = []any{value}
	}
	var ids []int64
	for _, item := range items {
		id, ok := positiveID(item)
		if !ok || id == except {
			return false, tr(ctx, "pages.refs.invalid"), nil
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return true, "", nil
	}
	n, err := db.Table(tablePages).WhereIn("id", ids).Count(ctx)
	if err != nil {
		return false, "", err
	}
	if n != len(ids) {
		return false, tr(ctx, "pages.refs.invalid"), nil
	}

	return true, "", nil
}

func toAnyList(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}

	return out
}

func cmpOrInt(n, fallback int) int {
	if n > 0 {
		return n
	}

	return fallback
}
