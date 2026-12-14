package cms

import (
	"context"
	"fmt"
	"regexp"
)

// SystemPage is a page the site cannot work without (cart, checkout,
// search): declared in code, created by cms:system-pages (or cms:install),
// found by its key instead of an id or slug that differs between installs.
// The row is an ordinary page of Type: editors edit its content, name and
// slug (in the admin, the API, MCP or site.Pages; the old path answers a 301
// to the new one, as for any page), but cannot delete it or change its type
// or status. The site and blocks find it by its key, so a new slug needs no
// code change.
//
// The built-in home, error_4xx and error_5xx are always declared; an entry
// of [Config.SystemPages] with one of their keys replaces it (an error page
// stays unindexed and without a URL).
//
//	cms.Config{SystemPages: []cms.SystemPage{{Key: "search", Name: "Search", Layout: "search"}}}
//
// The site reads its URL from cms.systemPages.search, a block's resolve from
// [ResolveContext.SystemPageURL].
type SystemPage struct {
	// Key is the handle, [a-z][a-z0-9_]*, at most 64 characters. Stored on
	// the row: renaming it later orphans the page and creates a new one.
	Key string
	// Name is the name (and title) the page is created with, in the default
	// locale.
	Name string
	// Type is a registered page type that needs no parent; "" is "page".
	// Another refuses the start.
	Type string
	// Subtype is a registered subtype of Type the page is created with, so
	// the subtype's fields are writable on it; "" for none. Another refuses
	// the start. cms:install fills it on an existing row whose subtype is
	// empty and never replaces one an editor chose.
	Subtype string
	// Slug is the slug the page is created with; "" derives it from Name.
	// Editors may change it later: the declared one is never written again.
	Slug string
	// Content are the blocks the page is created with, as a [PageTemplate]
	// gives them; nil starts from the type's template.
	Content []map[string]any
	// Layout is the layout the page renders in, over its type's: a cart's
	// logic lives in its own layout without a page type of its own. Not
	// stored, so it may change at any time.
	Layout string
	// NoIndex creates the page not indexable.
	NoIndex bool
	// NoURL leaves the page out of cms.systemPages: it is not served at a URL.
	NoURL bool
}

// systemPage is a declared system page; errorClass is 4xx or 5xx for an
// error page, which carries a heading and is found by its class.
type systemPage struct {
	SystemPage
	errorClass string
	// host marks an entry of Config.SystemPages: its type is checked at
	// start ([CMS.checkHostSystemPages]).
	host bool
}

var systemPageKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func builtInSystemPages() []systemPage {
	return []systemPage{
		{SystemPage: SystemPage{Key: "home", Name: "Home"}},
		{SystemPage: SystemPage{Key: "error_4xx", Name: "Page not found"}, errorClass: "4xx"},
		{SystemPage: SystemPage{Key: "error_5xx", Name: "Something went wrong"}, errorClass: "5xx"},
	}
}

// addSystemPages declares the built-ins, each replaced in place by a host entry
// with its key, then the host's own pages.
func (c *CMS) addSystemPages(pages []SystemPage) error {
	c.systemPages = builtInSystemPages()
	seen := map[string]bool{}
	for _, p := range pages {
		if !systemPageKey.MatchString(p.Key) {
			return fmt.Errorf("System page key %q must match [a-z][a-z0-9_]*, at most 64 characters", p.Key)
		}
		if seen[p.Key] {
			return fmt.Errorf("System page [%s] is already registered", p.Key)
		}
		seen[p.Key] = true
		if p.Type == "" {
			p.Type = "page"
		}
		if p.Name == "" {
			p.Name = p.Key
		}
		if _, known := c.layouts[p.Layout]; p.Layout != "" && !known {
			return fmt.Errorf("System page [%s] names layout [%s], which is not registered", p.Key, p.Layout)
		}
		if i := c.systemPageIndex(p.Key); i >= 0 {
			if class := c.systemPages[i].errorClass; class != "" {
				p.NoIndex, p.NoURL = true, true
			}
			c.systemPages[i].SystemPage = p
			c.systemPages[i].host = true

			continue
		}
		c.systemPages = append(c.systemPages, systemPage{SystemPage: p, host: true})
	}
	for i, p := range c.systemPages {
		if p.Type == "" {
			c.systemPages[i].Type = "page"
		}
		if p.errorClass != "" {
			c.systemPages[i].NoIndex, c.systemPages[i].NoURL = true, true
		}
	}

	return nil
}

// checkHostSystemPages refuses to start on a host system page whose type is
// not registered or needs a parent: cms:system-pages could never create it.
// A built-in page is only reported by cms:doctor, so a host without the
// "page" type still starts.
func (c *CMS) checkHostSystemPages() error {
	for _, p := range c.systemPages {
		if !p.host {
			continue
		}
		if _, ok := c.pageTypes[p.Type]; !ok {
			return fmt.Errorf("System page [%s] names page type [%s], which is not registered", p.Key, p.Type)
		}
		if _, requiresParent, _ := c.nesting(p.Type); requiresParent {
			return fmt.Errorf("System page [%s] names page type [%s], which needs a parent", p.Key, p.Type)
		}
		if sub, ok := c.pageTypes[p.Subtype]; p.Subtype != "" && (!ok || !sub.isSubtype() || sub.base() != p.Type) {
			return fmt.Errorf("System page [%s] names subtype [%s], which is not a registered subtype of [%s]", p.Key, p.Subtype, p.Type)
		}
	}

	return nil
}

func (c *CMS) systemPageIndex(key string) int {
	for i, p := range c.systemPages {
		if p.Key == key {
			return i
		}
	}

	return -1
}

// systemPageLayout is the layout the declared system page behind the row
// names; "" for none.
func (c *CMS) systemPageLayout(page *PageRow) string {
	if page.SystemKey == nil {
		return ""
	}
	if i := c.systemPageIndex(*page.SystemKey); i >= 0 {
		return c.systemPages[i].Layout
	}

	return ""
}

// SystemPage is the row behind a system page key, published or not; nil before
// cms:system-pages created it.
func (c *CMS) SystemPage(ctx context.Context, key string) (*PageRow, error) {
	return c.store.pageBySystemKey(ctx, key)
}

// SystemPageURL is the URL of the live system page behind key in this locale,
// as in cms.systemPages; false when it is missing, not live or has no URL.
func (rc *ResolveContext) SystemPageURL(key string) (string, bool) {
	c := rc.site
	if i := c.systemPageIndex(key); i < 0 || c.systemPages[i].NoURL {
		return "", false
	}
	page := rc.systemPage(key)
	if page == nil || !page.IsLive(rc.now) {
		return "", false
	}

	return rc.PageURL(page.ID)
}
