package cms

import (
	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* The parent picker of the create modal and the editor: a searchable relation
over the categories, as PHP PageForm::parentQuery (a category is the only
container a picker offers). */

// parentQuery are the live categories, without excluding and its subtree.
func (c *CMS) parentQuery(ctx *admin.Ctx, excluding int64) (*db.Query, error) {
	q := db.Table(tablePages).WhereNull("deleted_at").WhereEq("type", CategoryType{}.Key()).
		OrderBy("sort_order").OrderBy("id")
	if excluding == 0 {
		return q, nil
	}
	under, err := c.store.descendantIDs(ctx, excluding)
	if err != nil {
		return nil, err
	}

	return q.WhereNotIn("id", append([]int64{excluding}, under...)), nil
}

// parentPicker is the editor's parent field, without the page and its subtree.
func (c *CMS) parentPicker(s *admin.S, ctx *admin.Ctx, page *PageRow) *admin.RelationField {
	return s.Relation("parent_id").Label(tr(ctx, "pages.fields.parent")).LabelKey("name").Searchable().
		Query(func(actx *admin.Ctx, _ map[string]string) (any, error) { return c.parentQuery(actx, page.ID) })
}

// createParentPicker is the create modal's category: shown for a category or
// an article, required for an article while the article type needs a parent.
func (c *CMS) createParentPicker(s *admin.S, ctx *admin.Ctx) *admin.RelationField {
	f := s.Relation("parent_id").Label(tr(ctx, "pages.fields.category")).LabelKey("name").Searchable().
		Query(func(actx *admin.Ctx, _ map[string]string) (any, error) { return c.parentQuery(actx, 0) }).
		HiddenIf(admin.CondNotIn("type", CategoryType{}.Key(), leafArticle))
	if c.articleRequiresParent() {
		f = f.RequiredIf(admin.CondEq("type", leafArticle))
	}

	return f
}
