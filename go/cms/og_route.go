package cms

import (
	"context"
	"fmt"
	"path"
	"strconv"
	"strings"

	"go.laravel.com/storage"
	"go.laravel.com/urls"
	"go.laravel.com/web"
)

// ogDir is where generated OG images are kept on the media disk, a folder per
// page.
const ogDir = "tbtop-cms/og"

// ogImageRoute answers /_cms/og/{locale}/{page}/{hash}.png: the stored PNG,
// else the page's image as it is now, rendered once and stored. A live page
// only, unless the URL is signed (a preview, with draft=1 of the page's draft); 404 while generation is off.
func (c *CMS) ogImageRoute(r *web.Request) *web.Response {
	hash, ok := strings.CutSuffix(r.PathValue("file"), ".png")
	pageID, err := strconv.ParseInt(r.PathValue("page"), 10, 64)
	if !ok || err != nil || pageID < 1 || !isOGHash(hash) {
		return web.Abort(404)
	}
	png, current, err := c.ogImageFile(r, r.PathValue("locale"), pageID, hash)
	if err != nil {
		return web.Fail(err)
	}
	if png == nil {
		return web.Abort(404)
	}
	res := web.Text(string(png)).WithHeader("Content-Type", "image/png").WithHeader("X-Content-Type-Options", "nosniff")
	if current {
		return res.WithHeader("Cache-Control", "public, max-age=31536000, immutable")
	}

	// An old URL gets today's image, for a while.
	return res.WithHeader("Cache-Control", "public, max-age=3600")
}

func isOGHash(s string) bool {
	if len(s) != 20 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}

	return true
}

// ogImageFile is the PNG for hash, and whether hash is the page's current
// one; nil when there is no such image to show.
func (c *CMS) ogImageFile(r *web.Request, locale string, pageID int64, hash string) ([]byte, bool, error) {
	disk, dir := storage.Use(c.mediaDisk()), ogPageDir(pageID)
	file := func(h string) string { return fmt.Sprintf("%s/%s-%s.png", dir, locale, h) }
	settings, err := c.frontendSettings(r)
	if err != nil || !ogGenerates(settings) {
		return nil, false, err
	}
	rc, page, languages, err := c.ogPageContext(r, locale, pageID)
	if err != nil || page == nil {
		return nil, false, err
	}
	if png, err := disk.Get(r, file(hash)); err == nil {
		return png, true, nil
	}
	p, err := c.ogPageOf(rc, page, settings, c.ogTextOf(rc, page, settings, languages), nil)
	if err != nil {
		return nil, false, err
	}
	current := p.hash == hash
	if png, err := disk.Get(r, file(p.hash)); err == nil {
		return png, current, nil
	}
	png, err := c.renderOG(rc, p)
	if err != nil {
		return nil, false, err
	}
	if rc.draft || !page.IsLive(rc.now) {
		// A preview's: the next edit makes another.
		return png, current, nil
	}
	if err := disk.Put(r, file(p.hash), png); err != nil {
		report(r, err, "storing an OG image", "cms.page.id", page.ID)

		return png, current, nil
	}
	if err := dropOldOG(r, disk, pageID, locale, file(p.hash)); err != nil {
		report(r, err, "deleting old OG images", "cms.page.id", page.ID)
	}

	return png, current, nil
}

func ogPageDir(pageID int64) string { return ogDir + "/" + strconv.FormatInt(pageID, 10) }

// dropOldOG deletes the page's images in locale but keep, an old URL gets
// today's image, and what is left from before each page had a folder
// ("11-en-{hash}.png" in ogDir, never deleted then).
func dropOldOG(ctx context.Context, disk *storage.Disk, pageID int64, locale, keep string) error {
	var old []string
	for _, in := range []struct{ dir, prefix string }{
		{ogPageDir(pageID), locale + "-"}, {ogDir, strconv.FormatInt(pageID, 10) + "-" + locale + "-"},
	} {
		for file, err := range disk.Files(ctx, in.dir) {
			if err != nil {
				return err
			}
			hash, ok := strings.CutPrefix(strings.TrimSuffix(path.Base(file), ".png"), in.prefix)
			if ok && isOGHash(hash) && file != keep {
				old = append(old, file)
			}
		}
	}
	for _, file := range old {
		if err := disk.Delete(ctx, file); err != nil {
			return err
		}
	}

	return nil
}

// ogPageContext is the page and a resolve context in locale, as the site
// shows it; a nil page for an unknown locale, a page not found or one the
// visitor may not see.
func (c *CMS) ogPageContext(r *web.Request, locale string, pageID int64) (*ResolveContext, *PageRow, []LanguageRow, error) {
	languages, err := c.store.languages(r)
	if err != nil || !containsLocale(languages, locale) {
		return nil, nil, nil, err
	}
	rc := c.newResolveContext(r, Locales{Locale: locale, Fallback: defaultLocale(languages), All: localeList(languages)}, now(r))
	page, found, err := rc.Load(pageSource, pageID)
	if err != nil || !found || page == nil {
		return nil, nil, nil, err
	}
	asksDraft := r.URL.Query().Get(draftParam) == "1"
	if (asksDraft || !page.IsLive(rc.now)) && urls.Verify(r, r.URL) != nil {
		return nil, nil, nil, nil
	}
	if asksDraft {
		draft, err := c.draftOf(r, page.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		if page, err = draft.over(page); err != nil {
			return nil, nil, nil, err
		}
		rc.draft = true
	}
	source, ok, err := c.pageSource(rc, page)
	if err != nil || !ok {
		return nil, nil, nil, err
	}
	rc.source = source

	return rc, page, languages, nil
}

// mediaDisk is the disk the admin's media library writes to.
func (c *CMS) mediaDisk() string {
	if c.panel != nil && c.panel.Media != nil && c.panel.Media.Disk != "" {
		return c.panel.Media.Disk
	}

	return "public"
}
