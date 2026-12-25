package cms

import (
	"context"
	"errors"
	"log/slog"
	netmail "net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/notification"
	"go.laravel.com/queue"
)

/* The team's side of a submission: the form.submission notification, who gets
it, the delivery after the visitor's answer, and the admin's retry. */

// FormSubmission is the form.submission notification's key.
const FormSubmission = "form.submission"

// StaleAfter is how long a pending or processing submission may sit before
// a retry takes it over: the run that should have finished it died.
const StaleAfter = 15 * time.Minute

// FormSubmissionPayload is what a form.submission view reads: the data of
// tbtop-cms::notifications.form-submission.mail and .short, the contract of a
// host's copy of them. Its text (page name, labels, date, action label) is in
// the recipients' admin locale, ReaderLocale: the cms builds one per locale.
type FormSubmissionPayload struct {
	// SubmissionID is the inbox row's id.
	SubmissionID int64
	// PageID is the page the form is on; 0 when it has none.
	PageID int64
	// LeadIdentity is "name · email", or "—".
	LeadIdentity string
	LeadName     string
	// LeadContact is the email, else a phone.
	LeadContact string
	PageName    string
	// Locale is the page's locale (data, not the reader's).
	Locale string
	// ReaderLocale is the recipients' admin locale, the one cmsT reads in.
	ReaderLocale string
	// SubmittedAt is when it was sent, in the app's zone (APP_TIMEZONE, as
	// the admin shows it) and the reader's date format.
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
// HTML mail and a short message, in the recipient's admin locale. Both are
// views a host may override (see views.go).
type FormSubmissionType struct{}

// Key implements [NotificationType].
func (FormSubmissionType) Key() string { return FormSubmission }

// Label implements [NotificationType].
func (FormSubmissionType) Label(ctx context.Context, locale string) string {
	return lang.T(ctx, locale, "notifications.mail.subject")
}

// DefaultChannels implements [DefaultChannels].
func (FormSubmissionType) DefaultChannels() []string { return []string{"bell"} }

// Ability implements [NotificationAbility]: the inbox's.
func (FormSubmissionType) Ability() string { return AbilitySubmissions }

// FormSubmissionNotification is form.submission as laravel-go sends it: a
// payload per reader locale, on the channels the setting enables.
type FormSubmissionNotification struct {
	// Payloads are by the recipients' locale.
	Payloads map[string]FormSubmissionPayload
	Channels []string
}

// Messages are the mail and the short form, from the form-submission views,
// in to's locale.
func (n FormSubmissionNotification) Messages(ctx context.Context, to Recipient) (notification.Messages, error) {
	p, ok := n.Payloads[to.Locale]
	if !ok {
		return notification.Messages{}, nil
	}
	views := ViewNamespace + "::notifications.form-submission."

	return Messages(n.Channels,
		mail.Message{Subject: lang.T(ctx, to.Locale, "notifications.mail.subject"), View: views + "mail", Data: p},
		Short{
			Title: lang.T(ctx, to.Locale, "notifications.bell.title"), View: views + "short", Data: p,
			Action: &NotificationAction{Label: p.ActionLabel, URL: p.ActionURL},
		}), nil
}

// StaffRecipients are the site's team, every route a notification may take
// to it: each cms admin's bell, the mail to their account's address and their
// own linked Telegram chat, in their admin language; the extra mail addresses
// (notifications.mail.recipients) and, with a bot token, the Telegram groups
// (notifications.telegram.chat_ids), in the panel's default one; a chat both
// listed there and linked by an admin is the admin's. site.Notify
// then keeps the routes the type goes to (an admin's own picks, an address's
// types, the site's ticks for a group; an extra address that is a mailed
// admin's gets no second mail), and a type's Messages builds the
// channels EnabledChannels names.
//
//	staff, err := site.StaffRecipients(ctx)
//	err = site.Notify(ctx, "shop.order_placed", OrderPlaced{…}, staff...)
//
// A host whose admins are its own (Config.IsAdmin) reaches only the users
// its admin check lets in.
func (c *CMS) StaffRecipients(ctx context.Context) ([]Recipient, error) {
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}

	return c.staffRecipients(ctx, settings)
}

// AdminURL is the absolute URL of path in the admin panel, for a link in a
// notification: site.AdminURL("/shop/orders/42") is
// "https://example.com/admin/shop/orders/42".
func (c *CMS) AdminURL(path string) string {
	return c.baseURL() + c.cfg.AdminPath + "/" + strings.TrimLeft(path, "/")
}

