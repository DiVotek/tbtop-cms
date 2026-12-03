package cms

import (
	"errors"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* The 404 log: active and ignored tabs, a redirect made from a row (which
ignores it), ignore / unignore, delete, and the bulk forms of both. A port of
PHP NotFoundLogPage (no audit; "Create redirect" stays on a row that already
has one, and the redirect's own "already taken" check answers, as in Rust). */

// notFoundTable is the 404 log table's name.
const notFoundTable = "cms_not_found"

func (c *CMS) notFoundPage() *admin.Page {
	return &admin.Page{
		Path: "cms/not-found", Name: "cms.not-found", Title: "404 log", TitleFn: trFn("not-found.title"),
		Nav:  &admin.NavEntry{Label: "404 log", LabelFn: navFn("nav.items.not_found"), Group: "Content", Icon: "file-question", Order: 30},
		View: c.notFoundView,
	}
}

func (c *CMS) notFoundView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	locales, err := c.redirectLocaleOptions(ctx.Ctx)
	if err != nil {
		return nil, err
	}
	t := func(key string) string { return tr(ctx.Ctx, key) }
	ignored := func(value bool) admin.TabQuery {
		return func(_ *admin.Ctx, q any) (any, error) { return q.(*db.Query).WhereEq("is_ignored", value), nil }
	}
	table := s.Table(notFoundTable).
		Source(admin.TableSource{Table: tableNotFound}).
		Query(func(*admin.Ctx) (any, error) { return db.Table(tableNotFound), nil }).
		Columns(
			admin.Col("path").Label(t("not-found.columns.path")).Emphasized(),
			admin.Col("locale").Label(t("not-found.columns.locale")),
			admin.Col("hits").Label(t("not-found.columns.hits")).Sortable().Align("right"),
			admin.Col("last_seen_at").Label(t("not-found.columns.last_seen_at")).Datetime("Y-m-d H:i").Sortable(),
			admin.Col("last_referer").Label(t("not-found.columns.last_referer")).Toggleable(true, true).Muted(),
			admin.Col("last_user_agent").Label(t("not-found.columns.last_user_agent")).Toggleable(true, true).Muted(),
			admin.Col("is_ignored").Label(t("not-found.columns.is_ignored")).Boolean().Toggleable(true, true),
		).
		Tabs(
			admin.NewTab("active").Label(t("not-found.tabs.active")).Count().Query(ignored(false)),
			admin.NewTab("ignored").Label(t("not-found.tabs.ignored")).Count().Query(ignored(true)),
		).
		Searchable("path").
		DefaultSort("last_seen_at", admin.Desc).
		Paginate(25).
		EmptyState(t("not-found.empty.title"), t("not-found.empty.description"), "file-question").
		RowActions(
			c.notFoundRedirectAction(s, ctx.Ctx, locales),
			c.notFoundIgnoreAction(s, ctx.Ctx, true),
			c.notFoundIgnoreAction(s, ctx.Ctx, false),
			c.notFoundDeleteAction(s, ctx.Ctx),
		).
		BulkActions(c.notFoundBulkIgnoreAction(s, ctx.Ctx), c.notFoundBulkDeleteAction(s, ctx.Ctx))

	return s.Stack(muted(s, t("not-found.subtitle")), table), nil
}

// notFoundRedirectAction makes a redirect from the row's path; saving it
// ignores the row. The path and locale come from the row, not the form.
func (c *CMS) notFoundRedirectAction(s *admin.S, ctx *admin.Ctx, locales []admin.Choice) *admin.ActionBuilder {
	rowLocale := func(row map[string]any) string {
		if l := asString(row["locale"]); l != "" {
			return l
		}

		return allLocales
	}
	save := s.Action("notFoundCreateRedirectSave").Label(tr(ctx, "not-found.actions.create_redirect")).Color(admin.ColorPrimary).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			id, ok := clickedID(actx)
			if !ok {
				return nil, notFoundError(tr(actx.Ctx, "not-found.port.no_404_row"))
			}
			form := map[string]any{}
			for k, v := range actx.Form {
				form[k] = v
			}
			form["from_path"] = asString(actx.Row["path"])
			if _, ok := form["locale"]; !ok {
				form["locale"] = rowLocale(actx.Row)
			}
			_, err := c.SaveRedirect(actx, redirectInput(form), 0)
			var invalid *RedirectError
			if errors.As(err, &invalid) {
				return admin.NewEffects().HaltModal(invalid.Message(actx.Locale)), nil
			}
			if err != nil {
				return nil, err
			}
			if _, err := c.store.setNotFoundIgnored(actx, []int64{id}, true); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "not-found.actions.create_redirect_saved")).
				CloseModal().RefreshTable(notFoundTable), nil
		}, admin.NeedRow, admin.NeedForm)
	body := s.Form("notFoundCreateRedirect",
		s.Text("from_path").Label(tr(ctx, "redirects.fields.from_path")).SetMeta("disabled", true),
		s.Select("locale").Label(tr(ctx, "redirects.fields.locale")).Options(locales...),
		s.Text("to_path").Label(tr(ctx, "not-found.fields.to_path")).Required().HelperText(tr(ctx, "redirects.helpers.to_path")),
		s.Select("status_code").Label(tr(ctx, "not-found.fields.status_code")).Required().Options(
			admin.Opt("301", tr(ctx, "redirects.statuses.301")),
			admin.Opt("302", tr(ctx, "redirects.statuses.302")),
		),
		modalFooter(s, ctx, "notFoundCreateRedirectCancel", save),
	)

	return s.Action("notFoundCreateRedirect").Label(tr(ctx, "not-found.actions.create_redirect")).Icon("corner-up-right").
		Modal(tr(ctx, "not-found.actions.create_redirect_title"), body).
		Query(func(actx *admin.ActionCtx) (map[string]any, error) {
			return map[string]any{
				"from_path": asString(actx.Row["path"]), "locale": rowLocale(actx.Row), "to_path": "", "status_code": "301",
			}, nil
		}, admin.NeedRow)
}

