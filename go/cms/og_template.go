package cms

import (
	"bytes"
	"encoding/base64"
	"html/template"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
	"time"

	"go.laravel.com/storage"
	"golang.org/x/image/draw"
)

// ogMaxPixels keeps a decompression bomb out of an OG image: a larger
// picture is left out.
const ogMaxPixels = 50_000_000

// ogDraw is one render of a template: its image func reads media through rc.
type ogDraw struct {
	c  *CMS
	rc *ResolveContext
}

// ogTemplateFuncs are a template's functions; d is nil when the cms only
// parses the template at start.
func ogTemplateFuncs(d *ogDraw) template.FuncMap {
	return template.FuncMap{
		"wrap": func(text string, size, width float64, max int, spec ...string) []string {
			return d.c.og.wrap(text, size, width, max, spec...)
		},
		"image": func(ref any, w, h int) template.URL { return d.image(ref, w, h) },
		"date": func(t *time.Time, layout string) string {
			if t == nil {
				return ""
			}

			return t.Format(layout)
		},
		"add":   func(a, b int) int { return a + b },
		"sub":   func(a, b int) int { return a - b },
		"mul":   func(a, b int) int { return a * b },
		"upper": strings.ToUpper,
	}
}

// renderOG draws the page's image as PNG bytes.
func (c *CMS) renderOG(rc *ResolveContext, p ogPage) ([]byte, error) {
	d := &ogDraw{c: c, rc: rc}
	tpl, err := p.tpl.tpl.Clone()
	if err != nil {
		return nil, err
	}
	var svg bytes.Buffer
	if err := tpl.Funcs(ogTemplateFuncs(d)).Execute(&svg, p.data); err != nil {
		return nil, err
	}

	return c.og.render(rc, svg.Bytes())
}

// image is the media at ref as a data: URL, scaled down to cover w×h; ""
// for none, a missing file or a picture it cannot read. An SVG goes in as it
// is.
func (d *ogDraw) image(ref any, w, h int) template.URL {
	row := d.rc.mediaItem(ref)
	if row == nil || w < 1 || h < 1 {
		return ""
	}
	if row.Mime != nil && strings.HasPrefix(*row.Mime, "image/svg") {
		data, err := storage.Use(row.Disk).Get(d.rc, row.Path)
		if err != nil {
			return ""
		}

		return template.URL("data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(data))
	}
	path := ogSourceFile(row, w, h)
	data, err := storage.Use(row.Disk).Get(d.rc, path)
	if err != nil {
		report(d.rc, err, "reading a picture for an OG image", "cms.media.id", row.ID)

		return ""
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width*cfg.Height > ogMaxPixels {
		return ""
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	scale := math.Max(float64(w)/float64(cfg.Width), float64(h)/float64(cfg.Height))
	if scale < 1 {
		b := img.Bounds()
		dst := image.NewRGBA(image.Rect(0, 0, int(math.Ceil(float64(b.Dx())*scale)), int(math.Ceil(float64(b.Dy())*scale))))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		img = dst
	}
	var out bytes.Buffer
	mime := "image/png"
	if format == "jpeg" {
		mime = "image/jpeg"
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 88})
	} else {
		err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, img)
	}
	if err != nil {
		return ""
	}

	return template.URL("data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(out.Bytes()))
}

// ogSourceFile is the smallest stored copy of the media that still covers
// w×h, else the original.
func ogSourceFile(row *MediaRow, w, h int) string {
	best, bestArea := row.Path, int64(math.MaxInt64)
	if row.Width != nil && row.Height != nil {
		bestArea = *row.Width * *row.Height
	}
	sizes := asMap(decodeJSON(row.RawSizes))
	for _, name := range sortedKeys(sizes) {
		v := asMap(sizes[name])
		path := strings.TrimSpace(asString(v["path"]))
		vw, okW := intValue(v["width"])
		vh, okH := intValue(v["height"])
		if path == "" || !okW || !okH || vw < int64(w) || vh < int64(h) {
			continue
		}
		// A crop to another ratio would cut what the template frames.
		if row.Width != nil && row.Height != nil && *row.Width > 0 && *row.Height > 0 {
			drift := vh**row.Width - vw**row.Height
			if drift < 0 {
				drift = -drift
			}
			if drift > *row.Width+*row.Height {
				continue
			}
		}
		if vw*vh < bestArea {
			best, bestArea = path, vw*vh
		}
	}

	return best
}

// DefaultOGTemplate is the built-in OG image: the title on the site's colour
// with its name and logo, or over the page's cover when it has one.
func DefaultOGTemplate() OGTemplate { return OGTemplate{SVG: defaultOGSVG} }

const defaultOGSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="630" viewBox="0 0 1200 630">
{{- $cover := image .Image 1200 630}}
{{- if $cover}}
<defs><linearGradient id="shade" x1="0" y1="0" x2="0" y2="1"><stop offset="0.3" stop-color="#000" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity="0.82"/></linearGradient></defs>
<image width="1200" height="630" href="{{$cover}}" preserveAspectRatio="xMidYMid slice"/>
<rect width="1200" height="630" fill="url(#shade)"/>
<rect x="80" y="72" width="64" height="8" rx="4" fill="{{.Site.Color}}"/>
{{- $lines := wrap .Title 60 1040 3 "700"}}
{{- $top := sub 560 (mul (len $lines) 72)}}
{{- range $i, $line := $lines}}
<text x="80" y="{{add $top (mul (add $i 1) 72)}}" font-family="Inter" font-weight="700" font-size="60" fill="#ffffff">{{$line}}</text>
{{- end}}
{{- if .Site.Name}}
<text x="1120" y="104" font-family="Inter" font-weight="700" font-size="28" fill="#ffffff" text-anchor="end">{{.Site.Name}}</text>
{{- end}}
{{- else}}
<rect width="1200" height="630" fill="#ffffff"/>
<rect width="1200" height="630" fill="{{.Site.Color}}" fill-opacity="0.08"/>
<rect width="16" height="630" fill="{{.Site.Color}}"/>
{{- with image .Site.Logo 160 56}}
<image x="80" y="64" width="160" height="56" href="{{.}}" preserveAspectRatio="xMinYMid meet"/>
{{- else}}{{with .Site.Name}}
<text x="80" y="104" font-family="Inter" font-weight="700" font-size="30" fill="#0f172a">{{.}}</text>
{{- end}}{{end}}
{{- range $i, $line := wrap .Title 68 1040 3 "700"}}
<text x="80" y="{{add 256 (mul $i 84)}}" font-family="Inter" font-weight="700" font-size="68" fill="#0f172a">{{$line}}</text>
{{- end}}
{{- with .Host}}
<text x="80" y="558" font-family="Inter" font-size="28" fill="#475569">{{.}}</text>
{{- end}}
{{- end}}
</svg>`
