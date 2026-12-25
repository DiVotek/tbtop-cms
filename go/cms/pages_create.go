package cms

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/db"
)

/* A pages field's max and its "+ Create". */

// createsPagesOption marks a pages field whose select creates pages.
const createsPagesOption = "createsPages"

// PagesMax lets a pages field hold at most n pages.
//
//	cms.PagesMax(cms.PagesOf(cms.Field[cms.Pages](s, "related"), "article"), 3)
func PagesMax(field *admin.SelectField, n int) *admin.SelectField {
	if n < 1 {
		panic(fmt.Sprintf("cms: %q: PagesMax needs at least 1", field.FieldName()))
	}

	return field.Rules("max:" + strconv.Itoa(n))
}

// PagesCreatable adds "+ Create" to a pages field limited to one type
// (PagesOf first): the typed name becomes a published page of that type,
// under the parent of the newest page of the type, with its starter blocks
// and slugs from the name. A page of the type with that name in the editor's
// locale (any case) is picked instead; the first page of a type is made in
// Pages.
//
//	cms.PagesCreatable(cms.PagesOf(cms.Field[cms.Pages](s, "tags"), "tag"))
func PagesCreatable(field *admin.SelectField) *admin.SelectField {
	if pairs := typeFilterOf(field); len(pairs) != 1 {
		panic(fmt.Sprintf("cms: %q: PagesCreatable needs exactly one PagesOf type, has %v", field.FieldName(), pairs))
	}

	return field.Set(createsPagesOption, true)
}

// creatable wires the select's create form to quickCreatePage.
func (c *CMS) creatable(sel *admin.SelectField, ec *EditorContext) {
	if sel.Option(createsPagesOption) != true {
		return
	}
	pair, locale := typeFilterOf(sel)[0], ec.Locale
	s := admin.NewS(nil)
	name := s.Text("name").Label(tr(ec.ui, "pages.fields.name")).Required().Rules("max:255")
	sel.Creatable([]admin.Field{name}, func(ctx *admin.Ctx, validated map[string]any) (admin.Choice, error) {
		return c.quickCreatePage(ctx, pair, strings.TrimSpace(asString(validated["name"])), locale)
	})
}

// quickCreatePage is the page a pages select creates from name, or the
// existing one of the type with that name.
func (c *CMS) quickCreatePage(ctx *admin.Ctx, pair, name, locale string) (admin.Choice, error) {
	typ, sub, hasSub := strings.Cut(pair, "/")
	sameType := func() *db.Query {
		q := db.Table(tablePages).WhereEq("type", typ)
		if hasSub {
			return q.WhereEq("subtype", sub)
		}

		return q.WhereNull("subtype")
	}
	rows, err := sameType().Select("id", "name", "parent_id").OrderByDesc("id").Get[struct {
		ID       int64   `db:"id"`
		RawName  *string `db:"name"`
		ParentID *int64  `db:"parent_id"`
	}](ctx)
	if err != nil {
		return admin.Choice{}, err
	}
	if len(rows) == 0 {
		return admin.Choice{}, admin.Invalid(admin.ValidationErrors{"name": {tr(ctx, "pages.refs.create_needs_parent")}})
	}
	for _, row := range rows {
		if own, _ := asMap(decodeJSON(row.RawName))[locale].(string); strings.EqualFold(strings.TrimSpace(own), name) {
			return admin.Opt(strconv.FormatInt(row.ID, 10), own), nil
		}
	}
	in := newPage{Name: map[string]any{locale: name}, Type: typ, ParentID: rows[0].ParentID}
	if hasSub {
		in.Subtype = &sub
	}
	t := func(key string, pairs ...string) string { return tr(ctx, key, pairs...) }

	return db.TransactionValue(ctx, func(tx context.Context) (admin.Choice, error) {
		id, msg, err := c.createPage(tx, t, in, auth.ID(ctx))
		if err != nil {
			return admin.Choice{}, err
		}
		if msg != "" {
			return admin.Choice{}, admin.Invalid(admin.ValidationErrors{"name": {msg}})
		}
		if err := c.store.updatePage(tx, id, db.Values{"status": "published", "published_at": now(ctx)}, auth.ID(ctx)); err != nil {
			return admin.Choice{}, err
		}
		if err := c.clearRedirectsAtPage(tx, id); err != nil {
			return admin.Choice{}, err
		}

		return admin.Opt(strconv.FormatInt(id, 10), name), nil
	})
}
