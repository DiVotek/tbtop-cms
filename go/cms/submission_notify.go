package cms

import (
	"context"
	"html"
	"log/slog"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"go.laravel.com/db"
)

/* The team's side of a submission: the form.submission notification, who
gets it, the delivery after the visitor's answer, and the admin's retry. A
port of PHP SubmissionNotifier, FormSubmissionRecipients and
SubmissionRetrier. */

// FormSubmission is the form.submission notification's key.
const FormSubmission = "form.submission"

// StaleAfter is how long a pending or processing submission may sit before
// a retry takes it over: the run that should have finished it died.
const StaleAfter = 15 * time.Minute

// FormSubmissionPayload is what a form.submission template reads. Its text
// (page name, labels, date, action label) is in the recipients' admin
// locale: the cms builds one per locale.
type FormSubmissionPayload struct {
	// LeadIdentity is "name · email", or "—".
	LeadIdentity string
	LeadName     string
	// LeadContact is the email, else a phone.
	LeadContact string
	PageName    string
	// Locale is the page's locale (data, not the reader's).
	Locale      string
	SubmittedAt string
	// Fields are each submitted value in the form's order, with its label.
	Fields      []SubmittedField
	ActionURL   string
	ActionLabel string
}

// SubmittedField is one submitted value.
type SubmittedField struct {
	Key, Label, Value string
}

// FormSubmissionType is form.submission: staff only, bell by default, an
// HTML mail and a short message, in the recipient's admin locale.
type FormSubmissionType struct{}

func (FormSubmissionType) Key() string { return FormSubmission }
func (FormSubmissionType) Label(locale string) string {
	return lang.T(locale, "notifications.mail.subject")
}
func (FormSubmissionType) Group() string             { return "forms" }
func (FormSubmissionType) DefaultChannels() []string { return []string{"bell"} }

func (FormSubmissionType) Render(p FormSubmissionPayload, format Format, locale string) (*Rendered, error) {
	var subject, body string
	switch format {
	case FormatHTML:
		subject, body = lang.T(locale, "notifications.mail.subject"), submissionHTML(p, locale)
	case FormatShort:
		subject, body = lang.T(locale, "notifications.bell.title"), submissionShort(p, locale)
	default:
		return nil, nil
	}

	return &Rendered{Subject: subject, Body: body, Action: &NotificationAction{Label: p.ActionLabel, URL: p.ActionURL}}, nil
}

func submissionHTML(p FormSubmissionPayload, locale string) string {
	var b strings.Builder
	line := func(label, value string) {
		b.WriteString("<p><strong>" + html.EscapeString(label) + ":</strong> " + value + "</p>\n")
	}
	for _, f := range p.Fields {
		line(f.Label, strings.ReplaceAll(html.EscapeString(f.Value), "\n", "<br />\n"))
	}
	line(lang.T(locale, "notifications.mail.fields.page"), html.EscapeString(p.PageName))
	line(lang.T(locale, "notifications.mail.fields.locale"), html.EscapeString(p.Locale))
	line(lang.T(locale, "notifications.mail.fields.submitted_at"), html.EscapeString(p.SubmittedAt))
	b.WriteString(`<p><a href="` + html.EscapeString(p.ActionURL) + `">` + html.EscapeString(lang.T(locale, "notifications.mail.view_submission")) + "</a></p>\n")

	return b.String()
}

func submissionShort(p FormSubmissionPayload, locale string) string {
	lines := []string{"<b>" + html.EscapeString(lang.T(locale, "notifications.telegram.message_title")) + "</b>"}
	if p.LeadName == "" && p.LeadContact == "" {
		lines = append(lines, html.EscapeString(p.LeadIdentity))
	}
	for _, s := range []string{p.LeadName, p.LeadContact} {
		if s != "" {
			lines = append(lines, html.EscapeString(s))
		}
	}
	lines = append(lines, lang.T(locale, "notifications.mail.fields.page")+": "+html.EscapeString(p.PageName), html.EscapeString(p.ActionURL))

	return strings.Join(lines, "\n")
}

