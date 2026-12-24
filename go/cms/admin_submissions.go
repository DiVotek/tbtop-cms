package cms

import (
	"context"
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"

	"github.com/DiVotek/tbtop-cms/go/sources"
)

/* The inbox of form submissions and a page per submission, with the retry. */

// submissionsTable is the inbox table's name.
const submissionsTable = "cms_submissions"

func (c *CMS) submissionsPage() *admin.Page {
	return &admin.Page{
		Path: "cms/submissions", Name: "cms.submissions", Title: "Form submissions", TitleFn: trFn("form-submissions.title"),
		Nav:  &admin.NavEntry{Label: "Form submissions", LabelFn: navFn("form-submissions.title"), Group: "", Icon: "inbox", Order: 35},
		View: c.submissionsView,
	}
}

func (c *CMS) submissionsView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	tabs := []*admin.Tab{admin.NewTab("all").Label(tr(ctx.Ctx, "tbtop-admin::table.tabs.all"))}
	for _, status := range LeadStatuses {
		tabs = append(tabs, admin.NewTab(string(status)).Label(leadStatusLabel(ctx.Ctx, status)).Count().
			Query(func(_ *admin.Ctx, q any) (any, error) { return q.(*db.Query).WhereEq("lead_status", status), nil }))
	}
	locales, err := c.adminLocaleChoices(ctx)
	if err != nil {
		return nil, err
	}
	delivery := make([]admin.Choice, 0, 4)
	for _, status := range []SubmissionStatus{SubmissionPending, SubmissionProcessing, SubmissionHandled, SubmissionFailed} {
		delivery = append(delivery, admin.Opt(string(status), tr(ctx.Ctx, "form-submissions.delivery."+string(status))))
	}
	table := s.Table(submissionsTable).
		Source(admin.TableSource{Table: tableSubmissions}).
		Driver(submissionsDriver{c: c}).
		Query(func(*admin.Ctx) (any, error) { return db.Table(tableSubmissions), nil }).
		Columns(
			admin.Col("payload").Label(tr(ctx.Ctx, "form-submissions.columns.lead")).Emphasized().
				FormatUsing(func(_ any, row admin.Row) any {
					if label := LeadLabel(submissionOf(row).Payload()); label != "" {
						return label
					}

					return tr(ctx.Ctx, "form-submissions.port.unknown_lead")
				}),
			admin.Col("kind").Label(tr(ctx.Ctx, "form-submissions.columns.form")).
				FormatUsing(func(v any, _ admin.Row) any { return c.kindLabel(ctx.Ctx, admin.ToString(v)) }),
			admin.Col("page").Label(tr(ctx.Ctx, "form-submissions.columns.page")),
			admin.Col("lead_status").Label(tr(ctx.Ctx, "form-submissions.columns.status")).Badge(leadBadges(ctx.Ctx)),
			admin.Col("created_at").Label(tr(ctx.Ctx, "form-submissions.columns.submitted")).Datetime().Muted(),
			admin.Col("status").Label(tr(ctx.Ctx, "form-submissions.columns.delivery")).Toggleable(true, true),
		).
		Tabs(tabs...).
		// Delivery and locale: plain equality filters.
		Filters(
			s.Select("status").Label(tr(ctx.Ctx, "form-submissions.columns.delivery")).Options(delivery...),
			s.Select("locale").Label(tr(ctx.Ctx, "form-submissions.columns.locale")).Options(locales...),
		).
		DefaultSort("created_at", admin.Desc).
		EmptyState(tr(ctx.Ctx, "form-submissions.empty.title"), tr(ctx.Ctx, "form-submissions.empty.description"), "inbox").
		RecordURL(func(row admin.Row) string { return ctx.URL("cms.submissions.show", row["id"]) }).
		RowActions(c.submissionDeleteAction(s, ctx.Ctx)).
		BulkActions(
			c.leadBulkAction(s, ctx.Ctx, "markProcessedSelected", "form-submissions.actions.mark_processed", LeadProcessed),
			c.leadBulkAction(s, ctx.Ctx, "discardSelected", "form-submissions.actions.discard", LeadDiscarded),
			c.submissionsDeleteBulkAction(s, ctx.Ctx),
		)

	return s.Stack(muted(s, tr(ctx.Ctx, "form-submissions.port.everything_visitors_sent_through_the")), table), nil
}

// adminLocaleChoices are the admin-active languages by name: a submission
// keeps the locale it was sent in even once the site stops showing it.
func (c *CMS) adminLocaleChoices(ctx context.Context) ([]admin.Choice, error) {
	languages, err := c.store.languages(ctx)
	var out []admin.Choice
	for _, l := range languages {
		if l.IsAdminActive {
			out = append(out, admin.Opt(l.Locale, l.Name))
		}
	}

	return out, err
}

