package cms

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/schema"
	"go.laravel.com/web"
)

/* The media library in the cms admin: tbtop/admin's media API and library
page, turned on for the cms as PHP's MediaLibraryPage and AuthorizeMediaApi
do. The page sits under Content; the media field of the page editor, layouts
and settings picks files through the same API. */

// mediaLibraryPath is tbtop/admin's library page path.
const mediaLibraryPath = "media-library"

// pickerAbilities each open the media API's read and add calls: the sections
// with a media field, so a page editor can still pick and upload a file.
var pickerAbilities = []string{AbilityMedia, AbilityPages, AbilitySettings, AbilityDesign}

// addMediaLibrary turns on Panel.Media (the host's own settings win) and adds
// the library page unless the host lists one.
func (c *CMS) addMediaLibrary(p *admin.Panel) {
	c.panel = p
	if p.Media == nil {
		p.Media = &admin.Media{}
	}
	if !slices.ContainsFunc(p.Pages, func(page *admin.Page) bool { return strings.Trim(page.Path, "/") == mediaLibraryPath }) {
		page := admin.MediaLibraryPage()
		page.TitleFn = trFn("nav.items.media_library")
		page.Nav = &admin.NavEntry{Label: "Media library", LabelFn: navFn("nav.items.media_library"), Group: "Content", Icon: "image", Order: 30}
		p.Pages = append(p.Pages, c.section(page, AbilityMedia))
	}
	if c.cfg.Roles {
		p.Middleware = append(p.Middleware, mediaGate{prefix: c.cfg.AdminPath + "/api/media", panel: p})
	}
}

// mediaGate is PHP AuthorizeMediaApi, with Config.Roles on: reading and
// adding files and folders needs any picker ability, changing or deleting
// one needs tbtop-cms.media. A guest is left to the panel's own 401.
type mediaGate struct {
	prefix string
	panel  *admin.Panel
}

func (g mediaGate) Handle(r *web.Request, next web.Next) *web.Response {
	path := strings.TrimRight(r.URL.Path, "/")
	if path != g.prefix && !strings.HasPrefix(path, g.prefix+"/") {
		return next(r)
	}
	user := g.panel.User(r)
	if user == nil {
		return next(r)
	}
	needed := []string{AbilityMedia}
	if isMediaPick(r.Method, strings.TrimPrefix(path, g.prefix)) {
		needed = pickerAbilities
	}
	if !slices.ContainsFunc(needed, func(ability string) bool { return g.can(user, ability) }) {
		return web.JSON(map[string]any{"message": "This action is unauthorized."}).WithStatus(http.StatusForbidden)
	}

	return next(r)
}

// isMediaPick: a read, an upload, a URL import or a new folder.
func isMediaPick(method, rest string) bool {
	if method == http.MethodGet || method == http.MethodHead {
		return true
	}

	return method == http.MethodPost && (rest == "/upload" || rest == "/import-url" || rest == "/folders")
}

// can is the panel's answer for user, as admin's page context asks it.
func (g mediaGate) can(user any, ability string) bool {
	if g.panel.Can != nil {
		return g.panel.Can(user, ability)
	}
	check := g.panel.Abilities[ability]

	return check != nil && check(user)
}

// createMediaTables is tbtop/admin's MediaMigration unless its tables are
// there already (the host listed it, or a PHP app made them).
func createMediaTables(ctx context.Context) error {
	if exists, err := schema.HasTable(ctx, tableMedia); err != nil || exists {
		return err
	}

	return admin.MediaMigration.Run(ctx)
}
