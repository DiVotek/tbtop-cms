package cms

import (
	"context"
	"reflect"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// The section abilities a cms admin page asks for when Config.Roles is on. The
// cms never answers them: the host does, through admin.Panel.Abilities (or
// Can), for example an author who edits pages but not the inbox:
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

// userByID is Config.UserByID, else the lookup given to MCP; nil without both.
func (c *CMS) userByID() func(ctx context.Context, id string) any {
	if c.cfg.UserByID != nil {
		return c.cfg.UserByID
	}

	return c.mcpUser
}

// sectionAccess answers whether the admin with an id holds ability, outside
// their own request: the panel's Can or Abilities on the host's user, as a
// page asks them. It answers yes to all with Config.Roles off, for "" and
// when the cms cannot load a host user. Each admin is asked about once.
func (c *CMS) sectionAccess(ctx context.Context, ability string) func(id string) bool {
	load := c.userByID()
	if !c.cfg.Roles || ability == "" || load == nil || c.panel == nil {
		return func(string) bool { return true }
	}
	known := map[string]bool{}

	return func(id string) bool {
		held, asked := known[id]
		if !asked {
			held = c.userHolds(load(ctx, id), ability)
			known[id] = held
		}

		return held
	}
}

// userHolds asks the panel about user; no user and an undefined ability are no.
func (c *CMS) userHolds(user any, ability string) bool {
	if v := reflect.ValueOf(user); !v.IsValid() || v.Kind() == reflect.Pointer && v.IsNil() {
		return false
	}
	if c.panel.Can != nil {
		return c.panel.Can(user, ability)
	}
	check := c.panel.Abilities[ability]

	return check != nil && check(user)
}