// submissionOf is an inbox row as a SubmissionRow (payload and its order).
func submissionOf(row admin.Row) SubmissionRow {
	text := func(key string) string {
		switch v := row[key].(type) {
		case string:
			return v
		case []byte:
			return string(v)
		}

		return ""
	}
	order := text("payload_order")

	return SubmissionRow{RawPayload: text("payload"), PayloadOrder: &order}
}

// submissionsDriver is the SQL driver, plus a page cell with the page's name
// in the admin's locale ("Deleted page" once it is gone).
type submissionsDriver struct {
	admin.SQLDriver
	c *CMS
}

func (d submissionsDriver) Rows(ctx *admin.Ctx, query any, window admin.Window) ([]admin.Row, error) {
	// Every column: the page cell is not one, and the lead reads payload_order.
	window.Select = nil
	rows, err := d.SQLDriver.Rows(ctx, query, window)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, row := range rows {
		if id, ok := intValue(row["page_id"]); ok {
			ids = append(ids, id)
		}
	}
	pages, err := d.c.store.pages(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		row["page"] = tr(ctx, "common.port.deleted_page")
		id, _ := intValue(row["page_id"])
		for i := range pages {
			if pages[i].ID == id {
				row["page"] = pageLabel(ctx, &pages[i])
			}
		}
	}

	return rows, nil
}

// pageLabel is a page's name in the admin's locale, else "Page #id".
func pageLabel(ctx *admin.Ctx, page *PageRow) string {
	if name := page.NameIn(ui(ctx)); name != "" {
		return name
	}

	return tr(ctx, "form-submissions.values.page_number", "id", strconv.FormatInt(page.ID, 10))
}

func leadStatusLabel(ctx *admin.Ctx, status LeadStatus) string {
	return tr(ctx, "form-submissions.statuses."+string(status))
}

func leadBadges(ctx *admin.Ctx) admin.Badges {
	colors := map[LeadStatus]admin.Color{
		LeadNew: admin.ColorDanger, LeadRead: admin.ColorInfo, LeadProcessed: admin.ColorSuccess, LeadDiscarded: admin.ColorGray,
	}
	out := admin.Badges{}
	for _, status := range LeadStatuses {
		out[string(status)] = admin.Badge{Label: leadStatusLabel(ctx, status), Color: colors[status]}
	}

	return out
}

// selectedIDs are the checked rows' keys as ids (the client may send text).
func selectedIDs(selection []any) []int64 {
	var out []int64
	for _, key := range selection {
		if id, ok := positiveID(key); ok {
			out = append(out, id)
		}
	}

	return out
}

func (c *CMS) submissionDeleteAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	return RowDelete(s, ctx, "deleteSubmission", tr(ctx, "form-submissions.actions.delete"), tr(ctx, "form-submissions.actions.delete_title"), tr(ctx, "form-submissions.actions.delete_confirm"),
		func(actx *admin.ActionCtx) (admin.Outcome, error) {
			id, ok := clickedID(actx)
			if !ok {
				return nil, notFoundError(tr(actx.Ctx, "form-submissions.port.no_submission"))
			}
			if _, err := c.removeSubmissions(actx, []int64{id}); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "form-submissions.actions.deleted")).RefreshTable(submissionsTable), nil
		})
}

func (c *CMS) leadBulkAction(s *admin.S, ctx *admin.Ctx, name, label string, status LeadStatus) *admin.ActionBuilder {
	confirm, message := "mark_processed_bulk_title", "mark_processed_bulk_confirm"
	if status == LeadDiscarded {
		confirm, message = "discard_bulk_title", "discard_bulk_confirm"
	}

	return s.Action(name).Label(tr(ctx, label)).
		Confirm(tr(ctx, "form-submissions.actions."+confirm), tr(ctx, "form-submissions.actions."+message)).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			if err := c.setLeadStatus(actx, selectedIDs(actx.Selection), status); err != nil {
				return nil, err
			}
			done := tr(actx.Ctx, "form-submissions.status_section.updated", "status", strings.ToLower(leadStatusLabel(actx.Ctx, status)))

			return admin.NewEffects().Notify(done).RefreshTable(submissionsTable), nil
		}, admin.NeedSelection)
}

func (c *CMS) submissionsDeleteBulkAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	return s.Action("deleteSelected").Label(tr(ctx, "form-submissions.actions.delete")).Color(admin.ColorDanger).
		Confirm(tr(ctx, "form-submissions.actions.delete_bulk_title"), tr(ctx, "form-submissions.actions.delete_confirm")).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			deleted, err := c.removeSubmissions(actx, selectedIDs(actx.Selection))
			if err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(choice(actx.Ctx, "form-submissions.port.deleted_count", int(deleted))).
				RefreshTable(submissionsTable), nil
		}, admin.NeedSelection)
}