// submissionRecipients are form.submission's recipients on the enabled
// channels, and an error for each enabled channel with nobody to send to.
// The bell goes to every cms admin in their own UI locale; a mail address or
// a chat belongs to no admin and reads the panel's default locale.
// StaffRecipients are the site's team, as the cms reaches it for a form
// submission: every cms admin's bell in their own UI locale, the staff mail
// addresses (notifications.mail.recipients) and, with a bot token, the
// Telegram chats (notifications.telegram.chat_ids), both in the panel's
// default locale. [CMS.Notify] then keeps the channels the type has enabled.
//
//	staff, err := site.StaffRecipients(ctx)
//	_, err = site.Notify(ctx, "shop.order_placed", payload, staff)
//
// A host whose admins are its own (Config.IsAdmin) gets bell entries only
// for the users its admin check lets in.
func (c *CMS) StaffRecipients(ctx context.Context) ([]Recipient, error) {
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	list, _, err := c.submissionRecipients(ctx, []string{"bell", "mail", "telegram"}, settings)

	return list, err
}

// AdminURL is the absolute URL of path in the admin panel, for a link in a
// notification: site.AdminURL("/shop/orders/42") is
// "https://example.com/admin/shop/orders/42".
func (c *CMS) AdminURL(path string) string {
	return c.baseURL() + c.cfg.AdminPath + "/" + strings.TrimLeft(path, "/")
}

// staffEmails are the valid notifications.mail.recipients addresses.
func staffEmails(settings map[string]any) []string {
	var emails []string
	for _, e := range listSetting(settings["notifications.mail.recipients"]) {
		if a, err := mail.ParseAddress(e); err == nil && a.Address == e {
			emails = append(emails, e)
		}
	}

	return emails
}

