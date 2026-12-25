package cms

import (
	"fmt"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
)

/* The editor's status bar: the state badge and when a scheduled or expired page
changes state, the unsaved marker, the updated time with its author and the
created date, Problem blocks, Revisions, View on site, the preview link and
Save. */

var stateColors = map[string]admin.Color{
	"draft": admin.ColorWarning, "scheduled": admin.ColorGray, "published": admin.ColorSuccess, "expired": admin.ColorGray,
}

func (c *CMS) pageStatusBar(s *admin.S, ctx *admin.PageCtx, target blockTarget, path *string, problems *admin.ActionBuilder, save []admin.Node) (admin.Node, error) {
	// The state is what the site shows now, not what a draft would make it.
	page := target.live
	state := displayState(page, now(ctx))
	label := tr(ctx.Ctx, "pages.status."+state)
	nodes := []admin.Node{s.DisplayValue(label).Badge(admin.Badges{label: {Color: stateColors[state]}})}
	short := func(at *time.Time) string {
		if at == nil {
			return ""
		}

		return at.In(zone(ctx.Ctx.Timezone)).Format("02.01.2006 15:04")
	}
	switch state {
	case "scheduled":
		nodes = append(nodes, muted(s, tr(ctx.Ctx, "pages.status_bar.scheduled_for", "datetime", short(page.PublishedAt))))
	case "expired":
		nodes = append(nodes, muted(s, tr(ctx.Ctx, "pages.status_bar.expired_at", "datetime", short(page.UnpublishAt))))
	}
	if target.draft != nil {
		edited := tr(ctx.Ctx, "pages.drafts.edited")
		nodes = append(nodes, s.DisplayValue(edited).Badge(admin.Badges{edited: {Color: admin.ColorWarning}}),
			muted(s, short(target.draft.UpdatedAt)))
		if at := target.draft.PublishAt; at != nil {
			nodes = append(nodes, muted(s, tr(ctx.Ctx, "pages.drafts.schedule.at", "at", short(at))))
		}
	}
	nodes = append(nodes, s.UnsavedIndicator(), s.Spacer())
	stamps, err := c.pageTimestamps(s, ctx, page)
	if err != nil {
		return nil, err
	}
	nodes = append(nodes, stamps...)
	if problems != nil {
		nodes = append(nodes, problems)
	}
	if c.revisionsOn() {
		revisions, err := c.revisionsAction(s, ctx, page)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, revisions)
	}
	if source := c.sourceAdminAction(s, ctx.Ctx, page); source != nil {
		nodes = append(nodes, source)
	}
	to := "/"
	if path != nil {
		to = "/" + strings.TrimLeft(*path, "/")
	}
	nodes = append(nodes, s.Action("pageEditView").Label(tr(ctx.Ctx, "pages.actions.view_on_site")).Icon("external-link").
		URL(to).OpenURLInNewTab())
	preview, err := c.previewLinkAction(s, ctx, page, target.draft != nil)
	if err != nil {
		return nil, err
	}
	if preview != nil {
		nodes = append(nodes, preview)
	}
	nodes = append(nodes, c.draftActions(s, ctx.Ctx, target, to)...)
	nodes = append(nodes, save...)

	return s.Flex(nodes...).Align("center").Gap(3).Wrap().Card().Class("text-xs"), nil
}

