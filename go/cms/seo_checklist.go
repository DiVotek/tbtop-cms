package cms

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* The SEO checklist: plain facts per locale, no score. Presence reads the
page's own title and description, the keyword checks read what a crawler gets
(the rendered title and description), and the duplicate checks compare the
rendered values with every other page's. */

// seoRequired are the checks whose failure changes how the page shows in a
// result list.
var seoRequired = []string{"title", "description", "indexable", "canonical", "duplicate_title", "duplicate_description"}

type seoCheck struct {
	key, status, detail string
}

// seoChecklistNode is the cms:seoChecklist node of every editor locale.
func (c *CMS) seoChecklistNode(ctx *admin.Ctx, page *PageRow, locales []string, languages []LanguageRow) (admin.Node, error) {
	byLocale := map[string]any{}
	for _, locale := range locales {
		checks, err := c.seoChecklist(ctx, page, locale, languages)
		if err != nil {
			return nil, err
		}
		list := make([]any, len(checks))
		for i, ch := range checks {
			list[i] = map[string]any{
				"key": ch.key, "status": ch.status, "detail": ch.detail,
				"label":      tr(ctx, "pages.seo_checklist.labels."+ch.key),
				"required":   slices.Contains(seoRequired, ch.key),
				"statusWord": tr(ctx, "pages.seo_checklist.status."+ch.status),
			}
		}
		byLocale[locale] = list
	}

	return admin.NewNode("cms:seoChecklist", map[string]any{
		"byLocale": byLocale, "defaultLocale": ctx.DefaultContentLocale,
		"labels": map[string]any{
			"required": tr(ctx, "pages.seo_checklist.groups.required"),
			"optional": tr(ctx, "pages.seo_checklist.groups.optional"),
		},
	}), nil
}

func (c *CMS) seoChecklist(ctx *admin.Ctx, page *PageRow, locale string, languages []LanguageRow) ([]seoCheck, error) {
	checks, seo, err := c.seoOwnChecks(ctx, page, locale, languages)
	if err != nil {
		return nil, err
	}
	t := func(key string, pairs ...string) string { return tr(ctx, "pages.seo_checklist."+key, pairs...) }
	duplicates, err := c.duplicateChecks(ctx, page, locale, languages, asString(seo["title"]), asString(seo["description"]), t)
	if err != nil {
		return nil, err
	}

	return append(checks, duplicates...), nil
}

// PageCheck is one item of a page's SEO checklist, as its editor shows it.
type PageCheck struct {
	Key, Status, Label, Detail string
	// Required: its failure changes how the page shows in a result list.
	Required bool
}

// PageChecks are the SEO checklists of the pages ids in the default content
// locale, by page id, for a host's list of pages (an ecom product's variant
// pages): the editor's checks without the duplicate ones, which read every
// other page. A page not found is left out.
func (c *CMS) PageChecks(ctx *admin.Ctx, ids []int64) (map[int64][]PageCheck, error) {
	out := map[int64][]PageCheck{}
	if len(ids) == 0 {
		return out, nil
	}
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, err
	}
	pages, err := pagesQuery().WhereIn("id", ids).Get[PageRow](ctx)
	if err != nil {
		return nil, err
	}
	for i := range pages {
		checks, _, err := c.seoOwnChecks(ctx, &pages[i], ctx.DefaultContentLocale, languages)
		if err != nil {
			return nil, err
		}
		list := make([]PageCheck, len(checks))
		for j, ch := range checks {
			list[j] = PageCheck{Key: ch.key, Status: ch.status, Detail: ch.detail,
				Label: tr(ctx, "pages.seo_checklist.labels."+ch.key), Required: slices.Contains(seoRequired, ch.key)}
		}
		out[pages[i].ID] = list
	}

	return out, nil
}

// seoOwnChecks are the checks that read the page alone, with the editor's
// SEO values they read.
func (c *CMS) seoOwnChecks(ctx *admin.Ctx, page *PageRow, locale string, languages []LanguageRow) ([]seoCheck, map[string]any, error) {
	seo, err := c.editorSeo(ctx, page, locale, languages)
	if err != nil {
		return nil, nil, err
	}
	t := func(key string, pairs ...string) string { return tr(ctx, "pages.seo_checklist."+key, pairs...) }
	present := func(key, value, fail string) seoCheck {
		if value == "" {
			return seoCheck{key, fail, t(key + "." + fail)}
		}

		return seoCheck{key, "pass", t(key + ".pass")}
	}
	checks := []seoCheck{
		present("title", asString(seo["ownTitle"]), "fail"),
		present("description", asString(seo["ownDescription"]), "fail"),
		present("og_image", strings.TrimSpace(asString(seo["ogImage"])), "warn"),
	}
	if !page.IsIndexable && page.Status == "published" {
		checks = append(checks, seoCheck{"indexable", "warn", t("indexable.warn")})
	} else {
		checks = append(checks, seoCheck{"indexable", "pass", t("indexable.pass")})
	}
	checks = append(checks, c.canonicalCheck(asString(seo["canonical"]), t))
	hreflang, err := c.hreflangCheck(ctx, page, languages, t)
	if err != nil {
		return nil, nil, err
	}
	checks = append(checks, hreflang)
	keyword, err := c.keywordChecks(ctx, page, locale, seo, t)
	if err != nil {
		return nil, nil, err
	}

	return append(checks, keyword...), seo, nil
}

func hostOf(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}

	return strings.ToLower(u.Hostname())
}

