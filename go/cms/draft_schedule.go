package cms

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/notification"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

/* A draft that publishes itself (Config.Drafts): the editor's "Publish the
edits at" or the API's publish_at sets tbtop_page_drafts.publish_at, and the
cms's schedule puts every due draft on the site, late ones too. One that
cannot go live leaves the site as it is and stays a draft without a date: the
editor shows why and the staff hear page.publish_failed. */

// DraftPublishFailed is the page.publish_failed notification's key.
const DraftPublishFailed = "page.publish_failed"

// errNothingToSchedule: a publish time for a page without edits.
var errNothingToSchedule = errors.New("cms: the page has no edits to schedule")

// draftProblem is one thing that keeps a draft off the site: a key under
// pages.drafts.problems and its pairs, so each reader gets their language.
type draftProblem struct {
	Key   string   `json:"key"`
	Pairs []string `json:"pairs,omitempty"`
	// field is the API input the problem sits under.
	field string
}

func (p draftProblem) text(ctx context.Context, locale string) string {
	return lang.With(ctx, locale, "pages.drafts.problems."+p.Key, p.Pairs...)
}

// problems are why the draft last failed to publish itself; none for nil.
func (d *pageDraft) problems() []draftProblem {
	var out []draftProblem
	if d != nil && d.PublishError != nil {
		_ = json.Unmarshal([]byte(*d.PublishError), &out)
	}

	return out
}

// nameProblems are the locales the site shows that p has no name in.
func (a *apiCall) nameProblems(p *PageRow) []draftProblem {
	var out []draftProblem
	names := p.Translations(requiredText)
	for _, locale := range a.locales.active {
		if name, _ := names[locale].(string); strings.TrimSpace(name) == "" {
			out = append(out, draftProblem{"name", []string{"locale", locale}, "translations." + locale + "." + requiredText})
		}
	}

	return out
}

// draftProblems are what keeps next, live with its draft over it, off the
// site: a missing name, a block that would not show whole, a place the tree
// no longer allows.
func (a *apiCall) draftProblems(live, next *PageRow) ([]draftProblem, error) {
	out := a.nameProblems(next)
	for _, issue := range a.checkBlocks(next) {
		if issue.level == "error" {
			issue.problem.field = issue.field
			out = append(out, issue.problem)
		}
	}
	p := placement{
		id: next.ID, typ: next.Type, parentID: next.ParentID,
		typeChanged: next.Type != live.Type, parentChanged: !sameID(next.ParentID, live.ParentID),
	}
	if p.typeChanged || p.parentChanged {
		msg, err := a.c.checkPlacement(a, a.translate(), p)
		if err != nil {
			return nil, err
		}
		if msg != "" {
			out = append(out, draftProblem{"other", []string{"message", msg}, "parent_id"})
		}
	}

	return out, nil
}

// draftProblemsOf is draftProblems outside an API call.
func (c *CMS) draftProblemsOf(ctx context.Context, live, next *PageRow) ([]draftProblem, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, err
	}
	call := &apiCall{Context: ctx, c: c, token: &apiToken{}, input: map[string]any{}, locales: newAPILocales(languages), params: map[string]string{}, host: true}

	return call.draftProblems(live, next)
}

// scheduleDraft sets when page's draft publishes itself, nil for never.
func (c *CMS) scheduleDraft(ctx context.Context, page *PageRow, at *time.Time) error {
	return c.lockedPage(ctx, page, func(ctx context.Context, live *PageRow) error {
		n, err := db.Table(tablePageDrafts).WhereEq("page_id", live.ID).
			Update(ctx, db.Values{"publish_at": at, "publish_error": nil, "updated_at": now(ctx)})
		if err != nil {
			return err
		}
		if n == 0 {
			return errPageConflict
		}

		return bumpPageLock(ctx, live.ID)
	})
}

// unscheduleDraft drops the publish time of page id's draft: a page taken off
// the site does not come back by itself.
func (c *CMS) unscheduleDraft(ctx context.Context, id int64) error {
	if !c.cfg.Drafts {
		return nil
	}
	_, err := db.Table(tablePageDrafts).WhereEq("page_id", id).Update(ctx, db.Values{"publish_at": nil})

	return err
}

// publishDueDrafts puts the drafts whose publish_at has come on the site, the
// earliest first. Run every minute by the cms's schedule.
func (c *CMS) publishDueDrafts(ctx context.Context) error {
	due, err := db.Table(tablePageDrafts).WhereNotNull("publish_at").Where("publish_at", "<=", now(ctx)).
		OrderBy("publish_at").OrderBy("id").Pluck[int64](ctx, "page_id")
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range due {
		errs = append(errs, c.publishDue(ctx, id))
	}

	return errors.Join(errs...)
}

