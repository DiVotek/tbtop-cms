package cms

import (
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop-cms/go/cms/richtext"
	"github.com/DiVotek/tbtop/packages/go/admin"
)

// MediaDetails is one media item as SEO reads it: og:image and its alt,
// type, width and height.
type MediaDetails struct {
	URL    string  `json:"url"`
	Alt    *string `json:"alt"`
	Mime   string  `json:"mime"`
	Width  *int64  `json:"width"`
	Height *int64  `json:"height"`
}

// MediaImage is one media item as an <img>: the original as src, a srcset of
// its proportional variants plus the original's own width (nil when there is
// none to offer), and every variant by its profile's name, a crop (a
// tbtop/admin FitCover profile, which the srcset leaves out) too:
//
//	<img src={image.variants.card?.url ?? image.src}>
type MediaImage struct {
	Src      string                  `json:"src"`
	Srcset   *string                 `json:"srcset"`
	Width    *int64                  `json:"width"`
	Height   *int64                  `json:"height"`
	Alt      *string                 `json:"alt"`
	Variants map[string]MediaVariant `json:"variants"`
}

// MediaVariant is one resized copy of a media item, as its profile made it.
type MediaVariant struct {
	URL    string `json:"url"`
	Width  int64  `json:"width"`
	Height int64  `json:"height"`
}

// FileURL is the URL of a file on disk; false for a disk the site has no base for.
// A linked item's path (admin.LinkMedia) is already its URL, taken only when
// it is http(s): a page must not emit a javascript: or data: address.
func (c *CMS) FileURL(disk, path string) (string, bool) {
	if disk == admin.MediaLinkDisk {
		return path, strings.HasPrefix(path, "https://") || strings.HasPrefix(path, "http://")
	}
	base, ok := c.cfg.MediaDisks[disk]
	if !ok {
		slog.Warn("cms.media_disk_unknown", "disk", disk)

		return "", false
	}

	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/"), true
}

// mediaURL is the row's URL; false for a row with no path (it would be a
// bare directory URL).
func (c *CMS) mediaURL(row *MediaRow) (string, bool) {
	if row == nil || strings.TrimSpace(row.Path) == "" {
		return "", false
	}

	return c.FileURL(row.Disk, row.Path)
}

func (c *CMS) mediaDetails(row *MediaRow) (MediaDetails, bool) {
	url, ok := c.mediaURL(row)
	if !ok {
		return MediaDetails{}, false
	}
	mime := ""
	if row.Mime != nil {
		mime = *row.Mime
	}

	return MediaDetails{URL: url, Alt: row.Alt, Mime: mime, Width: row.Width, Height: row.Height}, true
}

func (c *CMS) mediaImage(row *MediaRow) (MediaImage, bool) {
	src, ok := c.mediaURL(row)
	if !ok {
		return MediaImage{}, false
	}

	return MediaImage{Src: src, Srcset: c.srcset(row, src), Width: row.Width, Height: row.Height, Alt: row.Alt, Variants: c.variants(row)}, true
}

// variants are the row's stored copies by profile name; one without a path
// or a size, or on a disk the site has no URL for, is left out.
func (c *CMS) variants(row *MediaRow) map[string]MediaVariant {
	out := map[string]MediaVariant{}
	sizes := asMap(decodeJSON(row.RawSizes))
	for _, name := range sortedKeys(sizes) {
		variant := asMap(sizes[name])
		path := strings.TrimSpace(asString(variant["path"]))
		w, okW := intValue(variant["width"])
		h, okH := intValue(variant["height"])
		if path == "" || !okW || !okH {
			continue
		}
		if url, ok := c.FileURL(row.Disk, path); ok {
			out[name] = MediaVariant{URL: url, Width: w, Height: h}
		}
	}

	return out
}

