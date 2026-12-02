package cms

import (
	"errors"
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* The redirects table, a create modal, an edit modal on row click and
delete. A port of PHP RedirectsPage and RedirectForm (no "updated by"
column). */

// redirectsTable is the redirects table's name.
const redirectsTable = "cms_redirects"

// allLocales is the select value for "every locale": the client's select
// forbids an empty value.
const allLocales = "all"

func (c *CMS) redirectsPage() *admin.Page {
	return &admin.Page{
		Path: "cms/redirects", Name: "cms.redirects", Title: "Redirects", TitleFn: trFn("nav.items.redirects"),
		Nav:  &admin.NavEntry{Label: "Redirects", LabelFn: navFn("nav.items.redirects"), Group: "Content", Icon: "corner-up-right", Order: 20},
		View: c.redirectsView,
	}
}

func (c *CMS) redirectsView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	locales, err := c.redirectLocaleOptions(ctx.Ctx)
	if err != nil {
		return nil, err
	}
	status := func(v any) string {
		code := admin.ToString(v)
		if code == "301" || code == "302" {
			return tr(ctx.Ctx, "redirects.statuses."+code)
		}

		return code
	}
	table := s.Table(redirectsTable).
		Source(admin.TableSource{Table: tableRedirects}).
		Query(func(*admin.Ctx) (any, error) { return db.Table(tableRedirects), nil }).
		Columns(
			admin.Col("from_path").Label(tr(ctx.Ctx, "redirects.columns.from")).IndividuallySearchable(),
			// PHP's formatters: / for the home page, "All locales", "301 Permanent".
			admin.Col("to_path").Label(tr(ctx.Ctx, "redirects.columns.to")).IndividuallySearchable().
				FormatUsing(func(v any, _ admin.Row) any {
					if v == "" {
						return "/"
					}

					return v
				}),
			admin.Col("locale").Label(tr(ctx.Ctx, "redirects.columns.locale")).
				FormatUsing(func(v any, _ admin.Row) any {
					if v == nil || v == "" {
						return tr(ctx.Ctx, "redirects.locale_all")
					}

					return v
				}),
			admin.Col("status_code").Label(tr(ctx.Ctx, "redirects.columns.status")).
				FormatUsing(func(v any, _ admin.Row) any { return status(v) }),
			admin.Col("is_auto").Label(tr(ctx.Ctx, "redirects.columns.auto")).Boolean(),
		).
		Searchable("from_path", "to_path").
		DefaultSort("from_path", admin.Asc).
		EmptyState(tr(ctx.Ctx, "redirects.empty.title"), tr(ctx.Ctx, "redirects.empty.description"), "arrow-right").
		HeaderActions(c.redirectCreateAction(s, ctx.Ctx, locales)).
		RowClick("redirectEdit").
		RowActions(c.redirectEditAction(s, ctx.Ctx, locales), c.redirectDeleteAction(s, ctx.Ctx))

	return s.Stack(muted(s, tr(ctx.Ctx, "redirects.port.redirects_from_old_urls_to")), table), nil
}

// redirectLocaleOptions are "All locales", then each frontend language.
func (c *CMS) redirectLocaleOptions(ctx *admin.Ctx) ([]admin.Choice, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, err
	}
	options := []admin.Choice{admin.Opt(allLocales, tr(ctx, "redirects.locale_all"))}
	for _, l := range languages {
		if l.IsFrontendActive {
			options = append(options, admin.Opt(l.Locale, l.Name))
		}
	}

	return options, nil
}

func redirectFields(s *admin.S, ctx *admin.Ctx, locales []admin.Choice) admin.Node {
	return s.Stack(
		s.Text("from_path").Label(tr(ctx, "redirects.fields.from_path")).Required().HelperText(tr(ctx, "redirects.helpers.from_path")),
		s.Text("to_path").Label(tr(ctx, "redirects.fields.to_path")).Required().HelperText(tr(ctx, "redirects.helpers.to_path")),
		s.Select("locale").Label(tr(ctx, "redirects.columns.locale")).Options(locales...).Default(allLocales),
		s.Select("status_code").Label(tr(ctx, "redirects.columns.status")).Required().Default("301").Options(
			admin.Opt("301", tr(ctx, "redirects.statuses.301")),
			admin.Opt("302", tr(ctx, "redirects.statuses.302")),
		),
	)
}

// modalFooter is Cancel and the submit button, right-aligned.
func modalFooter(s *admin.S, ctx *admin.Ctx, cancel string, submit *admin.ActionBuilder) admin.Node {
	close := s.Action(cancel).Label(tr(ctx, "common.actions.cancel")).
		Handle(func(*admin.ActionCtx) (admin.Outcome, error) { return admin.NewEffects().CloseModal(), nil })

	return s.Flex(s.Spacer(), close, submit).Justify("end").Gap(2)
}