// publishDue publishes page id's due draft as the person who saved it.
func (c *CMS) publishDue(ctx context.Context, id int64) error {
	draft, err := c.draftOf(ctx, id)
	if err != nil || draft == nil {
		return err
	}
	live, err := c.store.page(ctx, id)
	if err != nil {
		return err
	}
	if live == nil { // in the trash
		return c.unscheduleDraft(ctx, id)
	}
	next, err := draft.over(live)
	if err != nil {
		return err
	}
	problems, err := c.draftProblemsOf(ctx, live, next)
	if err != nil {
		return err
	}
	if len(problems) == 0 {
		values := draft.values()
		values["status"] = "published"
		if next.PublishedAt == nil {
			values["published_at"] = now(ctx)
		}
		user := derefString(draft.UserID)
		err := c.publishDraft(actingAs(ctx, user, "schedule"), live, values, draft.slugs(), live.LockVersion, user)
		if err == nil || errors.Is(err, errPageConflict) {
			// Someone saved this second: the next run takes what they left.
			return nil
		}
		report(ctx, err, "publishing a scheduled draft", "cms.page", id)
		problems = []draftProblem{{Key: "other", Pairs: []string{"message", err.Error()}}}
	}
	// Only the draft just tried: one saved meanwhile has its own date.
	n, err := db.Table(tablePageDrafts).WhereEq("id", draft.ID).WhereEq("publish_at", draft.PublishAt).
		Update(ctx, db.Values{"publish_at": nil, "publish_error": jsonColumn(problems)})
	if err != nil || n == 0 {
		return err
	}

	return c.notifyPublishFailed(ctx, next, problems)
}

func (c *CMS) notifyPublishFailed(ctx context.Context, page *PageRow, problems []draftProblem) error {
	channels, err := c.EnabledChannels(ctx, DraftPublishFailed)
	if err != nil {
		return err
	}
	staff, err := c.StaffRecipients(ctx)
	if err != nil {
		return err
	}
	n := DraftPublishFailedNotification{
		PageID: page.ID, Names: map[string]string{}, URL: c.AdminURL("/cms/pages/" + strconv.FormatInt(page.ID, 10) + "/edit"),
		Problems: map[string][]string{}, Channels: channels,
	}
	for locale, name := range page.Translations("name") {
		n.Names[locale] = asString(name)
	}
	for _, r := range staff {
		if _, done := n.Problems[r.Locale]; done {
			continue
		}
		for _, p := range problems {
			n.Problems[r.Locale] = append(n.Problems[r.Locale], p.text(ctx, r.Locale))
		}
	}
	if err := c.Notify(ctx, DraftPublishFailed, n, staff...); err != nil {
		report(ctx, err, "notifying staff of a draft that did not publish")
	}

	return nil
}

// DraftPublishFailedType is page.publish_failed: a scheduled draft that could
// not go live. Staff only, mail and bell by default.
type DraftPublishFailedType struct{}

// Key implements [NotificationType].
func (DraftPublishFailedType) Key() string { return DraftPublishFailed }

// Label implements [NotificationType].
func (DraftPublishFailedType) Label(ctx context.Context, locale string) string {
	return lang.T(ctx, locale, "pages.drafts.failed.label")
}

// DefaultChannels implements [DefaultChannels].
func (DraftPublishFailedType) DefaultChannels() []string { return []string{"mail", "bell"} }

// Ability implements [NotificationAbility]: the pages'.
func (DraftPublishFailedType) Ability() string { return AbilityPages }

// DraftPublishFailedNotification is page.publish_failed as laravel-go sends it.
type DraftPublishFailedNotification struct {
	PageID int64
	// Names is the page's name by site locale, URL its editor.
	Names map[string]string
	URL   string
	// Problems are the reasons by recipient locale.
	Problems map[string][]string
	Channels []string
}

// Messages are a plain mail and the short form, in to's locale.
func (n DraftPublishFailedNotification) Messages(ctx context.Context, to Recipient) (notification.Messages, error) {
	name := n.Names[to.Locale]
	for _, locale := range sortedKeys(n.Names) {
		if name == "" {
			name = n.Names[locale]
		}
	}
	if name == "" {
		name = "#" + strconv.FormatInt(n.PageID, 10)
	}
	title := lang.T(ctx, to.Locale, "pages.drafts.failed.title")
	lines := append([]string{name, lang.T(ctx, to.Locale, "pages.drafts.failed.body")}, n.Problems[to.Locale]...)
	body := "<b>" + html.EscapeString(title) + "</b>"
	for _, l := range lines {
		body += "\n" + html.EscapeString(l)
	}

	return Messages(n.Channels,
		mail.Message{Subject: title + ": " + name, Text: strings.Join(append(lines, n.URL), "\n\n")},
		Short{Title: title, Body: body, Action: &NotificationAction{Label: lang.T(ctx, to.Locale, "pages.drafts.failed.open"), URL: n.URL}}), nil
}
