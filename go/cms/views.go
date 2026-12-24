package cms

import (
	"context"
	"embed"
	"html"
	"html/template"
	"io/fs"
	"strings"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

/* The cms's views: laravel-go html/template files under the tbtop-cms
namespace, embedded in the package. A host overrides one with its own copy
at resources/views/vendor/tbtop-cms/<path>.html (laravel vendor:publish
tbtop-cms <name> writes the copy to start from). Each view's data is a
documented payload type, the contract a copy relies on; a host gives its
copies more data through laravel-go's ViewFuncs.

	notifications.form-submission.mail   FormSubmissionPayload, mail (HTML)
	notifications.form-submission.short  FormSubmissionPayload, Telegram and the bell

Besides laravel-go's helpers, every view (the host's too) gets:

	{{cmsT .ReaderLocale "notifications.mail.fields.page"}}   a cms or host (lang files) string in a locale, :name pairs after the key
	{{cmsBreaks .Value}}                                    text escaped, its new lines as <br /> */

// ViewNamespace is the cms's views namespace: "tbtop-cms::notifications.form-submission.mail".
const ViewNamespace = "tbtop-cms"

//go:embed views
var viewFiles embed.FS

// packageViews are the embedded views, rooted at views/.
func packageViews() fs.FS {
	sub, _ := fs.Sub(viewFiles, "views")

	return sub
}

// viewFuncs are the functions the cms adds to every view.
func (c *CMS) viewFuncs(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"cmsT":      func(locale, key string, pairs ...string) string { return c.viewText(ctx, locale, key, pairs...) },
		"cmsBreaks": breaks,
		// {{cmsAnalytics}} first in the root view's <head>: consent defaults,
		// then the editor's GA4 and Pixel, or GTM.
		"cmsAnalytics": func() template.HTML { return c.analyticsHead(ctx) },
	}
}

// viewText is key in locale: a cms string, else a host one (lang files),
// else key itself, with :name placeholders filled from pairs.
func (c *CMS) viewText(ctx context.Context, locale, key string, pairs ...string) string {
	if lang.Has(ctx, locale, key) {
		return lang.With(ctx, locale, key, pairs...)
	}

	return c.T(ctx, locale, key, pairs...)
}

// breaks is text escaped for HTML with each new line a <br />.
func breaks(text string) template.HTML {
	return template.HTML(strings.ReplaceAll(html.EscapeString(text), "\n", "<br />\n"))
}