// pageTimestamps: a pencil, the updated time and its author; a calendar and
// the created date when it differs. The creator is the Revisions panel's
// oldest row.
func (c *CMS) pageTimestamps(s *admin.S, ctx *admin.PageCtx, page *PageRow) ([]admin.Node, error) {
	icon := func(name string) admin.Node {
		return s.DisplayValue(name).Icon(admin.IconMap{name: {Icon: name}})
	}
	var updated *time.Time
	if page.UpdatedAt != nil {
		at := page.UpdatedAt.In(zone(ctx.Ctx.Timezone))
		updated = &at
	}
	group := []admin.Node{icon("pencil"), s.DisplayValue(timeValue(updated)).Datetime("d.m.Y H:i")}
	names, err := c.authorNames(ctx, []string{derefString(page.UpdatedBy)})
	if err != nil {
		return nil, err
	}
	if name, ok := names[derefString(page.UpdatedBy)]; ok {
		group = append(group, muted(s, "· "+name))
	}
	out := []admin.Node{s.Flex(group...).Align("center").Gap(1)}
	if page.CreatedAt != nil && (page.UpdatedAt == nil || !page.CreatedAt.Equal(*page.UpdatedAt)) {
		created := page.CreatedAt.In(zone(ctx.Ctx.Timezone))
		out = append(out, s.Flex(icon("calendar-plus"), s.DisplayValue(created).Date("d.m.Y")).Align("center").Gap(1))
	}

	return out, nil
}

func timeValue(at *time.Time) any {
	if at == nil {
		return nil
	}

	return *at
}

// revisionsAction is the Revisions slide-over: the kept snapshots, newest
// first, each with its time, author and kind; every row but the newest
// restores. The count is its badge.
func (c *CMS) revisionsAction(s *admin.S, ctx *admin.PageCtx, page *PageRow) (*admin.ActionBuilder, error) {
	rows, err := c.revisions(ctx, page.ID)
	if err != nil {
		return nil, err
	}
	label := tr(ctx.Ctx, "pages.revisions.title")
	var body admin.Node = s.Stack(muted(s, tr(ctx.Ctx, "pages.revisions.empty")))
	if len(rows) > 0 {
		ids := make([]string, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, derefString(r.UserID))
		}
		authors, err := c.authorNames(ctx, ids)
		if err != nil {
			return nil, err
		}
		items := make([]admin.Node, 0, len(rows))
		current := false
		for _, r := range rows {
			// The page is at its newest snapshot; a discarded draft's never was
			// on it.
			newest := !current && r.Kind != revisionDiscarded
			current = current || newest
			items = append(items, c.revisionRow(s, ctx, page, r, authors, newest))
		}
		body = s.Stack(items...)
	}
	action := s.Action("pageRevisions").Label(label).Icon("history").Modal(label, body).SlideOver()
	if len(rows) > 0 {
		action = action.Badge(len(rows))
	}

	return action, nil
}

func (c *CMS) revisionRow(s *admin.S, ctx *admin.PageCtx, page *PageRow, r RevisionRow, authors map[string]string, newest bool) admin.Node {
	author, ok := authors[derefString(r.UserID)]
	if !ok {
		author = tr(ctx.Ctx, "pages.revisions.author_unknown")
	}
	var at any
	if r.CreatedAt != nil {
		at = r.CreatedAt.In(zone(ctx.Ctx.Timezone))
	}
	meta := s.Flex(
		s.DisplayValue(at).Datetime("d.m.Y H:i"),
		muted(s, author),
		muted(s, tr(ctx.Ctx, "pages.revisions.kinds."+r.Kind)),
	).Gap(4).Wrap()
	var end admin.Node
	if newest {
		current := tr(ctx.Ctx, "pages.revisions.current")
		end = s.DisplayValue(current).Badge(admin.Badges{current: {Color: admin.ColorSuccess}})
	} else {
		id := r.ID
		end = s.Action(fmt.Sprintf("pageRevisionRestore_%d", id)).Label(tr(ctx.Ctx, "tbtop-admin::action.restore")).
			Confirm(tr(ctx.Ctx, "pages.revisions.restore_title"), tr(ctx.Ctx, "pages.revisions.restore_confirm")).
			Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
				found, err := c.restoreRevision(actx, page.ID, id, auth.ID(actx))
				if err != nil {
					return nil, err
				}
				if !found {
					return nil, notFoundError(tr(actx.Ctx, "pages.port.no_page"))
				}

				return admin.NewEffects().Notify(tr(actx.Ctx, "pages.revisions.restored")).
					Redirect(actx.URL("cms.pages.edit", page.ID)), nil
			})
	}

	return s.Flex(s.Stack(meta), s.Spacer(), end).Align("center").Gap(3).Card()
}
