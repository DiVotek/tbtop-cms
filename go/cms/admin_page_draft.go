package cms

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/db"
)

/* The page editor over a draft (Config.Drafts): Save draft, Publish, Discard
changes, Unpublish and View draft, and the warning when the page itself changed
under the draft. */

// pageTarget is page as its editor opens it: with its draft over it.
func (c *CMS) pageTarget(ctx context.Context, page *PageRow) (blockTarget, error) {
	draft, err := c.draftOf(ctx, page.ID)
	if err != nil {
		return blockTarget{}, err
	}

	return c.targetOf(ctx, page, draft)
}

func (c *CMS) targetOf(ctx context.Context, page *PageRow, draft *pageDraft) (blockTarget, error) {
	shown, err := draft.over(page)
	if err != nil {
		return blockTarget{}, err
	}

	return blockTarget{
		page: shown, live: page, draft: draft, drafting: c.drafting(page, draft, now(ctx)), content: shown.Content(),
	}, nil
}

// overSlugs are rows with the draft's slugs in place of the stored ones, for
// the editor's form.
func (d *pageDraft) overSlugs(rows []SlugRow) []SlugRow {
	out := append([]SlugRow(nil), rows...)
	for locale, slug := range d.slugs() {
		if row := findSlug(out, locale); row != nil {
			row.Slug = slug
		} else {
			out = append(out, SlugRow{PageID: d.PageID, Locale: locale, Slug: slug})
		}
	}

	return out
}

// draftAction saves the form as the page's draft. An unfinished draft is fine:
// the form's rules run on Publish.
func (e *blockEditor) draftAction(s *admin.S, ctx *admin.Ctx, name string) admin.Node {
	a := s.Action(name).Label(tr(ctx, "pages.drafts.save")).Outlined().WithoutValidation().
		Handle(e.handler(nil), admin.NeedForm)
	if name == "save" {
		a = a.Keybinding("mod+s")
	}

	return a
}

// draftWarning says that the page itself changed under its draft, and why a
// scheduled draft did not, or would not, go live.
func (c *CMS) draftWarning(s *admin.S, ctx *admin.Ctx, target blockTarget) ([]admin.Node, error) {
	moved, err := target.draft.movedUnder(target.live)
	if err != nil {
		return nil, err
	}
	scheduled := target.draft != nil && target.draft.PublishAt != nil
	var out []admin.Node
	if moved && !scheduled {
		out = append(out, s.DisplayAlert(tr(ctx, "pages.drafts.moved_under")).Color(admin.ColorWarning))
	}
	key, problems := "failed", target.draft.problems()
	if scheduled {
		key = "will_fail"
		d := goingLive{draft: target.draft, live: target.live, next: target.page, at: *target.draft.PublishAt}
		if problems, err = c.draftProblems(ctx, ui(ctx), d); err != nil {
			return nil, err
		}
	}
	if len(problems) > 0 {
		out = append(out, s.DisplayAlert(draftProblemsText(ctx, problems)).Title(tr(ctx, "pages.drafts.schedule."+key)).Color(admin.ColorDanger))
	}

	return out, nil
}

func draftProblemsText(ctx *admin.Ctx, problems []draftProblem) string {
	lines := make([]string, len(problems))
	for i, p := range problems {
		lines[i] = tr(ctx, "pages.drafts.problems."+p.Key, p.Pairs...)
	}

	return strings.Join(lines, " ")
}

// draftScheduleField is the form's field for when the draft publishes itself.
const draftScheduleField = "draft_publish_at"

// draftDate is the form's publish time of the draft and whether the form
// changes it; a refusal for one that cannot be.
func (c *CMS) draftDate(ctx *admin.ActionCtx, target blockTarget, form map[string]any) (*time.Time, bool, refusal) {
	var stored *time.Time
	if target.draft != nil {
		stored = target.draft.PublishAt
	}
	v, sent := form[draftScheduleField]
	at, ok := formTime(v, ctx.Ctx.Timezone)
	if !sent || !ok || sameTime(stored, at) {
		return stored, false, refusal{}
	}
	if at != nil && !at.After(now(ctx)) {
		return nil, false, refuse(draftScheduleField, tr(ctx.Ctx, "pages.drafts.schedule.past"))
	}

	return at, true, refusal{}
}

// draftView is the status bar's link to the page with its draft; to is the
// page's address on the site. None without a draft.
func (c *CMS) draftView(s *admin.S, ctx *admin.Ctx, target blockTarget, to string) []admin.Node {
	if target.draft == nil || target.live.isErrorPage() {
		return nil
	}

	return []admin.Node{s.Action("pageDraftView").Label(tr(ctx, "pages.drafts.view")).Icon("eye").
		URL(to + "?" + draftParam + "=1").OpenURLInNewTab()}
}

// draftActions are the footer's actions on a page whose edits go to a draft:
// Unpublish and Discard edits.
func (c *CMS) draftActions(s *admin.S, ctx *admin.Ctx, target blockTarget) []admin.Node {
	if !target.drafting {
		return nil
	}
	var out []admin.Node
	page := target.live
	reload := func(actx *admin.ActionCtx, message string, err error) (admin.Outcome, error) {
		effects := admin.NewEffects()
		switch {
		case errors.Is(err, errPageConflict):
			effects = effects.Notify(tr(actx.Ctx, "pages.conflict.message"), "error")
		case err != nil:
			return nil, err
		default:
			effects = effects.Notify(tr(actx.Ctx, message))
		}

		return effects.Redirect(actx.URL("cms.pages.edit", page.ID)), nil
	}
	if target.draft != nil {
		out = append(out, s.Action("pageDraftDiscard").Label(tr(ctx, "pages.drafts.discard")).Color(admin.ColorDanger).Outlined().
			Confirm(tr(ctx, "pages.drafts.discard_title"), tr(ctx, "pages.drafts.discard_confirm")).
			Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
				return reload(actx, "pages.drafts.discarded", c.discardDraft(actx, page, auth.ID(actx)))
			}))
	}
	if page.Status == "published" && !page.IsSystem {
		out = append(out, s.Action("pageUnpublish").Label(tr(ctx, "pages.drafts.unpublish")).Outlined().
			Confirm(tr(ctx, "pages.drafts.unpublish_title"), tr(ctx, "pages.drafts.unpublish_confirm")).
			Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
				return reload(actx, "pages.drafts.unpublished", c.unpublishPage(actx, page, auth.ID(actx)))
			}))
	}

	return out
}

// unpublishPage takes page off the site; its draft stays, without a date.
func (c *CMS) unpublishPage(ctx context.Context, page *PageRow, userID string) error {
	return c.moveStatus(ctx, page, "draft", func(ctx context.Context) error {
		written, err := c.store.updatePageIf(ctx, page.ID, db.Values{"status": "draft"}, userID, page.LockVersion)
		if err == nil && !written {
			err = errPageConflict
		}

		return err
	})
}
