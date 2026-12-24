package cms

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

/* The cms's own data functions of site files, before the host's: the pages
of a type or under a parent with what a card shows, the site's name,
contacts and identity, and a collection's entries. What the owner edits in
the admin reaches the site through them instead of being copied into code. */

// sitePagesLimit caps pages(): a card list, not an export.
const sitePagesLimit = 100

// SitePage is a live page as pages() gives it: enough for a card or a menu.
type SitePage struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	URL         string         `json:"url"`
	Type        string         `json:"type"`
	Subtype     *string        `json:"subtype"`
	ParentID    *int64         `json:"parent_id"`
	Heading     *string        `json:"heading"`
	Summary     *string        `json:"summary"`
	Image       *string        `json:"image" desc:"Its image's URL."`
	PublishedAt *string        `json:"published_at"`
	Fields      map[string]any `json:"fields" desc:"The page type's own fields, resolved as a template's record.fields."`
}

// SiteInfo is site(): who runs the site and how to reach them, as the
// admin's settings and contacts hold it.
type SiteInfo struct {
	Name         string         `json:"name"`
	Logo         string         `json:"logo,omitempty" desc:"The logo's URL."`
	Phones       []string       `json:"phones"`
	Emails       []string       `json:"emails"`
	Socials      []SiteSocial   `json:"socials"`
	Address      *PostalAddress `json:"address,omitempty"`
	OpeningHours []OpeningHours `json:"opening_hours"`
}

// SiteSocial is a social link of site().
type SiteSocial struct {
	Label string `json:"label"`
	Name  string `json:"name,omitempty"`
	Href  string `json:"href"`
}

func (c *CMS) builtinSiteData() []SiteFunc {
	return []SiteFunc{
		SiteData("pages", "Live pages of a type, or the children of a page (parent), in the site's order, with what a card shows.", func(rc *ResolveContext, in struct {
			Type   string `json:"type,omitempty"`
			Parent int64  `json:"parent,omitempty"`
			Limit  int    `json:"limit,omitempty" desc:"At most 100."`
		}) ([]SitePage, error) {
			return c.sitePages(rc, in.Type, in.Parent, in.Limit)
		}),
		SiteData("site", "The site's name, logo, phones, emails, social links, address and opening hours, as set in the admin.", func(rc *ResolveContext, _ struct{}) (SiteInfo, error) {
			return c.siteInfo(rc), nil
		}),
		SiteData("entries", "The entries of one of the site's collections (cms.site.describe lists them), in the editor's order, in the page's language.", func(rc *ResolveContext, in struct {
			Collection string `json:"collection"`
			Limit      int    `json:"limit,omitempty"`
		}) ([]map[string]any, error) {
			if _, ok := c.collections[in.Collection]; !ok {
				keys := make([]string, 0, len(c.collections))
				for k := range c.collections {
					keys = append(keys, k)
				}
				slices.Sort(keys)

				return nil, fmt.Errorf("no collection %q: the site has %s", in.Collection, strings.Join(keys, ", "))
			}
			out := rc.Collection(in.Collection)
			if in.Limit > 0 && len(out) > in.Limit {
				out = out[:in.Limit]
			}

			return out, nil
		}),
	}
}

func (c *CMS) sitePages(rc *ResolveContext, pageType string, parent int64, limit int) ([]SitePage, error) {
	var rows []PageRow
	var err error
	switch {
	case parent > 0:
		var from []string
		if pageType != "" {
			from = []string{pageType}
		}
		rows, err = rc.Children(rc.LivePage(parent), from...)
	case pageType != "":
		rows, err = rc.PagesOf(pageType)
	default:
		return nil, fmt.Errorf("pages: give type, parent or both")
	}
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > sitePagesLimit {
		limit = sitePagesLimit
	}
	out := []SitePage{}
	for i := range rows {
		if len(out) == limit {
			break
		}
		page := &rows[i]
		name := pageName(page, rc.Locales.Locale, rc.Locales.Fallback)
		url, ok := rc.PageURL(page.ID)
		if name == "" || !ok {
			continue
		}
		text := func(column string) *string {
			if s, ok := pageText(page, column, rc.Locales); ok && s != "" {
				return &s
			}

			return nil
		}
		p := SitePage{ID: strconv.FormatInt(page.ID, 10), Name: name, URL: url, Type: page.Type, Subtype: page.Subtype,
			ParentID: page.ParentID, Heading: text("heading"), Summary: text("summary"), Fields: map[string]any{}}
		if page.PublishedAt != nil {
			at := page.PublishedAt.Format("2006-01-02T15:04:05Z07:00")
			p.PublishedAt = &at
		}
		if page.Image != nil {
			if u, ok := rc.MediaURL(*page.Image); ok {
				p.Image = &u
			}
		}
		if types := c.typesOf(page); len(types) > 0 {
			p.Fields = orEmptyMap(c.pageFields(rc.forPage(page), types, page))
		}
		out = append(out, p)
	}

	return out, nil
}

func (c *CMS) siteInfo(rc *ResolveContext) SiteInfo {
	identity := rc.Identity()
	contacts := c.siteContacts(rc)
	out := SiteInfo{Name: identity.Name, Logo: identity.Logo, Phones: orEmpty(contacts.phones), Emails: orEmpty(contacts.emails),
		Socials: []SiteSocial{}, Address: identity.Address, OpeningHours: orEmpty(identity.OpeningHours)}
	if out.Logo == "" {
		if u, ok := rc.MediaURL(rc.Setting("site.logo")); ok {
			out.Logo = u
		}
	}
	for _, s := range contacts.socials {
		out.Socials = append(out.Socials, SiteSocial{Label: s.label, Name: s.name, Href: s.href})
	}

	return out
}
