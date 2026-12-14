package host

import (
	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// Related lists up to three articles; the editor can create one from a name.
type Related struct{}

func (Related) Kind() string        { return "related" }
func (Related) Description() string { return "Up to three articles, new ones made from the picker." }
func (Related) Form(s *admin.S) []admin.Node {
	return []admin.Node{
		cms.PagesCreatable(cms.PagesMax(cms.PagesOf(cms.Field[cms.Pages](s, "articles"), "article"), 3)).Label("Articles"),
	}
}
