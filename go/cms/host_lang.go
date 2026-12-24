package cms

import (
	"context"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

/* The host's own strings live in the application's lang/{locale}.json
(laravel.Options.Translations), beside its "tbtop-cms::…" lines. A block's
Label(), a field's Label(...), a page type's Category() or a settings
group's title is shown through those files in the admin's language: write
the English text ("Questions") or a key of your own ("blocks.faq.label")
and give its words per language. On the site rc.T reads the same files in
the page's language. Content (block props, field values, page names) is
never translated. */

// hostLabel is text through the application's translations in locale, or
// text as written when no file has it (or ctx has no application).
func hostLabel(ctx context.Context, locale, text string) string {
	if line, ok := lang.Translated(ctx, locale, text); ok {
		return line
	}

	return text
}

// adminText is a host text in the panel's default UI locale, for what is
// written without a request (the block types file).
func (c *CMS) adminText(ctx context.Context, text string) string {
	return hostLabel(ctx, c.defaultUILocale(), text)
}

// defaultUILocale is the panel's Locale, else its first UI locale.
func (c *CMS) defaultUILocale() string {
	if c.uiLocale != "" {
		return c.uiLocale
	}
	if len(c.uiLocales) > 0 {
		return c.uiLocales[0]
	}

	return lang.Fallback
}

// T is the host string key in locale through the application's lang
// files (a language without it reads APP_FALLBACK_LOCALE's), else key
// itself, with :name placeholders filled from pairs. It serves what is
// written outside an admin page, such as a notification's mail in its
// recipient's locale:
//
//	site.T(ctx, locale, "orders.new", "number", order.Number)
func (c *CMS) T(ctx context.Context, locale, key string, pairs ...string) string {
	return lang.Fill(hostLabel(ctx, locale, key), pairs...)
}

// T is the host string key in the page's language through the
// application's lang files (lang/uk.json), else key itself, with :name
// placeholders filled from pairs (name, value, name, value…):
//
//	rc.T("site.price_from", "sum", price) // "від 100"
func (rc *ResolveContext) T(key string, pairs ...string) string {
	return lang.Fill(hostLabel(rc.Context, rc.Locales.Locale, key), pairs...)
}
