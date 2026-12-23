package cms

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

/* The host's own strings (Config.Lang). A host keeps the texts the cms
shows for it in Go maps, one per language, and writes keys where a text
goes: a block's Label(), a field's Label(...), a page type's Category().
A text that equals a key is shown translated as the admin page is
serialized (admin.Panel.Strings), in the request's language, else the
panel's default one; any other text is shown as written. On the site rc.T
looks a key up in the page's language, else the site's default one. Content
(block props, field values, page names) is never translated. */

// Lang is a host dictionary for one language: key → text, with Laravel's
// :name placeholders for rc.T.
//
//	var UK = cms.Lang{"blocks.case_grid.label": "Сітка кейсів", "site.price_from": "від :sum"}
type Lang map[string]string

// checkLang refuses dictionaries whose keys differ (each names the missing
// key and its language), keys the cms uses for its own strings, and a text
// that is itself a key.
func checkLang(langs map[string]Lang) error {
	locales := slices.Sorted(maps.Keys(langs))
	all := map[string]bool{}
	for _, locale := range locales {
		for key := range langs[locale] {
			all[key] = true
		}
	}
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(all)) {
		if lang.Has(nil, lang.Fallback, key) {
			errs = append(errs, fmt.Errorf("Lang key %q is a tbtop-cms string: give it a name of your own, or change its text with a %q line in the lang files", key, lang.Prefix+key))

			continue
		}
		for _, locale := range locales {
			text, ok := langs[locale][key]
			switch {
			case !ok:
				errs = append(errs, fmt.Errorf("Lang key %q is missing from %q", key, locale))
			case all[text]:
				// a text is looked up again where the cms builds on a translated label
				errs = append(errs, fmt.Errorf("Lang %q: the text of %q is itself a key", locale, key))
			}
		}
	}

	return errors.Join(errs...)
}

// panelStrings are the host dictionaries as admin.Panel.Strings, over the
// panel's own.
func (c *CMS) panelStrings(own map[string]map[string]string) map[string]map[string]string {
	if len(c.cfg.Lang) == 0 {
		return own
	}
	out := map[string]map[string]string{}
	for locale, strings := range own {
		out[locale] = maps.Clone(strings)
	}
	for locale, dict := range c.cfg.Lang {
		if out[locale] == nil {
			out[locale] = map[string]string{}
		}
		maps.Copy(out[locale], dict)
	}

	return out
}

// hostText is text in locale when it is a host key, else in fallback, else
// text as written.
func (c *CMS) hostText(text string, locales ...string) string {
	for _, locale := range locales {
		if dict, ok := c.cfg.Lang[locale]; ok {
			if translated, ok := dict[text]; ok {
				return translated
			}
		}
	}

	return text
}

// adminText is a host text in the panel's default UI locale, for what is
// written without a request (the block types file, mail).
func (c *CMS) adminText(text string) string { return c.hostText(text, c.defaultUILocale()) }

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

// T is the host string key in locale, else in the panel's default UI
// locale, else key itself, with :name placeholders filled from pairs. It
// serves what is written outside a request, such as a notification's
// Render in its recipients' locale:
//
//	site.T(locale, lang.NewOrder, "number", order.Number)
func (c *CMS) T(locale, key string, pairs ...string) string {
	return lang.Fill(c.hostText(key, locale, c.defaultUILocale()), pairs...)
}

// T is the host string key in the page's language, else in the site's
// default language, else key itself, with :name placeholders filled from
// pairs (name, value, name, value…):
//
//	rc.T(lang.PriceFrom, "sum", price) // "від 100"
func (rc *ResolveContext) T(key string, pairs ...string) string {
	return lang.Fill(rc.site.hostText(key, rc.Locales.Locale, rc.Locales.Fallback), pairs...)
}