func (c *CMS) canonicalCheck(canonical string, t func(string, ...string) string) seoCheck {
	host, site := hostOf(canonical), hostOf(c.baseURL())
	if host != "" && site != "" && host != site {
		return seoCheck{"canonical", "warn", t("canonical.warn", "host", host)}
	}

	return seoCheck{"canonical", "pass", t("canonical.pass")}
}

// hreflangCheck warns when the page has a path in some frontend locales but
// not all; one absent from a locale altogether is a choice.
func (c *CMS) hreflangCheck(ctx context.Context, page *PageRow, languages []LanguageRow, t func(string, ...string) string) (seoCheck, error) {
	slugs, err := c.store.slugs(ctx, []int64{page.ID})
	if err != nil {
		return seoCheck{}, err
	}
	var present, missing []string
	for _, l := range languages {
		if !l.IsFrontendActive {
			continue
		}
		if findSlug(slugs, l.Locale) != nil {
			present = append(present, l.Locale)
		} else {
			missing = append(missing, l.Locale)
		}
	}
	if len(present) > 0 && len(missing) > 0 {
		return seoCheck{"hreflang", "warn", t("hreflang.warn", "present", strings.Join(present, ", "), "missing", strings.Join(missing, ", "))}, nil
	}

	return seoCheck{"hreflang", "pass", t("hreflang.pass")}, nil
}

// keywordChecks look for the focus keyword in the rendered title and
// description, the heading and the path.
func (c *CMS) keywordChecks(ctx context.Context, page *PageRow, locale string, seo map[string]any, t func(string, ...string) string) ([]seoCheck, error) {
	keyword := localized(page.Seo()["focus_keyword"], locale)
	if keyword == "" {
		return []seoCheck{{"focus_keyword", "warn", t("focus_keyword.empty")}}, nil
	}
	slugs, err := c.store.slugs(ctx, []int64{page.ID})
	if err != nil {
		return nil, err
	}
	path := ""
	if row := findSlug(slugs, locale); row != nil {
		path = row.Path
	}
	heading, _ := page.Translations("heading")[locale].(string)
	var out []seoCheck
	for _, in := range []struct{ key, haystack string }{
		{"focus_keyword_in_title", asString(seo["title"])},
		{"focus_keyword_in_description", asString(seo["description"])},
		{"focus_keyword_in_heading", heading},
		{"focus_keyword_in_slug", path},
	} {
		if in.haystack != "" && strings.Contains(strings.ToLower(in.haystack), strings.ToLower(keyword)) {
			out = append(out, seoCheck{in.key, "pass", t(in.key + ".pass")})
		} else {
			out = append(out, seoCheck{in.key, "fail", t(in.key + ".fail")})
		}
	}

	return out, nil
}

// duplicateChecks compare the rendered title and description with every
// other page's (drafts count, error pages do not).
func (c *CMS) duplicateChecks(ctx context.Context, page *PageRow, locale string, languages []LanguageRow, title, description string, t func(string, ...string) string) ([]seoCheck, error) {
	titleDup, descriptionDup := false, false
	if title != "" || description != "" {
		settings, err := c.frontendSettings(ctx)
		if err != nil {
			return nil, err
		}
		others, err := pagesQuery().WhereNe("id", page.ID).OrderBy("id").Get[PageRow](ctx)
		if err != nil {
			return nil, err
		}
		rc := c.newResolveContext(ctx, Locales{Locale: locale, Fallback: defaultLocale(languages), All: localeList(languages)}, now(ctx))
		templates := seoTemplates{settings: settings, locale: locale, fallback: rc.Locales.Fallback}
		for i := range others {
			other := &others[i]
			if other.isErrorPage() {
				continue
			}
			otherTitle, otherDescription, err := c.renderedSeoTexts(rc, other, templates, settings)
			if err != nil {
				return nil, err
			}
			titleDup = titleDup || (title != "" && otherTitle == title)
			descriptionDup = descriptionDup || (description != "" && otherDescription == description)
			if (title == "" || titleDup) && (description == "" || descriptionDup) {
				break
			}
		}
	}
	out := []seoCheck{{"duplicate_title", "pass", t("duplicate_title.pass")}, {"duplicate_description", "pass", t("duplicate_description.pass")}}
	if titleDup {
		out[0] = seoCheck{"duplicate_title", "warn", t("duplicate_title.warn")}
	}
	if descriptionDup {
		out[1] = seoCheck{"duplicate_description", "warn", t("duplicate_description.warn")}
	}

	return out, nil
}

// renderedSeoTexts are a page's rendered title and description, as
// resolveSeo makes them; the breadcrumbs are read only for a {parent}. A
// description the page's type writes is left out: it takes the page's object,
// one by one over every page.
func (c *CMS) renderedSeoTexts(rc *ResolveContext, page *PageRow, templates seoTemplates, settings map[string]any) (string, string, error) {
	parent := ""
	if strings.Contains(templates.template(page, "title", "seo.title_template")+templates.template(page, "description", "seo.description_template"), "{parent}") {
		trail, err := c.breadcrumbs(rc, page)
		if err != nil {
			return "", "", err
		}
		if n := len(trail); n >= 2 {
			parent = asString(asMap(trail[n-2])["label"])
		}
	}
	title := templates.title(page, ownSeoTitle(page, rc.Locales), parent)
	own := ownSeoDescription(page, rc.Locales)
	if own == "" && c.seoDescribed(page) != nil {
		return title, "", nil
	}
	description := orString(own, localized(settings["seo.default_description"], rc.Locales.Locale))

	return title, templates.description(page, description, parent), nil
}
