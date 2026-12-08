package cms

import (
	"log/slog"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* The admin header: the notifications bell, the inbox with
its unread count, a link to the live site named after it, and the profile
menu without its language section (the language is a profile preference).
ExtendPanel sets it when the panel has no header of its own. The sidebar is the
menu alone under a top bar, which has the brand already. */

// chrome is the cms header and sidebar over the panel's own chrome, if any.
func (c *CMS) chrome(own *admin.Chrome, navigation admin.Navigation) *admin.Chrome {
	out := &admin.Chrome{}
	if own != nil {
		*out = *own
	}
	if navigation == admin.NavTopbarSidebar && out.Sidebar == nil && out.SidebarItems == nil {
		out.SidebarItems = func(s *admin.S, _ []admin.Node) []admin.Node { return []admin.Node{s.NavMenu()} }
	}
	if out.Header != nil || out.HeaderItems != nil {
		return out
	}
	out.HeaderItems = func(s *admin.S, _ []admin.Node) []admin.Node {
		ctx := s.Ctx()

		if !c.mayReadInbox(ctx) {
			return []admin.Node{s.Notifications(), c.viewSiteAction(s, ctx), s.UserMenuWithoutLocales()}
		}

		return []admin.Node{s.Notifications(), c.inboxAction(s, ctx), c.viewSiteAction(s, ctx), s.UserMenuWithoutLocales()}
	}

	return out
}

// inboxAction links to the form submissions, badged with the unread ones.
func (c *CMS) inboxAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	action := s.Action("inbox").Label(tr(ctx, "chrome.inbox.label")).Icon("inbox").
		Tooltip(tr(ctx, "chrome.inbox.tooltip")).Size(admin.SizeSm).URL(c.cfg.AdminPath + "/cms/submissions")
	unread, err := db.Table(tableSubmissions).WhereEq("lead_status", string(LeadNew)).Count(ctx)
	if err != nil {
		slog.WarnContext(ctx, "cms.inbox_count_failed", "error", err)
	}
	if unread > 0 {
		action = action.Badge(unread, admin.ColorDanger)
	}

	return action
}

// viewSiteAction opens the site in a new tab, labelled with the site's name.
func (c *CMS) viewSiteAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	label := tr(ctx, "chrome.view_site.label")
	if settings, err := c.store.settingsMap(ctx); err == nil {
		if name := strings.TrimSpace(asString(settings["site.name"])); name != "" {
			label = name
		}
	}

	return s.Action("view-site").Label(label).Icon("external-link").Tooltip(tr(ctx, "chrome.view_site.tooltip")).
		Size(admin.SizeSm).URL("/").OpenURLInNewTab()
}
