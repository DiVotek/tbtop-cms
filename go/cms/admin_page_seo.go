package cms

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* The editor's SEO tab: the search-result card above the fields, the social
card in the Social section, placeholders that show what a blank field resolves
to, and the checklist beside the fields. Every editor locale is resolved at once
and the client shows the active tab's entry. The cards are live regions over the
typed values; the checklist reads saved facts and a site-wide query, so it
updates on save. The cards and the checklist are cms client node kinds, rendered
by the cms admin bundle. */

// editorLocales are the default content locale, then the other editable ones.
func editorLocales(ctx *admin.Ctx) []string {
	out := []string{ctx.DefaultContentLocale}
	for _, l := range ctx.ContentLocales {
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}

	return out
}

// seoDraft is a copy of page whose seo carries the typed values: deps are
// the region's {field}.{locale} values, mapping is seo key → field.
func seoDraft(page *PageRow, deps map[string]string, mapping map[string]string, locales []string) *PageRow {
	seo := cloneMap(page.Seo())
	for _, locale := range locales {
		for key, field := range mapping {
			value, ok := deps[field+"."+locale]
			if !ok {
				continue
			}
			entry := cloneMap(asMap(seo[key]))
			entry[locale] = value
			seo[key] = entry
		}
	}
	if image, ok := deps["og_image"]; ok {
		seo["og_image"] = image
	}
	raw, _ := json.Marshal(seo)
	text := string(raw)
	draft := *page
	draft.RawSeo = &text
	draft.decoded = nil

	return &draft
}

// editorSeo resolves page's seo prop in locale, as the site would.
func (c *CMS) editorSeo(ctx context.Context, page *PageRow, locale string, languages []LanguageRow) (map[string]any, error) {
	rc := c.newResolveContext(ctx, Locales{Locale: locale, Fallback: defaultLocale(languages), All: localeList(languages)}, now(ctx))
	trail, err := c.breadcrumbs(rc, page)
	if err != nil {
		return nil, err
	}
	// The schema of a source-backed page reads its source, as the site's does.
	if rc.source, _, err = c.pageSource(rc, page); err != nil {
		return nil, err
	}

	return c.resolveSeo(rc, page, seoInput{languages: languages, trail: trail})
}

func (c *CMS) seoTab(s *admin.S, ctx *admin.Ctx, page *PageRow) (*admin.TabSpec, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, err
	}
	locales := editorLocales(ctx)
	placeholders := map[string]admin.LocalePlaceholder{"title": {}, "description": {}, "ogTitle": {}, "ogDescription": {}}
	for _, locale := range locales {
		seo, err := c.editorSeo(ctx, page, locale, languages)
		if err != nil {
			return nil, err
		}
		for key, list := range placeholders {
			list[locale] = asString(seo[key])
		}
	}
	canonical := s.Text("seo_canonical").InputMode("url").Label(tr(ctx, "pages.fields.seo_canonical")).Translatable().
		Rules("nullable", "url:http,https").HelperText(tr(ctx, "pages.fields.seo_canonical_hint"))
	for _, locale := range locales[1:] {
		canonical.RulesForLocale(locale, "nullable", "url:http,https")
	}
	fields := []admin.Node{
		// seo.title: the title column has no field and is left alone.
		s.Text("seo_title").Label(tr(ctx, "pages.fields.seo_title")).Translatable().Placeholder(placeholders["title"]).
			HelperText(tr(ctx, "pages.fields.seo_title_hint")),
		s.Textarea("seo_description").Label(tr(ctx, "pages.fields.seo_description")).Translatable().
			Placeholder(placeholders["description"]).HelperText(tr(ctx, "pages.fields.seo_description_hint")),
		s.Text("seo_focus_keyword").Label(tr(ctx, "pages.fields.seo_focus_keyword")).Translatable().
			HelperText(tr(ctx, "pages.fields.seo_focus_keyword_hint")),
		s.Section(
			c.ogPreview(s, page, locales, languages),
			// og:title/og:description fall back to the untemplated meta values.
			s.Text("og_title").Label(tr(ctx, "pages.fields.og_title")).Translatable().Placeholder(placeholders["ogTitle"]),
			s.Textarea("og_description").Label(tr(ctx, "pages.fields.og_description")).Translatable().
				Placeholder(placeholders["ogDescription"]),
			s.Media("og_image").Label(tr(ctx, "pages.fields.og_image")).Variant("preview"),
		).Title(tr(ctx, "pages.sections.social")),
		canonical,
	}
	if e, ok := c.mostSpecific(page); ok {
		if keys := e.schemaTypes(); len(keys) >= 2 {
			options := make([]admin.Choice, 0, len(keys))
			for _, key := range keys {
				options = append(options, admin.Opt(key, c.schemaLabel(func(k string) (string, bool) {
					label := tr(ctx, k)

					return label, label != k
				}, key)))
			}
			fields = append(fields, s.Section(
				s.Select("schema_type").Label(tr(ctx, "pages.fields.schema_type")).Options(options...),
			).Title(tr(ctx, "pages.sections.schema")))
		}
	}
	schemaFields, err := c.schemaFieldNodes(s, ctx, page)
	if err != nil {
		return nil, err
	}
	fields = append(fields, schemaFields...)
	checklist, err := c.seoChecklistNode(ctx, page, locales, languages)
	if err != nil {
		return nil, err
	}

	return s.Tab(tr(ctx, "pages.columns.seo")).Name("seo").Children(
		c.serpPreview(s, page, locales, languages),
		s.Grid(admin.Breakpoints{SM: 1, LG: 3},
			s.Stack(fields...).ColSpan(admin.Breakpoints{SM: 1, LG: 2}),
			checklist,
		).Gap(6),
	), nil
}

