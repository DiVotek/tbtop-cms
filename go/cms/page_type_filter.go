package cms

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* Which pages a pages field offers, and the pages a subtype change would
strand. A port of PHP Pages::of, PageTypeFilter, StrandedReferrers and
PageSubtypeChange. */

// pageTypesOption is the pages field option that keeps its PagesOf pairs.
const pageTypesOption = "pageTypes"

// PagesOf limits a pages field to pages of the given types, each "type" (any
// subtype) or "type/subtype"; calling it again adds pairs, and a field it
// never sees offers every page. The filter narrows the field's search only: a
// page picked before it was retyped still saves and still reaches the site.
//
//	cms.PagesOf(cms.Field[cms.Pages](s, "topics"), "category/topic").Label("Topics")
func PagesOf(field *admin.SelectField, pairs ...string) *admin.SelectField {
	have, _ := field.Option(pageTypesOption).([]string)
	out := slices.Clone(have)
	for _, pair := range pairs {
		checkTypePair(pair)
		if !slices.Contains(out, pair) {
			out = append(out, pair)
		}
	}

	return field.Set(pageTypesOption, out)
}

// checkTypePair panics on a pair that is not "type" or "type/subtype".
func checkTypePair(pair string) {
	typ, sub, hasSub := strings.Cut(pair, "/")
	if typ == "" || strings.Contains(pair, ",") || (hasSub && (sub == "" || strings.Contains(sub, "/"))) {
		panic(fmt.Sprintf("cms: PagesOf: %q is not a type or type/subtype pair", pair))
	}
}

// pageTypeFilter are the type/subtype pairs a pages field accepts; none
// accepts any page.
type pageTypeFilter []string

func typeFilterOf(f admin.Field) pageTypeFilter {
	pairs, _ := access(f).Option(pageTypesOption).([]string)

	return pairs
}

// accepts reports a page of typ/sub as one the field offers.
func (f pageTypeFilter) accepts(typ, sub string) bool {
	return len(f) == 0 || slices.Contains(f, typ) || (sub != "" && slices.Contains(f, typ+"/"+sub))
}

// apply narrows a pages query to the accepted pairs.
func (f pageTypeFilter) apply(q *db.Query) *db.Query {
	if len(f) == 0 {
		return q
	}

	return q.WhereGroup(func(group *db.Query) *db.Query {
		for _, pair := range f {
			typ, sub, hasSub := strings.Cut(pair, "/")
			group = group.OrWhereGroup(func(one *db.Query) *db.Query {
				one = one.WhereEq("type", typ)
				if hasSub {
					one = one.WhereEq("subtype", sub)
				}

				return one
			})
		}

		return group
	})
}

// pagesFieldFilters are the page's pages-kind type fields with their filters,
// a subtype's declaration winning over its base's for a shared name.
func (c *CMS) pagesFieldFilters(page *PageRow) map[string]pageTypeFilter {
	out := map[string]pageTypeFilter{}
	for _, t := range c.typesOf(page) {
		for _, f := range formFields(t.pageType.Fields(admin.NewS(nil))) {
			if infoOf(f, false).resolver == (Pages{}).Kind() {
				out[f.FieldName()] = typeFilterOf(f)
			} else {
				delete(out, f.FieldName())
			}
		}
	}

	return out
}

// strandedReferrers are, per candidate subtype of target ("" for none), the
// pages that reference target through a pages field accepting it as stored
// but not as that subtype. Trashed referrers are left out, drafts are not; a
// candidate that strands nobody is left out.
func (c *CMS) strandedReferrers(ctx context.Context, target *PageRow, subtypes []string) (map[string][]PageRow, error) {
	refs, err := db.Table(tablePageRefs).Select("page_id", "field").WhereEq("target_id", target.ID).Get[struct {
		PageID int64  `db:"page_id"`
		Field  string `db:"field"`
	}](ctx)
	if err != nil || len(refs) == 0 {
		return nil, err
	}
	fieldsOf := map[int64][]string{}
	var ids []int64
	for _, r := range refs {
		if !slices.Contains(ids, r.PageID) {
			ids = append(ids, r.PageID)
		}
		if !slices.Contains(fieldsOf[r.PageID], r.Field) {
			fieldsOf[r.PageID] = append(fieldsOf[r.PageID], r.Field)
		}
	}
	pages, err := db.Table(tablePages).Select("id", "type", "subtype", "name", "sort_order").WhereIn("id", ids).
		WhereNull("deleted_at").OrderBy("sort_order").OrderBy("id").Get[PageRow](ctx)
	if err != nil {
		return nil, err
	}
	typ, stored := target.Type, target.subtype()
	out := map[string][]PageRow{}
	for _, page := range pages {
		filters := c.pagesFieldFilters(&page)
		for _, sub := range subtypes {
			for _, name := range fieldsOf[page.ID] {
				filter, ok := filters[name]
				if ok && filter.accepts(typ, stored) && !filter.accepts(typ, sub) {
					out[sub] = append(out[sub], page)

					break
				}
			}
		}
	}

	return out, nil
}

// strandedListed is how many referrer names a subtype-change confirm lists.
const strandedListed = 10

// subtypeChangeConfirms are the save confirms of subtype picks that strand
// referencing pages, each under the condition the pick holds (the type kept).
func (c *CMS) subtypeChangeConfirms(ctx *admin.Ctx, page *PageRow) ([]saveConfirm, error) {
	stored := page.subtype()
	var picks []string
	if stored != "" {
		picks = append(picks, "")
	}
	for _, e := range c.subtypesOf(page.Type) {
		if e.key != stored {
			picks = append(picks, e.key)
		}
	}
	if len(picks) == 0 {
		return nil, nil
	}
	stranded, err := c.strandedReferrers(ctx, page, picks)
	if err != nil {
		return nil, err
	}
	var out []saveConfirm
	for _, pick := range picks {
		pages := stranded[pick]
		if len(pages) == 0 {
			continue
		}
		picked := admin.CondEq("subtype", pick)
		if pick == "" {
			picked = admin.CondEmpty("subtype")
		}
		out = append(out, saveConfirm{
			when:  admin.CondAll(admin.CondEq("type", page.Type), picked),
			title: tr(ctx, "pages.subtype_change.title"),
			description: tr(ctx, "pages.subtype_change.description",
				"count", fmt.Sprint(len(pages)), "pages", strandedNames(ctx, pages)),
		})
	}

	return out, nil
}

// strandedNames lists the first referrers by name and counts the rest.
func strandedNames(ctx *admin.Ctx, pages []PageRow) string {
	var names []string
	for i := range pages[:min(len(pages), strandedListed)] {
		name := pageName(&pages[i], ctx.DefaultContentLocale, ctx.DefaultContentLocale)
		if name == "" {
			name = fmt.Sprintf("#%d", pages[i].ID)
		}
		names = append(names, name)
	}
	out := strings.Join(names, ", ")
	if rest := len(pages) - len(names); rest > 0 {
		out += " " + tr(ctx, "pages.subtype_change.more", "count", fmt.Sprint(rest))
	}

	return out
}
