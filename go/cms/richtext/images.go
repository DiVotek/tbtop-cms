package richtext

import (
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop-cms/go/cms/mdtext"
)

// Image is a picture node's media item as the site shows it.
type Image struct {
	Src    string
	Srcset string
	Width  int64
	Height int64
	// Alt is the media item's own alt, used when the node has none.
	Alt string
}

// Images finds the media item of a picture node by its media id; false
// leaves the picture out. A nil Images renders no pictures. An Image with no
// Src shows the URL the node stored when it was inserted.
type Images func(mediaID int64) (Image, bool)

// StoredImages renders every picture from the URL its node stored, for HTML
// read back by data-media-id (the API) rather than shown on the site.
func StoredImages(int64) (Image, bool) { return Image{}, true }

// MediaIDs are the media ids of a stored value's picture nodes
// ({"type":"image","mediaId":12}), each once, in document order: load them
// together, then render with [ToHTMLWith] or [ToMarkdownWith].
func MediaIDs(value any) []int64 {
	root, ok := Root(value)
	if !ok {
		return nil
	}
	var out []int64
	seen := map[int64]bool{}
	nodes := 0
	var walk func(node map[string]any, depth int)
	walk = func(node map[string]any, depth int) {
		if depth >= maxDepth {
			return
		}
		for _, child := range nodeList(node) {
			if nodes >= maxNodes {
				return
			}
			nodes++
			if id, ok := imageMediaID(child); ok && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
			walk(child, depth+1)
		}
	}
	walk(root, 0)

	return out
}

// imageMediaID is a picture node's positive media id (12 or "12").
func imageMediaID(node map[string]any) (int64, bool) {
	if str(node, "type") != "image" {
		return 0, false
	}
	id, ok := intOf(node, "mediaId")
	if !ok {
		id, _ = strconv.ParseInt(strings.TrimSpace(str(node, "mediaId")), 10, 64)
	}

	return id, id > 0
}

// ToHTMLWith is [ToHTML] with pictures: each becomes a figure holding an img
// of its media item (src, srcset, size, the node's alt else the item's),
// lazy-loaded, data-media-id naming the item so the HTML reads back
// ([FromHTML]) into the same node.
func ToHTMLWith(value any, images Images) string {
	root, ok := Root(value)
	if !ok {
		return ""
	}
	r := &htmlRenderer{images: images}

	return r.children(root, 0)
}

// ToMarkdownWith is [ToMarkdownAt] with pictures as ![alt](url), the URL
// made absolute against base.
func ToMarkdownWith(value any, base string, images Images) string {
	root, ok := Root(value)
	if !ok {
		return ""
	}
	m := &markdownRenderer{base: base, images: images}

	return strings.TrimSpace(m.blocks(root, 0))
}

// picture is the node's media item and the alt to show; false without one.
func picture(node map[string]any, images Images) (int64, Image, string, bool) {
	id, ok := imageMediaID(node)
	if !ok || images == nil {
		return 0, Image{}, "", false
	}
	img, ok := images(id)
	if ok && img.Src == "" {
		if src := strings.TrimSpace(str(node, "src")); SafeURL(src) {
			img = Image{Src: src}
		}
	}
	if !ok || img.Src == "" {
		return 0, Image{}, "", false
	}
	alt := strings.TrimSpace(str(node, "alt"))
	if alt == "" {
		alt = img.Alt
	}

	return id, img, alt, true
}

func htmlImage(node map[string]any, images Images) string {
	id, img, alt, ok := picture(node, images)
	if !ok {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<figure><img src="` + Escape(img.Src) + `"`)
	if img.Srcset != "" {
		b.WriteString(` srcset="` + Escape(img.Srcset) + `"`)
	}
	if img.Width > 0 && img.Height > 0 {
		b.WriteString(` width="` + strconv.FormatInt(img.Width, 10) + `" height="` + strconv.FormatInt(img.Height, 10) + `"`)
	}
	b.WriteString(` alt="` + Escape(alt) + `" loading="lazy" decoding="async" data-media-id="` + strconv.FormatInt(id, 10) + `"></figure>`)

	return b.String()
}

func markdownImage(node map[string]any, base string, images Images) string {
	_, img, alt, ok := picture(node, images)
	if !ok {
		return ""
	}
	alt = strings.NewReplacer("[", `\[`, "]", `\]`, "\n", " ").Replace(alt)

	return "![" + alt + "](" + mdtext.URL(mdtext.Absolute(img.Src, base)) + ")"
}