func redirectInput(form map[string]any) RedirectInput {
	text := func(key string) string { return strings.TrimSpace(admin.ToString(form[key])) }
	in := RedirectInput{From: text("from_path"), To: text("to_path"), Status: 301}
	if locale := text("locale"); locale != allLocales {
		in.Locale = locale
	}
	// As PHP's (int) cast: a sent value that is not a number is status 0,
	// which the checks refuse.
	if _, sent := form["status_code"]; sent {
		in.Status, _ = strconv.Atoi(text("status_code"))
	}

	return in
}

// saveRedirectForm saves the form; a rejected value keeps the modal open
// with the reason.
func (c *CMS) saveRedirectForm(ctx *admin.ActionCtx, id int64, done string) (admin.Outcome, error) {
	_, err := c.SaveRedirect(ctx, redirectInput(ctx.Form), id)
	var invalid *RedirectError
	if errors.As(err, &invalid) {
		return admin.NewEffects().HaltModal(invalid.Message(ctx.Locale)), nil
	}
	if err != nil {
		return nil, err
	}

	return admin.NewEffects().Notify(tr(ctx.Ctx, done)).CloseModal().RefreshTable(redirectsTable), nil
}

func (c *CMS) redirectCreateAction(s *admin.S, ctx *admin.Ctx, locales []admin.Choice) *admin.ActionBuilder {
	create := s.Action("redirectCreateSave").Label(tr(ctx, "redirects.actions.create")).Color(admin.ColorPrimary).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			return c.saveRedirectForm(actx, 0, "redirects.actions.created")
		}, admin.NeedForm)
	body := s.Form("redirectCreate", redirectFields(s, ctx, locales), modalFooter(s, ctx, "redirectCreateCancel", create))

	return s.Action("redirectCreate").Label(tr(ctx, "redirects.actions.new")).Icon("plus").Color(admin.ColorPrimary).
		Modal(tr(ctx, "redirects.actions.create_title"), body)
}

// rowID is the clicked row's key.
func clickedID(ctx *admin.ActionCtx) (int64, bool) {
	return positiveID(ctx.Row["id"])
}

// redirectEditAction opens on a row click; no button of its own, as in PHP.
func (c *CMS) redirectEditAction(s *admin.S, ctx *admin.Ctx, locales []admin.Choice) *admin.ActionBuilder {
	save := s.Action("redirectEditSave").Label(tr(ctx, "redirects.actions.save")).Color(admin.ColorPrimary).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			id, ok := clickedID(actx)
			if !ok {
				return nil, notFoundError(tr(actx.Ctx, "redirects.port.no_redirect"))
			}
			// PHP's findOrFail: a redirect deleted meanwhile is not "saved".
			if row, err := c.store.redirectByID(actx, id); err != nil || row == nil {
				if err != nil {
					return nil, err
				}

				return nil, notFoundError(tr(actx.Ctx, "redirects.port.no_redirect"))
			}

			return c.saveRedirectForm(actx, id, "redirects.actions.saved")
		}, admin.NeedRow, admin.NeedForm)
	body := s.Form("redirectEdit", redirectFields(s, ctx, locales), modalFooter(s, ctx, "redirectEditCancel", save))

	return s.Action("redirectEdit").Label(tr(ctx, "redirects.actions.edit")).
		Modal(tr(ctx, "redirects.actions.edit_title"), body).
		Query(func(actx *admin.ActionCtx) (map[string]any, error) {
			id, _ := clickedID(actx)
			row, err := c.store.redirectByID(actx, id)
			if err != nil {
				return nil, err
			}
			if row == nil {
				return nil, notFoundError(tr(actx.Ctx, "redirects.port.no_redirect"))
			}
			locale := allLocales
			if row.Locale != nil {
				locale = *row.Locale
			}

			return map[string]any{
				"from_path": row.FromPath, "to_path": row.ToPath, "locale": locale,
				"status_code": strconv.Itoa(row.StatusCode),
			}, nil
		}, admin.NeedRow).
		HiddenIf(admin.CondNotEmpty("id"))
}

func (c *CMS) redirectDeleteAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	return s.Action("redirectDelete").Label(tr(ctx, "redirects.actions.delete")).Icon("trash").Color(admin.ColorDanger).
		Confirm(tr(ctx, "redirects.actions.delete_title"), tr(ctx, "redirects.actions.delete_confirm")).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			id, ok := clickedID(actx)
			if !ok {
				return nil, notFoundError(tr(actx.Ctx, "redirects.port.no_redirect"))
			}
			if err := c.store.deleteRedirect(actx, id); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "redirects.actions.deleted")).RefreshTable(redirectsTable), nil
		}, admin.NeedRow)
}