func (c *CMS) submissionRecipients(ctx context.Context, enabled []string, settings map[string]any) ([]Recipient, []string, error) {
	staff := func() Recipient { return Recipient{Audience: AudienceStaff, Locale: c.uiDefault()} }
	var list []Recipient
	var errs []string
	if slices.Contains(enabled, "bell") {
		admins, err := c.admins(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, a := range admins {
			list = append(list, Recipient{Audience: AudienceStaff, Locale: a.Locale, Bell: a.ID})
		}
	}
	if slices.Contains(enabled, "mail") {
		emails := staffEmails(settings)
		if len(emails) == 0 {
			errs = append(errs, "Mail notifications are enabled but no recipients are configured.")
		}
		for _, e := range emails {
			r := staff()
			r.Email = e
			list = append(list, r)
		}
	}
	if slices.Contains(enabled, "telegram") {
		token, _ := settings["notifications.telegram.bot_token"].(string)
		chats := chatIDs(settings["notifications.telegram.chat_ids"])
		if token == "" || len(chats) == 0 {
			errs = append(errs, "Telegram notifications are enabled but the bot token or chat IDs are not configured.")
		}
		for _, chat := range chats {
			if token != "" {
				r := staff()
				r.ChatID = chat
				list = append(list, r)
			}
		}
	}

	return list, errs, nil
}

// DeliverSubmission sends a stored submission's notifications and marks it
// handled, or failed with every distinct channel error. It takes the row
// only while it is pending. The submit route runs it after the response.
func (c *CMS) DeliverSubmission(ctx context.Context, id int64) error {
	claimed, err := c.store.claimSubmission(ctx, id, SubmissionPending, nil)
	if err != nil || !claimed {
		return err
	}
	errs, err := c.notifySubmission(ctx, id)
	if err != nil {
		slog.ErrorContext(ctx, "form.notify.failed", "submission", id, "error", err)
		errs = []string{err.Error()}
	}

	return c.releaseSubmission(ctx, id, strings.Join(errs, " | "))
}

// RetryOutcome is what an admin's retry did.
type RetryOutcome struct {
	// Retried is false when the row is gone, already being retried, or
	// neither failed nor stale.
	Retried bool
	// Error is "" when the retry went through.
	Error string
}

// IsRetryable is whether a retry would take the row at at: failed, or
// pending or processing and left stale.
func IsRetryable(row *SubmissionRow, at time.Time) bool {
	switch row.Status {
	case SubmissionFailed:
		return true
	case SubmissionPending, SubmissionProcessing:
		return row.UpdatedAt != nil && row.UpdatedAt.Before(at.Add(-StaleAfter))
	}

	return false
}

// RetrySubmission runs both sides again: the block's handler unless it
// already succeeded (it is not idempotent), then the notifications. A
// failing handler stops there: the team is not told about a submission the
// block did not take.
func (c *CMS) RetrySubmission(ctx context.Context, id int64) (RetryOutcome, error) {
	stale := now(ctx).Add(-StaleAfter)
	claimed := false
	for _, claim := range []struct {
		from   SubmissionStatus
		before *time.Time
	}{{SubmissionFailed, nil}, {SubmissionPending, &stale}, {SubmissionProcessing, &stale}} {
		ok, err := c.store.claimSubmission(ctx, id, claim.from, claim.before)
		if err != nil {
			return RetryOutcome{}, err
		}
		if ok {
			claimed = true

			break
		}
	}
	if !claimed {
		return RetryOutcome{}, nil
	}
	message, err := c.rerunSubmission(ctx, id)
	if err != nil {
		slog.ErrorContext(ctx, "form.retry.failed", "submission", id, "error", err)
		message = err.Error()
	}

	return RetryOutcome{Retried: true, Error: message}, c.releaseSubmission(ctx, id, message)
}

// rerunSubmission is the handler again (unless it went through) and the
// notifications; the message is the failure, "" on success.
func (c *CMS) rerunSubmission(ctx context.Context, id int64) (string, error) {
	row, err := c.store.submission(ctx, id)
	if err != nil || row == nil {
		return "Submission no longer exists.", err
	}
	if row.HandledAt == nil {
		message, err := c.rerunHandler(ctx, row)
		if err != nil || message != "" {
			return message, err
		}
		if err := c.store.updateSubmissions(ctx, []int64{id}, db.Values{"handled_at": now(ctx)}); err != nil {
			return "", err
		}
	}
	errs, err := c.notifySubmission(ctx, id)

	return strings.Join(errs, " | "), err
}

func (c *CMS) rerunHandler(ctx context.Context, row *SubmissionRow) (string, error) {
	var page *PageRow
	if row.PageID != nil {
		p, err := c.store.page(ctx, *row.PageID)
		if err != nil {
			return "", err
		}
		page = p
	}
	if page == nil {
		return "Page no longer exists.", nil
	}
	locales, err := c.submitLocales(ctx, row.Locale)
	if err != nil {
		return "", err
	}
	locales.Locale = row.Locale
	found, err := c.locate(ctx, page, row.BlockID, locales)
	if err != nil {
		return "", err
	}
	if found == nil {
		return "Form block no longer exists on the page.", nil
	}
	sc := &SubmitContext{
		Context: ctx, Locale: row.Locale, DefaultLocale: locales.Fallback, Page: page,
		c: c, blockID: row.BlockID, kind: found.entry.kind, retry: row.ID,
	}
	if err := found.entry.form.rerun(sc, found.entry.block, found.data, []byte(row.RawPayload)); err != nil {
		return err.Error(), nil
	}

	return "", nil
}

// notifySubmission sends form.submission for the row; every distinct error,
// misconfigured channels first.
func (c *CMS) notifySubmission(ctx context.Context, id int64) ([]string, error) {
	row, err := c.store.submission(ctx, id)
	if err != nil || row == nil {
		return nil, err
	}
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	enabled := enabledChannels(FormSubmission, typeDefaultChannels(c.notificationTypes[FormSubmission].NotificationType), settings)
	recipients, errs, err := c.submissionRecipients(ctx, enabled, settings)
	if err != nil {
		return nil, err
	}
	// One payload per locale: its own text follows the readers'.
	var locales []string
	byLocale := map[string][]Recipient{}
	for _, r := range recipients {
		if _, seen := byLocale[r.Locale]; !seen {
			locales = append(locales, r.Locale)
		}
		byLocale[r.Locale] = append(byLocale[r.Locale], r)
	}
	var deliveries []Delivery
	for _, locale := range locales {
		payload, err := c.submissionPayload(ctx, row, locale)
		if err != nil {
			return nil, err
		}
		sent, err := c.Notify(ctx, FormSubmission, payload, byLocale[locale])
		deliveries = append(deliveries, sent...)
		if err != nil {
			return nil, err
		}
	}
	for _, d := range deliveries {
		if d.Error == "" {
			continue
		}
		if e := c.deliveryError(d); !slices.Contains(errs, e) {
			errs = append(errs, e)
		}
	}

	return errs, nil
}

// submissionPayload is the row's form.submission payload, its text in locale.
func (c *CMS) submissionPayload(ctx context.Context, row *SubmissionRow, locale string) (FormSubmissionPayload, error) {
	pageName := ""
	if row.PageID != nil {
		pageName = lang.With(locale, "form-submissions.values.page_number", "id", strconv.FormatInt(*row.PageID, 10))
		page, err := c.store.page(ctx, *row.PageID)
		if err != nil {
			return FormSubmissionPayload{}, err
		}
		if page != nil && page.NameIn(locale) != "" {
			pageName = page.NameIn(locale)
		}
	}
	labels, err := c.SubmissionLabels(ctx, row, locale)
	if err != nil {
		return FormSubmissionPayload{}, err
	}
	payload := row.Payload()
	p := FormSubmissionPayload{
		LeadIdentity: LeadLabel(payload), LeadName: LeadName(payload), LeadContact: LeadContact(payload),
		PageName: pageName, Locale: row.Locale,
		ActionURL:   c.AdminURL("/cms/submissions/" + strconv.FormatInt(row.ID, 10)),
		ActionLabel: lang.T(locale, "notifications.bell.view"),
	}
	if p.LeadIdentity == "" {
		p.LeadIdentity = lang.T(locale, "form-submissions.values.lead_unknown")
	}
	if row.CreatedAt != nil {
		p.SubmittedAt = formatPHPDate(row.CreatedAt.UTC(), lang.T(locale, "form-submissions.date_format"))
	}
	for _, key := range payload.Keys() {
		label := key
		for _, l := range labels {
			if l.Name == key && strings.TrimSpace(l.Label) != "" {
				label = l.Label
			}
		}
		v, _ := payload.Get(key)
		p.Fields = append(p.Fields, SubmittedField{Key: key, Label: label, Value: displayValue(v)})
	}

	return p, nil
}

// displayValue is a submitted value as text: a scalar as is, a list or an
// object as JSON.
func displayValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "1"
		}

		return ""
	case float64:
		return formatNumber(x)
	}
	raw, _ := marshal(v)

	return string(raw)
}

// deliveryError is a failed delivery as the inbox shows it.
func (c *CMS) deliveryError(d Delivery) string {
	name := map[string]string{"mail": "Mail", "telegram": "Telegram", "bell": "Bell"}[d.Channel]
	if name == "" {
		name = d.Channel
		if ch, ok := c.channels[d.Channel]; ok {
			name = ch.Label()
		}
	}
	if d.Rendering {
		return "Couldn't render the " + name + " notification: " + d.Error
	}
	if d.Channel == "bell" {
		return "Bell notification failed: " + d.Error
	}

	return name + " delivery failed: " + d.Error
}

// releaseSubmission ends a claimed run: handled, or failed with message.
func (c *CMS) releaseSubmission(ctx context.Context, id int64, message string) error {
	values := db.Values{"status": SubmissionHandled, "error": nil, "updated_at": now(ctx)}
	if message != "" {
		values = db.Values{"status": SubmissionFailed, "error": message, "updated_at": now(ctx)}
	}
	_, err := db.Table(tableSubmissions).WhereEq("id", id).WhereEq("status", SubmissionProcessing).Update(ctx, values)

	return err
}