// staffRecipients are StaffRecipients, one route each, so a delivery error
// names its channel.
func (c *CMS) staffRecipients(ctx context.Context, settings map[string]any) ([]Recipient, error) {
	admins, err := c.admins(ctx)
	if err != nil {
		return nil, err
	}
	emails, err := c.adminEmails(ctx, admins)
	if err != nil {
		return nil, err
	}
	var list []Recipient
	for _, a := range admins {
		list = append(list, Recipient{Audience: AudienceStaff, Locale: a.Locale, Bell: a.ID, User: a.ID})
	}
	for _, a := range admins {
		if emails[a.ID] != "" {
			list = append(list, Recipient{Audience: AudienceStaff, Locale: a.Locale, Email: emails[a.ID], User: a.ID})
		}
	}
	staff := func() Recipient { return Recipient{Audience: AudienceStaff, Locale: c.uiDefault()} }
	for _, e := range extraAddresses(settings) {
		r := staff()
		r.Email, r.Types = e.Email, e.Types
		if r.Types == nil {
			// Saved before addresses had types: the types the site mails.
			for _, key := range c.typeKeys {
				if e.mailsType(c, key, settings) {
					r.Types = append(r.Types, key)
				}
			}
			if r.Types == nil {
				r.Types = []string{}
			}
		}
		list = append(list, r)
	}
	if token, _ := settings["notifications.telegram.bot_token"].(string); token != "" {
		own, err := c.telegramStaff(ctx)
		if err != nil {
			return nil, err
		}
		for _, chat := range chatIDs(settings["notifications.telegram.chat_ids"]) {
			// An admin's own chat listed here too gets one message, by their picks.
			if slices.ContainsFunc(own, func(r Recipient) bool { return r.ChatID == chat }) {
				continue
			}
			r := staff()
			r.ChatID = chat
			list = append(list, r)
		}
		list = append(list, own...)
	}

	return list, nil
}

// adminEmails are the admins' account addresses, by id: the host user's
// email column when it holds a valid one.
func (c *CMS) adminEmails(ctx context.Context, admins []adminRecipient) (map[string]string, error) {
	out := map[string]string{}
	if len(admins) == 0 {
		return out, nil
	}
	ids := make([]any, len(admins))
	for i, a := range admins {
		ids[i] = userKeyValue(a.ID)
	}
	rows, err := db.Table(c.cfg.UsersTable).Select("id", "email").WhereIn("id", ids).Get[struct {
		ID    string  `db:"id"`
		Email *string `db:"email"`
	}](ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		email := strings.TrimSpace(derefString(r.Email))
		if a, err := netmail.ParseAddress(email); err == nil && a.Address == email {
			out[r.ID] = email
		}
	}

	return out, nil
}

// channelErrors are the site's ticked channels for typeKey that reach
// nobody: mail with no address, Telegram with no bot or no chat.
func channelErrors(site []string, routed []Recipient, settings map[string]any) []string {
	var errs []string
	if slices.Contains(site, "mail") && !slices.ContainsFunc(routed, func(r Recipient) bool { return r.Email != "" && r.Audience == AudienceStaff }) {
		errs = append(errs, "Mail notifications are enabled but no recipients are configured.")
	}
	if slices.Contains(site, "telegram") {
		token, _ := settings["notifications.telegram.bot_token"].(string)
		if token == "" || !slices.ContainsFunc(routed, func(r Recipient) bool { return r.ChatID != "" }) {
			errs = append(errs, "Telegram notifications are enabled but the bot token or chat IDs are not configured.")
		}
	}

	return errs
}

// DeliverSubmission is the queued job that tells the team of a stored
// submission: it marks the row handled, or failed with every distinct
// channel error. It takes the row only while it is pending, and runs once: a
// retry is the admin's, from the inbox (a second run would ring the bells
// that went through again). The submit route dispatches it.
type DeliverSubmission struct {
	ID int64 `json:"id"`
}

// JobName names the job on the queue.
func (DeliverSubmission) JobName() string { return "tbtop-cms.forms.deliver" }

// JobOptions: one attempt.
func (DeliverSubmission) JobOptions() queue.Options { return queue.Options{Tries: 1} }