func (c *CMS) submissionPage() *admin.Page {
	return &admin.Page{
		Path: "cms/submissions/{submission}", Name: "cms.submissions.show", Title: "Submission",
		TitleFn: func(ctx *admin.PageCtx) string {
			return tr(ctx.Ctx, "form-submissions.port.submission_number", "id", ctx.Params["submission"])
		},
		Breadcrumbs: func(ctx *admin.PageCtx) []admin.Crumb {
			return []admin.Crumb{
				{Label: tr(ctx.Ctx, "form-submissions.title"), URL: ctx.URL("cms.submissions")},
				{Label: "#" + ctx.Params["submission"]},
			}
		},
		View: c.submissionView,
	}
}

// submissionView shows one submission; opening a new one marks it read.
func (c *CMS) submissionView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	id, ok := idParam(ctx, "submission")
	if !ok {
		return nil, notFoundError(tr(ctx.Ctx, "form-submissions.port.no_submission"))
	}
	row, err := c.store.submission(ctx, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, notFoundError(tr(ctx.Ctx, "form-submissions.port.no_submission"))
	}
	if row.LeadStatus == LeadNew {
		if err := c.store.updateSubmissions(ctx, []int64{id}, db.Values{"lead_status": LeadRead}); err != nil {
			return nil, err
		}
		row.LeadStatus = LeadRead
	}
	meta, err := c.submissionMeta(s, ctx, row)
	if err != nil {
		return nil, err
	}
	values, err := c.submissionValues(s, ctx, row)
	if err != nil {
		return nil, err
	}

	nodes := []admin.Node{meta, values, c.submissionStatus(s, ctx, row)}
	card, err := sourcesCard(s, ctx, sources.Submission, strconv.FormatInt(id, 10))
	if err != nil {
		return nil, err
	}
	if card != nil {
		nodes = append(nodes, card)
	}

	return s.Stack(append(nodes, c.submissionFooter(s, ctx, id))...), nil
}

func metaRow(s *admin.S, label string, value admin.Node) admin.Node {
	return s.Flex(muted(s, label), value).Gap(2).Align("center")
}

func (c *CMS) submissionMeta(s *admin.S, ctx *admin.PageCtx, row *SubmissionRow) (admin.Node, error) {
	page := tr(ctx.Ctx, "common.port.deleted_page")
	if row.PageID != nil {
		p, err := c.store.page(ctx, *row.PageID)
		if err != nil {
			return nil, err
		}
		if p != nil {
			page = pageLabel(ctx.Ctx, p)
		}
	}
	submitted := ""
	if row.CreatedAt != nil {
		submitted = row.CreatedAt.In(zone(ctx.Timezone)).Format("2006-01-02 15:04")
	}
	delivery := admin.Badges{}
	for status, color := range map[SubmissionStatus]admin.Color{
		SubmissionPending: admin.ColorWarning, SubmissionProcessing: admin.ColorWarning,
		SubmissionHandled: admin.ColorSuccess, SubmissionFailed: admin.ColorDanger,
	} {
		delivery[string(status)] = admin.Badge{Label: tr(ctx.Ctx, "form-submissions.delivery."+string(status)), Color: color}
	}
	rows := []admin.Node{
		metaRow(s, tr(ctx.Ctx, "form-submissions.columns.page"), s.DisplayValue(page)),
		metaRow(s, tr(ctx.Ctx, "form-submissions.columns.form"), s.DisplayValue(c.kindLabel(ctx.Ctx, row.Kind))),
		metaRow(s, tr(ctx.Ctx, "form-submissions.columns.locale"), s.DisplayValue(row.Locale)),
		metaRow(s, tr(ctx.Ctx, "form-submissions.columns.submitted"), s.DisplayValue(submitted)),
		metaRow(s, tr(ctx.Ctx, "form-submissions.columns.delivery"), s.DisplayValue(string(row.Status)).Badge(delivery)),
	}
	if row.Status == SubmissionFailed && row.Error != nil {
		rows = append(rows, metaRow(s, tr(ctx.Ctx, "form-submissions.port.error"), s.DisplayValue(*row.Error)))
	}
	if IsRetryable(row, now(ctx)) {
		rows = append(rows, s.ActionsRow(c.retryAction(s, ctx, row.ID)))
	}
	title := tr(ctx.Ctx, "form-submissions.port.submission_number", "id", strconv.FormatInt(row.ID, 10))

	return s.Section(rows...).Title(title).Variant("card"), nil
}

