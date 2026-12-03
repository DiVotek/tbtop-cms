package cms

import (
	"context"
	"errors"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* Settings → Languages: the languages table with All and Deleted tabs, a
create modal that picks a locale from the catalog, an edit modal, delete,
restore and delete permanently. A port of PHP LanguagesPage and LanguageForm. */

const languagesTable = "languages"

func (c *CMS) languagesPage() *admin.Page {
	return &admin.Page{
		Path: "cms/languages", Name: "cms.languages", Title: "Languages", TitleFn: trFn("languages.title"), SubtitleFn: trFn("languages.subtitle"),
		Nav: &admin.NavEntry{Label: "Languages", LabelFn: navFn("nav.items.languages"), Group: "Settings", Icon: "languages", Order: 10},
		HeaderActions: func(s *admin.S, ctx *admin.PageCtx) []admin.Node {
			action, err := c.languageCreateAction(s, ctx.Ctx)
			if err != nil {
				return nil
			}

			return []admin.Node{action}
		},
		View: c.languagesView,
	}
}

func (c *CMS) languagesView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	t := func(key string) string { return tr(ctx.Ctx, "languages."+key) }
	table := s.Table(languagesTable).
		Source(admin.TableSource{Table: tableLanguages}).
		Query(func(*admin.Ctx) (any, error) { return db.Table(tableLanguages), nil }).
		Columns(
			admin.Col("name").Label(t("columns.name")).Searchable(),
			admin.Col("locale").Label(t("columns.locale")).Searchable(),
			admin.Col("is_default").Label(t("columns.default")).Boolean(),
			admin.Col("is_admin_active").Label(t("columns.admin")).Boolean(),
			admin.Col("is_frontend_active").Label(t("columns.frontend")).Boolean(),
			admin.Col("sort_order").Label(t("columns.order")),
			// Off by default: projected so the row actions tell trashed rows apart.
			admin.Col("deleted_at").Label(t("columns.deleted_at")).Date().Toggleable(true, true),
		).
		Tabs(
			admin.NewTab("all").Label(t("tabs.all")).
				Query(func(_ *admin.Ctx, q any) (any, error) { return q.(*db.Query).WhereNull("deleted_at"), nil }),
			admin.NewTab("deleted").Label(t("tabs.deleted")).Description(t("tabs_deleted_description")).
				Query(func(_ *admin.Ctx, q any) (any, error) { return q.(*db.Query).WhereNotNull("deleted_at"), nil }),
		).
		Searchable("name", "locale").
		DefaultSort("sort_order", admin.Asc).
		EmptyState(t("empty.title"), t("empty.description"), "languages").
		RowActions(
			c.languageEditAction(s, ctx.Ctx), c.languageDeleteAction(s, ctx.Ctx),
			c.languageRestoreAction(s, ctx.Ctx), c.languageForceDeleteAction(s, ctx.Ctx),
		)

	return s.Stack(table), nil
}

// availableLocales are the catalog's locales no live language holds, as
// "Name (code)": a trashed one may be picked again, which restores it.
func availableLocales(ctx *admin.Ctx) ([]admin.Choice, error) {
	taken, err := db.Table(tableLanguages).WhereNull("deleted_at").Pluck[string](ctx, "locale")
	if err != nil {
		return nil, err
	}
	out := []admin.Choice{}
	for _, l := range localeCatalog {
		held := false
		for _, code := range taken {
			held = held || code == l.code
		}
		if !held {
			out = append(out, admin.Opt(l.code, l.name+" ("+l.code+")"))
		}
	}

	return out, nil
}

func languageFlagFields(s *admin.S, ctx *admin.Ctx, helpers bool) []admin.Node {
	t := func(key string) string { return tr(ctx, "languages."+key) }
	admins := s.Boolean("is_admin_active").Label(t("fields.is_admin_active"))
	site := s.Boolean("is_frontend_active").Label(t("fields.is_frontend_active"))
	if helpers {
		admins.HelperText(t("helpers.is_admin_active"))
		site.HelperText(t("helpers.is_frontend_active"))
	}

	return []admin.Node{
		s.Boolean("is_default").Label(t("fields.is_default")), admins, site,
		s.Number("sort_order").Label(t("fields.sort_order")),
	}
}

func (c *CMS) languageCreateAction(s *admin.S, ctx *admin.Ctx) (*admin.ActionBuilder, error) {
	options, err := availableLocales(ctx)
	if err != nil {
		return nil, err
	}
	create := s.Action("languageCreateSave").Label(tr(ctx, "languages.actions.create")).Color(admin.ColorPrimary).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			halt, err := c.saveLanguageForm(actx, 0)
			if halt != nil || err != nil {
				return halt, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "languages.actions.created")).CloseModal().RefreshTable(languagesTable), nil
		}, admin.NeedForm)
	fields := append([]admin.Node{
		s.Select("locale").Label(tr(ctx, "languages.fields.language")).Required().Searchable().Options(options...),
	}, languageFlagFields(s, ctx, false)...)
	body := s.Form("languageCreate", append(fields, modalFooter(s, ctx, "languageCreateCancel", create))...)

	return s.Action("languageCreate").Label(tr(ctx, "languages.actions.new")).Icon("plus").Color(admin.ColorPrimary).
		Modal(tr(ctx, "languages.create_title"), body), nil
}