// Handle sends the notifications.
func (j DeliverSubmission) Handle(ctx context.Context) error {
	c := From(ctx)
	claimed, err := c.store.claimSubmission(ctx, j.ID, SubmissionPending, nil)
	if err != nil || !claimed {
		return err
	}
	errs, err := c.notifySubmission(ctx, j.ID)
	if err != nil {
		return err
	}

	return c.releaseSubmission(ctx, j.ID, strings.Join(errs, " | "))
}

// Failed marks the row failed when the job could not finish.
func (j DeliverSubmission) Failed(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "form.notify.failed", "submission", j.ID, "error", err)
	_, uerr := db.Table(tableSubmissions).WhereEq("id", j.ID).WhereIn("status", []any{SubmissionPending, SubmissionProcessing}).
		Update(ctx, db.Values{"status": SubmissionFailed, "error": err.Error(), "updated_at": now(ctx)})

	return uerr
}

// RetryOutcome is what an admin's retry did.
type RetryOutcome struct {
	// Retried is false when the row is gone, already being retried, or
	// neither failed nor stale.
	Retried bool
	// Error is "" when the retry went through.
	Error string
}

// IsRetryable is whether a retry would take the row at the time at. Such
// a row failed, or is pending or processing and left stale.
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
		report(ctx, err, "retrying a submission", "cms.submission", id)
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
	enabled, err := c.channelsFor(ctx, FormSubmission, settings)
	if err != nil {
		return nil, err
	}
	staff, err := c.staffRecipients(ctx, settings)
	if err != nil {
		return nil, err
	}
	recipients, err := c.routeRecipients(ctx, FormSubmission, staff)
	if err != nil {
		return nil, err
	}
	errs := channelErrors(c.siteChannels(FormSubmission, settings), recipients, settings)
	// One payload per locale: its own text follows the readers'.
	n := FormSubmissionNotification{Payloads: map[string]FormSubmissionPayload{}, Channels: enabled}
	for _, r := range recipients {
		if _, seen := n.Payloads[r.Locale]; seen {
			continue
		}
		if n.Payloads[r.Locale], err = c.submissionPayload(ctx, row, r.Locale); err != nil {
			return nil, err
		}
	}
	// Each recipient has one route, so its error names its channel.
	var send notification.Notification[Recipient] = n
	if own := c.cfg.Notifications.FormSubmission; own != nil {
		send = own(n)
	}
	if err := c.Notify(ctx, FormSubmission, send, recipients...); err != nil {
		var failed interface{ Unwrap() []error }
		var one *SendError
		if !errors.As(err, &one) || !errors.As(err, &failed) {
			return nil, err
		}
		for _, err := range failed.Unwrap() {
			var send *SendError
			if errors.As(err, &send) {
				if e := deliveryError(send.To, send.Err); !slices.Contains(errs, e) {
					errs = append(errs, e)
				}
			}
		}
	}

	return errs, nil
}

// submissionPayload is the row's form.submission payload, its text in locale.
func (c *CMS) submissionPayload(ctx context.Context, row *SubmissionRow, locale string) (FormSubmissionPayload, error) {
	pageName := ""
	if row.PageID != nil {
		pageName = lang.With(ctx, locale, "form-submissions.values.page_number", "id", strconv.FormatInt(*row.PageID, 10))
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
		SubmissionID: row.ID, PageName: pageName, Locale: row.Locale, ReaderLocale: locale,
		ActionURL:   c.AdminURL("/cms/submissions/" + strconv.FormatInt(row.ID, 10)),
		ActionLabel: lang.T(ctx, locale, "notifications.bell.view"),
	}
	if row.PageID != nil {
		p.PageID = *row.PageID
	}
	if p.LeadIdentity == "" {
		p.LeadIdentity = lang.T(ctx, locale, "form-submissions.values.lead_unknown")
	}
	if row.CreatedAt != nil {
		p.SubmittedAt = formatPHPDate(row.CreatedAt.In(admin.Timezone(ctx)), lang.T(ctx, locale, "form-submissions.date_format"))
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
func deliveryError(to Recipient, err error) string {
	var channel *ChannelError
	if errors.As(err, &channel) {
		return channel.Error()
	}
	if inner := errors.Unwrap(err); inner != nil {
		err = inner
	}
	if to.Email != "" {
		return "Mail delivery failed: " + err.Error()
	}

	return "Delivery failed: " + err.Error()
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