// retryAction runs the handler (unless it went through) and the
// notifications again.
func (c *CMS) retryAction(s *admin.S, ctx *admin.PageCtx, id int64) *admin.ActionBuilder {
	reload := ctx.URL("cms.submissions.show", id)

	return s.Action("retrySubmission").Label(tr(ctx.Ctx, "form-submissions.actions.retry")).Icon("refresh-cw").
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			outcome, err := c.RetrySubmission(actx, id)
			if err != nil {
				return nil, err
			}
			if outcome.Retried {
				if err := c.auditRetry(actx, id); err != nil {
					return nil, err
				}
			}
			effects := admin.NewEffects()
			switch {
			case !outcome.Retried:
				effects.Notify(tr(actx.Ctx, "form-submissions.actions.already_retrying"), "warning")
			case outcome.Error != "":
				effects.Notify(tr(actx.Ctx, "form-submissions.port.retry_failed", "error", outcome.Error), "error")
			default:
				effects.Notify(tr(actx.Ctx, "form-submissions.actions.retried"))
			}

			return effects.Redirect(reload), nil
		})
}

// submissionValues are the submitted fields under the labels the block that
// took them gives (the field name otherwise).
func (c *CMS) submissionValues(s *admin.S, ctx *admin.PageCtx, row *SubmissionRow) (admin.Node, error) {
	labels, err := c.SubmissionLabels(ctx, row, ui(ctx.Ctx))
	if err != nil {
		return nil, err
	}
	payload := row.Payload()
	var entries []admin.Entry
	for _, name := range payload.Keys() {
		label := name
		for _, l := range labels {
			if l.Name == name && l.Label != "" {
				label = l.Label
			}
		}
		v, _ := payload.Get(name)
		text, ok := v.(string)
		if !ok {
			raw, _ := marshal(v)
			text = string(raw)
		}
		entries = append(entries, admin.KV(label, text))
	}

	return s.Section(s.DisplayKeyValue(entries...)).Title(tr(ctx.Ctx, "form-submissions.port.submitted_values")).Variant("card"), nil
}

// submissionStatus is the lead status and a button for each other one.
// Back to new lands on the inbox: the page itself would mark it read again.
func (c *CMS) submissionStatus(s *admin.S, ctx *admin.PageCtx, row *SubmissionRow) admin.Node {
	var buttons []*admin.ActionBuilder
	for _, status := range LeadStatuses {
		if status == row.LeadStatus {
			continue
		}
		label := strings.ToLower(leadStatusLabel(ctx.Ctx, status))
		target := ctx.URL("cms.submissions.show", row.ID)
		if status == LeadNew {
			target = ctx.URL("cms.submissions")
		}
		button := s.Action("lead_" + string(status)).
			Label(tr(ctx.Ctx, "form-submissions.status_section.set_to", "status", label)).
			Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
				if err := c.setLeadStatus(actx, []int64{row.ID}, status); err != nil {
					return nil, err
				}
				done := tr(actx.Ctx, "form-submissions.status_section.updated", "status", label)

				return admin.NewEffects().Notify(done).Redirect(target), nil
			})
		if status == LeadDiscarded {
			button = button.Color(admin.ColorDanger).
				Confirm(tr(ctx.Ctx, "form-submissions.actions.discard_title"), tr(ctx.Ctx, "form-submissions.actions.discard_confirm"))
		}
		buttons = append(buttons, button)
	}
	current := tr(ctx.Ctx, "form-submissions.status_section.title") + ": " + leadStatusLabel(ctx.Ctx, row.LeadStatus)

	return s.Section(s.DisplayText(current), s.ActionsRow(buttons...)).
		Title(tr(ctx.Ctx, "form-submissions.columns.status")).Variant("card")
}

func (c *CMS) submissionFooter(s *admin.S, ctx *admin.PageCtx, id int64) admin.Node {
	inbox := ctx.URL("cms.submissions")
	remove := s.Action("deleteSubmission").Label(tr(ctx.Ctx, "form-submissions.actions.delete")).Icon("trash").Color(admin.ColorDanger).
		Confirm(tr(ctx.Ctx, "form-submissions.actions.delete_title"), tr(ctx.Ctx, "form-submissions.actions.delete_confirm")).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			if _, err := c.removeSubmissions(actx, []int64{id}); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "form-submissions.actions.deleted")).Redirect(inbox), nil
		})
	back := s.Action("back").Label(tr(ctx.Ctx, "form-submissions.actions.close")).URL(inbox)

	return s.Flex(remove, s.Spacer(), back).Justify("end").Gap(2)
}
