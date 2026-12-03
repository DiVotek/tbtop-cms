package cms

import (
	"context"
	"strconv"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* A leaf's type follows its place in the tree, PHP PageLeafType: under a
category it is an article, at the root a page. The forms apply that rule
instead of bouncing the save off the tree check:

  - type kept, parent changed: a page given a category becomes an article, an
    article whose category is taken away becomes a page (the editor asks to
    confirm first, see leafFlip);
  - type picked by hand: a page drops any parent, an article must name its
    category.

Both article rules hold only while the article type needs a parent. Only a
category parent flips a page; categories and host types are left to the tree
check. */

const (
	leafPage    = "page"
	leafArticle = articleType
)

// articleRequiresParent reports the article type's Nesting.RequiresParent.
func (c *CMS) articleRequiresParent() bool {
	_, requires, _ := c.nesting(leafArticle)

	return requires
}

// leafPlace is a page's type and parent after the leaf rule; stored is the
// page's stored type, "" for a new page. msg is the refusal (an article with
// no category), "" when the place is settled.
func (c *CMS) leafPlace(ctx context.Context, t translate, stored, typ string, parentID *int64) (string, *int64, string, error) {
	kept := stored != "" && stored == typ
	if kept && typ == leafPage && parentID != nil {
		isCategory, err := isCategoryPage(ctx, *parentID)
		if err != nil {
			return "", nil, "", err
		}
		if isCategory {
			return leafArticle, parentID, "", nil
		}

		return leafPage, parentID, "", nil
	}
	orphanArticle := typ == leafArticle && parentID == nil && c.articleRequiresParent()
	if kept && orphanArticle {
		return leafPage, nil, "", nil
	}
	if typ == leafPage {
		return leafPage, nil, "", nil
	}
	if orphanArticle {
		return "", nil, t("pages.validation.article_needs_category"), nil
	}

	return typ, parentID, "", nil
}

func isCategoryPage(ctx context.Context, id int64) (bool, error) {
	typ, err := db.Table(tablePages).WhereEq("id", id).Value[string](ctx, "type")
	if err != nil {
		if isNoRows(err) {
			return false, nil
		}

		return false, err
	}

	return typ == categoryType, nil
}

// saveConfirm is a condition under which the editor's save asks first.
type saveConfirm struct {
	// suffix names the confirming save twin (saveLeafFlip, saveSubtype0).
	suffix             string
	when               admin.Cond
	title, description string
}

// leafFlip is when saving turns the page into the other leaf type, implicitly
// by its category or by a pick in the type select, with the confirm copy;
// nil for anything but a page or an article.
func (c *CMS) leafFlip(ctx context.Context, t translate, page *PageRow) (*saveConfirm, error) {
	switch page.Type {
	case leafPage:
		toArticle := admin.CondAll(admin.CondEq("type", leafPage), admin.CondNotEmpty("parent_id"))
		if page.ParentID != nil {
			isCategory, err := isCategoryPage(ctx, *page.ParentID)
			if err != nil {
				return nil, err
			}
			// A page under a host container keeps that parent; only a new one flips it.
			if !isCategory {
				toArticle = admin.CondAll(toArticle, admin.CondNeq("parent_id", strconv.FormatInt(*page.ParentID, 10)))
			}
		}

		return &saveConfirm{
			suffix: "LeafFlip",
			when:   admin.CondAny(admin.CondEq("type", leafArticle), toArticle),
			title:  t("pages.leaf_flip.to_article_title"), description: t("pages.leaf_flip.to_article"),
		}, nil
	case leafArticle:
		when := admin.CondEq("type", leafPage)
		if c.articleRequiresParent() {
			when = admin.CondAny(when, admin.CondAll(admin.CondEq("type", leafArticle), admin.CondEmpty("parent_id")))
		}

		return &saveConfirm{suffix: "LeafFlip", when: when, title: t("pages.leaf_flip.to_page_title"), description: t("pages.leaf_flip.to_page")}, nil
	}

	return nil, nil
}