// serpPreview is the search-result card, re-rendered as the SEO title,
// description and canonical change.
func (c *CMS) serpPreview(s *admin.S, page *PageRow, locales []string, languages []LanguageRow) admin.Node {
	var deps []string
	for _, locale := range locales {
		deps = append(deps, "seo_title."+locale, "seo_description."+locale, "seo_canonical."+locale)
	}

	return s.LiveRegion("serpPreview").DependsOn(deps...).
		Render(func(ctx *admin.Ctx, bag map[string]string, _ *admin.S) ([]admin.Node, error) {
			byLocale := map[string]any{}
			for _, locale := range locales {
				draft := seoDraft(page, bag, map[string]string{"title": "seo_title", "description": "seo_description", "canonical": "seo_canonical"}, []string{locale})
				seo, err := c.editorSeo(ctx, draft, locale, languages)
				if err != nil {
					return nil, err
				}
				byLocale[locale] = map[string]any{
					"url": serpURL(asString(seo["canonical"])), "title": seo["title"], "description": seo["description"],
				}
			}
			labels := map[string]any{}
			for key, name := range map[string]string{
				"desktop": "device.desktop", "mobile": "device.mobile", "titleWidth": "meter.title_width",
				"descriptionLength": "meter.description_length", "truncated": "meter.truncated",
				"sectionTitle": "section_title", "summary": "summary", "expand": "expand", "collapse": "collapse",
			} {
				labels[key] = tr(ctx, "pages.serp_preview."+name)
			}

			return []admin.Node{admin.NewNode("cms:serpPreview", map[string]any{
				"byLocale": byLocale, "defaultLocale": ctx.DefaultContentLocale,
				"emptyTitle":       tr(ctx, "pages.serp_preview.empty_title"),
				"emptyDescription": tr(ctx, "pages.serp_preview.empty_description"),
				"labels":           labels,
			})}, nil
		})
}

// serpURL is a URL as a result list shows it: host › path › segments.
func serpURL(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		return link
	}
	path := strings.Trim(u.Path, "/")
	if path == "" {
		return u.Host
	}

	return u.Host + " › " + strings.ReplaceAll(path, "/", " › ")
}

// ogPreview is the social card, re-rendered as the OG and SEO fields change.
func (c *CMS) ogPreview(s *admin.S, page *PageRow, locales []string, languages []LanguageRow) admin.Node {
	deps := []string{"og_image"}
	for _, locale := range locales {
		deps = append(deps, "og_title."+locale, "og_description."+locale, "seo_title."+locale, "seo_description."+locale)
	}

	return s.LiveRegion("ogPreview").DependsOn(deps...).
		Render(func(ctx *admin.Ctx, bag map[string]string, _ *admin.S) ([]admin.Node, error) {
			draft := seoDraft(page, bag, map[string]string{
				"og_title": "og_title", "og_description": "og_description", "title": "seo_title", "description": "seo_description",
			}, locales)
			byLocale := map[string]any{}
			var image any
			host, siteName := "", ""
			for i, locale := range locales {
				seo, err := c.editorSeo(ctx, draft, locale, languages)
				if err != nil {
					return nil, err
				}
				byLocale[locale] = map[string]any{"title": seo["ogTitle"], "description": seo["ogDescription"]}
				if i > 0 {
					continue
				}
				if seo["ogImage"] != nil {
					image = map[string]any{"url": seo["ogImage"], "alt": seo["ogImageAlt"]}
				}
				if u, err := url.Parse(asString(seo["ogUrl"])); err == nil {
					host = u.Host
				}
				siteName = asString(seo["siteName"])
			}

			return []admin.Node{admin.NewNode("cms:ogPreview", map[string]any{
				"byLocale": byLocale, "image": image, "host": host, "siteName": siteName,
				"defaultLocale":    ctx.DefaultContentLocale,
				"emptyTitle":       tr(ctx, "pages.serp_preview.empty_title"),
				"emptyDescription": tr(ctx, "pages.og_preview.empty_description"),
				"labels": map[string]any{
					"sectionTitle": tr(ctx, "pages.og_preview.section_title"),
					"noImageHint":  tr(ctx, "pages.og_preview.no_image_hint"),
				},
			})}, nil
		})
}
