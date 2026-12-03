package cms

import "github.com/DiVotek/tbtop/packages/go/admin"

// The section abilities a cms admin page asks for when Config.Roles is on, as
// PHP's CmsAbilities. The cms never answers them: the host does, through
// admin.Panel.Abilities (or Can), for example an author who edits pages but
// not the inbox:
//
//	Abilities: admin.Abilities{
//		cms.AbilityPages:       func(user any, _ ...any) bool { return true },
//		cms.AbilitySubmissions: func(user any, _ ...any) bool { return user.(*User).Role == "admin" },
//	}
//
// An ability the panel does not define is denied.
const (
	AbilityPages       = "tbtop-cms.pages"
	AbilityMedia       = "tbtop-cms.media"
	AbilitySubmissions = "tbtop-cms.submissions"
	AbilityRedirects   = "tbtop-cms.redirects"
	AbilitySettings    = "tbtop-cms.settings"
	AbilityDesign      = "tbtop-cms.design"
	AbilityLanguages   = "tbtop-cms.languages"
	AbilityUsers       = "tbtop-cms.users"
	AbilityAudit       = "tbtop-cms.audit"
)

// Abilities are every section ability, for a host that must define them all.
var Abilities = []string{
	AbilityPages, AbilityMedia, AbilitySubmissions, AbilityRedirects, AbilitySettings,
	AbilityDesign, AbilityLanguages, AbilityUsers, AbilityAudit,
}

// section gates page behind ability while Config.Roles is on: the page, its
// endpoints and its nav entry (the admin checks Page.Authorize for all three).
func (c *CMS) section(page *admin.Page, ability string) *admin.Page {
	if !c.cfg.Roles {
		return page
	}
	own := page.Authorize
	page.Authorize = func(ctx *admin.PageCtx) bool {
		return allows(ctx.Ctx, ability) && (own == nil || own(ctx))
	}

	return page
}

// mayEditShared: shared blocks are design, not page content, so making and
// editing one needs the design ability while Config.Roles is on.
func (c *CMS) mayEditShared(ctx *admin.Ctx) bool {
	return !c.cfg.Roles || allows(ctx, AbilityDesign)
}

// allows asks the panel's Abilities or Can; none answers no.
func allows(ctx *admin.Ctx, ability string) bool {
	return ctx != nil && ctx.Can != nil && ctx.Can(ability)
}

// mayReadInbox: the header's inbox, the dashboard's submissions cards and
// charts need the submissions ability while Config.Roles is on.
func (c *CMS) mayReadInbox(ctx *admin.Ctx) bool {
	return !c.cfg.Roles || allows(ctx, AbilitySubmissions)
}