// srcset lists the variants that are the same picture, only smaller, by
// width, then the original. tbtop/admin resizes "fit inside" and rounds each
// side, so the ratio may drift by half a pixel a side; a crop to another
// ratio is left out.
func (c *CMS) srcset(row *MediaRow, src string) *string {
	if row.Width == nil || row.Height == nil || *row.Width < 1 || *row.Height < 1 {
		return nil
	}
	width, height := *row.Width, *row.Height
	type candidate struct {
		w   int64
		url string
	}
	var candidates []candidate
	sizes := asMap(decodeJSON(row.RawSizes))
	for _, key := range sortedKeys(sizes) {
		variant := asMap(sizes[key])
		path := strings.TrimSpace(asString(variant["path"]))
		w, okW := intValue(variant["width"])
		h, okH := intValue(variant["height"])
		if path == "" || !okW || !okH {
			continue
		}
		drift := h*width - w*height
		if drift < 0 {
			drift = -drift
		}
		if w < 1 || w >= width || drift > max(width, height) {
			continue
		}
		if slices.ContainsFunc(candidates, func(c candidate) bool { return c.w == w }) {
			continue
		}
		if url, ok := c.FileURL(row.Disk, asString(variant["path"])); ok {
			candidates = append(candidates, candidate{w, url})
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	slices.SortStableFunc(candidates, func(a, b candidate) int { return int(a.w - b.w) })
	candidates = append(candidates, candidate{width, src})
	parts := make([]string, len(candidates))
	for i, cand := range candidates {
		parts[i] = cand.url + " " + strconv.FormatInt(cand.w, 10) + "w"
	}
	out := strings.Join(parts, ", ")

	return &out
}

// absoluteMediaURL is an absolute URL for what reads it away from the page
// (og:image, JSON-LD, the sitemap); an already absolute one is kept.
func (c *CMS) absoluteMediaURL(url string) string {
	if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
		return url
	}

	return c.absolute("/" + strings.TrimLeft(url, "/"))
}

// mediaItem is the media row of a stored reference (12 or "12"), read once per request.
func (rc *ResolveContext) mediaItem(value any) *MediaRow {
	id, ok := positiveID(value)
	if !ok {
		return nil
	}
	row, _, err := rc.Load(mediaSource, id)
	if err != nil {
		report(rc, err, "reading a media item", "cms.media.id", id)
	}

	return row
}

// MediaURL is the media URL of a stored reference (12 or "12"); false for a
// missing or pathless item.
func (rc *ResolveContext) MediaURL(value any) (string, bool) {
	return rc.site.mediaURL(rc.mediaItem(value))
}

// MediaImage is the media as an <img>: src, a srcset of its proportional
// variants, the size and the alt text.
func (rc *ResolveContext) MediaImage(value any) (MediaImage, bool) {
	row := rc.mediaItem(value)
	if row == nil {
		return MediaImage{}, false
	}

	return rc.site.mediaImage(row)
}

// MediaDetails is the media's URL, alt text, mime type and size.
func (rc *ResolveContext) MediaDetails(value any) (MediaDetails, bool) {
	row := rc.mediaItem(value)
	if row == nil {
		return MediaDetails{}, false
	}

	return rc.site.mediaDetails(row)
}

// richtextImages are the media items of value's pictures, read in one wave
// with the request's other loads (blocks resolving side by side share it).
// Off the resolving goroutine they are read in one query of their own.
func (rc *ResolveContext) richtextImages(value any) richtext.Images {
	ids := richtext.MediaIDs(value)
	if len(ids) == 0 {
		return nil
	}
	rows, err := rc.LoadMany(mediaSource, ids)
	if errors.Is(err, ErrLoadOutsideResolve) {
		var list []MediaRow
		list, err = store{}.media(rc, ids)
		rows = byID(list, func(r *MediaRow) int64 { return r.ID })
	}
	if err != nil {
		report(rc, err, "reading richtext images")
	}

	return rc.site.richtextImage(rows)
}

// richtextImage is a picture's media item as the site shows it: an image
// with a URL, else left out.
func (c *CMS) richtextImage(rows map[int64]*MediaRow) richtext.Images {
	return func(id int64) (richtext.Image, bool) {
		row := rows[id]
		if row == nil || row.Mime == nil || !strings.HasPrefix(*row.Mime, "image/") {
			return richtext.Image{}, false
		}
		img, ok := c.mediaImage(row)
		if !ok {
			return richtext.Image{}, false
		}
		out := richtext.Image{Src: img.Src}
		if img.Srcset != nil {
			out.Srcset = *img.Srcset
		}
		if img.Width != nil && img.Height != nil {
			out.Width, out.Height = *img.Width, *img.Height
		}
		if img.Alt != nil {
			out.Alt = *img.Alt
		}

		return out, true
	}
}

// RichtextHTML is a stored richtext value as HTML with its pictures (one
// batched media read), as the cms renders a page body.
func (rc *ResolveContext) RichtextHTML(value any) string {
	return richtext.ToHTMLWith(value, rc.richtextImages(value))
}