func languageInput(form map[string]any) LanguageInput {
	text := func(key string) string { return strings.TrimSpace(admin.ToString(form[key])) }
	in := LanguageInput{
		Locale: text("locale"), Name: text("name"), OgLocale: text("og_locale"),
		IsDefault: truthy(form["is_default"]), IsAdminActive: truthy(form["is_admin_active"]),
		IsFrontendActive: truthy(form["is_frontend_active"]),
	}
	in.SortOrder, _ = asInteger(form["sort_order"])

	return in
}

// saveLanguageForm saves the modal: nil when saved, else the modal kept
// open with the reason (PHP saveOrHalt).
func (c *CMS) saveLanguageForm(ctx *admin.ActionCtx, id int64) (*admin.Effects, error) {
	_, err := c.SaveLanguage(ctx, languageInput(ctx.Form), id)
	if refused, ok := isLanguageRefusal(err); ok {
		return admin.NewEffects().HaltModal(refused.Message(ctx.Locale)), nil
	}
	if errors.Is(err, ErrNotFound) {
		return nil, notFoundError(tr(ctx.Ctx, "languages.port.no_language"))
	}

	return nil, err
}

// languageEditAction is PHP's prebuilt EditAction: its Save and Cancel, and
// its "Updated" toast.
func (c *CMS) languageEditAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	t := func(key string) string { return tr(ctx, "languages."+key) }
	fields := append([]admin.Node{
		s.Text("name").Label(t("fields.name")).Required(),
		s.Text("locale").Label(t("fields.locale")).Required().Disabled().HelperText(t("helpers.locale")),
		s.Text("og_locale").Label(t("fields.og_locale")).HelperText(t("helpers.og_locale")),
	}, languageFlagFields(s, ctx, true)...)

	return s.EditAction(admin.EditOpts{
		Name: "languageEdit", Title: t("edit_title"), Form: s.Form("languageEdit", fields...),
		Load: func(actx *admin.ActionCtx) (map[string]any, error) {
			id, _ := clickedID(actx)
			row, err := languageByID(actx, id, false)
			if err != nil {
				return nil, err
			}
			if row == nil {
				return nil, notFoundError(tr(actx.Ctx, "languages.port.no_language"))
			}

			return map[string]any{
				"name": row.Name, "locale": row.Locale, "og_locale": derefString(row.OgLocale),
				"is_default": row.IsDefault, "is_admin_active": row.IsAdminActive,
				"is_frontend_active": row.IsFrontendActive, "sort_order": row.SortOrder,
			}, nil
		},
		Save: func(actx *admin.ActionCtx) (*admin.Effects, error) {
			id, ok := clickedID(actx)
			if !ok {
				return nil, notFoundError(tr(actx.Ctx, "languages.port.no_language"))
			}

			return c.saveLanguageForm(actx, id)
		},
	}).HiddenIf(admin.CondNotEmpty("deleted_at"))
}

// languageRowAction is a row action on the clicked language; a refusal is
// an error toast.
func (c *CMS) languageRowAction(s *admin.S, name string, run func(ctx context.Context, id int64) error, done string) *admin.ActionBuilder {
	return s.Action(name).Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
		id, ok := clickedID(actx)
		if !ok {
			return nil, notFoundError(tr(actx.Ctx, "languages.port.no_language"))
		}
		err := run(actx, id)
		if refused, ok := isLanguageRefusal(err); ok {
			return admin.NewEffects().Notify(refused.Message(actx.Locale), "error"), nil
		}
		if errors.Is(err, ErrNotFound) {
			return nil, notFoundError(tr(actx.Ctx, "languages.port.no_language"))
		}
		if err != nil {
			return nil, err
		}

		return admin.NewEffects().Notify(tr(actx.Ctx, done)).RefreshTable(languagesTable), nil
	}, admin.NeedRow)
}

func (c *CMS) languageDeleteAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	t := func(key string) string { return tr(ctx, "languages.actions."+key) }

	return c.languageRowAction(s, "languageDelete", c.DeleteLanguage, "languages.actions.deleted").
		Label(t("delete")).Color(admin.ColorDanger).
		Confirm(t("delete_title"), t("delete_confirm")).
		HiddenIf(admin.CondAny(admin.CondEq("is_default", true), admin.CondNotEmpty("deleted_at")))
}

func (c *CMS) languageRestoreAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	return c.languageRowAction(s, "languageRestore", c.RestoreLanguage, "languages.actions.restored").
		Label(tr(ctx, "languages.actions.restore")).Color(admin.ColorGray).
		HiddenIf(admin.CondEmpty("deleted_at"))
}

func (c *CMS) languageForceDeleteAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	t := func(key string) string { return tr(ctx, "languages.actions."+key) }

	return c.languageRowAction(s, "languageForceDelete", c.ForceDeleteLanguage, "languages.actions.force_deleted").
		Label(t("force_delete")).Color(admin.ColorDanger).
		Confirm(t("force_delete_title"), t("force_delete_confirm")).
		HiddenIf(admin.CondEmpty("deleted_at"))
}