// notFoundIgnoreAction is Ignore (or Unignore), shown on the rows it changes.
func (c *CMS) notFoundIgnoreAction(s *admin.S, ctx *admin.Ctx, ignore bool) *admin.ActionBuilder {
	name, label, done := "notFoundIgnore", "not-found.actions.ignore", "not-found.actions.ignored"
	if !ignore {
		name, label, done = "notFoundUnignore", "not-found.actions.unignore", "not-found.actions.unignored"
	}

	return s.Action(name).Label(tr(ctx, label)).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			id, ok := clickedID(actx)
			if !ok {
				return nil, notFoundError(tr(actx.Ctx, "not-found.port.no_404_row"))
			}
			n, err := c.store.setNotFoundIgnored(actx, []int64{id}, ignore)
			if err != nil {
				return nil, err
			}
			if n == 0 {
				return nil, notFoundError(tr(actx.Ctx, "not-found.port.no_404_row"))
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, done)).RefreshTable(notFoundTable), nil
		}, admin.NeedRow).
		HiddenIf(ignoredIs(ignore))
}

// ignoredIs holds for a row whose is_ignored is ignore. Truthiness, not
// equality: the driver reads the column as a bool or as 0/1 (SQLite, MySQL).
func ignoredIs(ignore bool) admin.Cond {
	if ignore {
		return admin.CondTruthy("is_ignored")
	}

	return admin.CondNot(admin.CondTruthy("is_ignored"))
}

func (c *CMS) notFoundDeleteAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	return s.Action("notFoundDelete").Label(tr(ctx, "not-found.actions.delete")).Icon("trash").Color(admin.ColorDanger).
		Confirm(tr(ctx, "not-found.actions.delete_title"), tr(ctx, "not-found.actions.delete_confirm")).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			id, ok := clickedID(actx)
			if !ok {
				return nil, notFoundError(tr(actx.Ctx, "not-found.port.no_404_row"))
			}
			if _, err := c.store.deleteNotFound(actx, []int64{id}); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "not-found.actions.deleted")).RefreshTable(notFoundTable), nil
		}, admin.NeedRow)
}

func (c *CMS) notFoundBulkIgnoreAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	return s.Action("notFoundBulkIgnore").Label(tr(ctx, "not-found.actions.bulk_ignore")).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			if _, err := c.store.setNotFoundIgnored(actx, selectedIDs(actx.Selection), true); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "not-found.actions.bulk_ignore_done")).RefreshTable(notFoundTable), nil
		}, admin.NeedSelection)
}

func (c *CMS) notFoundBulkDeleteAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	return s.Action("notFoundBulkDelete").Label(tr(ctx, "not-found.actions.delete")).Color(admin.ColorDanger).
		Confirm(tr(ctx, "not-found.port.delete_the_selected_rows"), tr(ctx, "not-found.port.they_come_back_on_the")).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			n, err := c.store.deleteNotFound(actx, selectedIDs(actx.Selection))
			if err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(choice(actx.Ctx, "not-found.port.deleted_count", int(n))).RefreshTable(notFoundTable), nil
		}, admin.NeedSelection)
}
