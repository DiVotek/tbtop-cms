package cms

import (
	"strconv"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* The SEO settings page: what the site reads for search engines and AI agents,
one tab per topic. */

// seoSettingKeys are field → settings key of every field not per page type.
var seoSettingKeys = [][2]string{
	{"seo_indexing_enabled", "seo.indexing_enabled"},
	{"seo_sitemap_per_chunk", "seo.sitemap_per_chunk"},
	{"seo_robots_extra", "seo.robots_extra"},
	{"seo_indexnow_enabled", indexNowEnabledKey},
	{"seo_title_template", "seo.title_template"},
	{"seo_description_template", "seo.description_template"},
	{"seo_title_separator", "seo.title_separator"},
	{"seo_default_description", "seo.default_description"},
	{"seo_twitter_card", "seo.twitter_card"},
	{"seo_default_og_image", "seo.default_og_image"},
	{"seo_og_generate", "seo.og.generate"},
	{"seo_og_color", "seo.og.color"},
	{"seo_llms_txt_enabled", "seo.llms_txt.enabled"},
	{"seo_llms_txt_summary", "seo.llms_txt.summary"},
	{"seo_llms_txt_types", "seo.llms_txt.types"},
	{"seo_llms_txt_per_type", "seo.llms_txt.per_type"},
	{"seo_markdown_enabled", "seo.markdown.enabled"},
	{"seo_llms_txt_intro", "seo.llms_txt.intro"},
	{"seo_content_signals_enabled", "seo.content_signals.enabled"},
	{"seo_content_signals_search", "seo.content_signals.search"},
	{"seo_content_signals_ai_input", "seo.content_signals.ai_input"},
	{"seo_content_signals_ai_train", "seo.content_signals.ai_train"},
	{"seo_not_found_enabled", "seo.not_found.enabled"},
	{"seo_not_found_retention_days", "seo.not_found.retention_days"},
}

// seoDefaults are the fallbacks the site applies, so a fresh install's
// selects are not blank.
var seoDefaults = map[string]any{
	"seo_indexing_enabled":         true,
	"seo_twitter_card":             "auto",
	"seo_og_generate":              false,
	"seo_content_signals_search":   true,
	"seo_content_signals_ai_input": true,
	"seo_content_signals_ai_train": false,
}

func typeTemplateField(key, slot string) string { return "seo_type_" + key + "_" + slot }

func (c *CMS) seoSettingsPage() *admin.Page {
	return &admin.Page{
		Path: "cms/seo-settings", Name: "cms.seo-settings", Title: "SEO", TitleFn: trFn("settings.seo.title"),
		Nav: &admin.NavEntry{Label: "SEO", LabelFn: navFn("nav.items.seo_settings"), Group: "SEO", Icon: "search", Order: 10},
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			spec := c.seoSettingsSpec(s, ctx.Ctx)

			return spec.form.view(s, ctx, spec.formName, spec.body)
		},
	}
}

func (c *CMS) seoSettingsSpec(s *admin.S, ctx *admin.Ctx) settingsSpec {
	form := settingsForm{c: c, fields: append([][2]string{}, seoSettingKeys...), defaults: seoDefaults,
		saved: func(actx *admin.ActionCtx, in map[string]any) (string, error) {
			// The key file must answer before the first submission names it.
			if Truthy(in["seo_indexnow_enabled"]) {
				_, err := c.indexNowKey(actx)

				return "", err
			}

			return "", nil
		}, show: func(record, _ map[string]any) {
			// The site reads a stored null as unset, so the form shows its fallback.
			for field, fallback := range seoDefaults {
				if record[field] == nil {
					record[field] = fallback
				}
			}
		}}
	for _, key := range c.typeOrder {
		for _, slot := range []string{"title", "description"} {
			form.fields = append(form.fields, [2]string{typeTemplateField(key, slot), "seo.type_templates." + key + "." + slot})
		}
	}
	t := func(key string) string { return tr(ctx, key) }
	tabs := s.Tabs(
		s.Tab(t("settings.seo.tabs.indexing")).Name("indexing").Children(c.seoIndexing(s, ctx, t)),
		s.Tab(t("settings.port.titles")).Name("titles").Children(seoTitles(s, t)),
		s.Tab(t("settings.port.page_types")).Name("types").Children(c.seoTypeTemplates(s, ctx, t)),
		s.Tab(t("settings.port.social")).Name("social").Children(seoSocial(s, t)),
		s.Tab(t("settings.port.ai")).Name("ai").Children(c.seoAI(s, ctx, t)),
		s.Tab(t("settings.seo.tabs.not_found")).Name("not_found").Children(seoNotFound(s, t)),
	)

	return settingsSpec{key: "seo", label: t("settings.seo.title"), formName: "seoSettings", form: form, body: tabs}
}

func (c *CMS) seoIndexing(s *admin.S, ctx *admin.Ctx, t func(string) string) admin.Node {
	return s.Stack(
		s.Boolean("seo_indexing_enabled").Label(t("settings.seo.fields.indexing_enabled")).
			HelperText(t("settings.seo.helpers.indexing_enabled")),
		s.Number("seo_sitemap_per_chunk").Label(t("settings.port.sitemap_entries_per_file")).Placeholder("1000").
			Rules("nullable", "integer", "min:1", "max:50000"),
		s.Textarea("seo_robots_extra").Label(t("settings.seo.fields.robots_extra")).Placeholder("Crawl-delay: 10").
			HelperText(t("settings.port.appended_to_robots_txt_below")).Rules("max:4000"),
		s.Boolean("seo_indexnow_enabled").Label(t("settings.seo.fields.indexnow_enabled")).
			HelperText(t("settings.seo.helpers.indexnow_enabled")),
		c.indexNowStatus(s, ctx),
	)
}

// indexNowStatus is the key file's address and the last submission, read on
// render; nothing while IndexNow is off.
func (c *CMS) indexNowStatus(s *admin.S, ctx *admin.Ctx) admin.Node {
	state, err := c.indexNowState(ctx)
	if err != nil || !state.active {
		return s.Stack()
	}
	lines := []admin.Node{}
	if state.key != "" {
		lines = append(lines, muted(s, tr(ctx, "settings.seo.helpers.indexnow_key_file", "url", c.absolute("/"+state.key+".txt"))))
	}
	last, err := c.indexNowLast(ctx)
	switch {
	case err != nil:
	case last == nil:
		lines = append(lines, muted(s, tr(ctx, "settings.seo.helpers.indexnow_never")))
	default:
		at := last.at.In(zone(ctx.Timezone)).Format("02.01.2006 15:04")
		if last.err != "" {
			lines = append(lines, muted(s, tr(ctx, "settings.seo.helpers.indexnow_last_refused", "at", at, "error", last.err)))
		} else {
			lines = append(lines, muted(s, tr(ctx, "settings.seo.helpers.indexnow_last", "at", at,
				"count", strconv.Itoa(last.urls), "status", strconv.Itoa(last.status))))
		}
	}

	return s.Stack(lines...)
}

func seoTitles(s *admin.S, t func(string) string) admin.Node {
	return s.Stack(
		s.Text("seo_title_template").Label(t("settings.seo.fields.title_template")).Translatable().
			Placeholder("{title} {sep} {site_name}").HelperText(t("settings.port.title_placeholders")).Rules("max:255"),
		s.Text("seo_description_template").Label(t("settings.seo.fields.description_template")).Translatable().
			Placeholder("{description} {sep} {site_name}").HelperText(t("settings.port.description_placeholders")).Rules("max:500"),
		s.Text("seo_title_separator").Label(t("settings.seo.fields.title_separator")).Placeholder("—").Rules("max:10"),
		s.Textarea("seo_default_description").Label(t("settings.seo.fields.default_description")).Translatable().
			HelperText(t("settings.port.shown_on_pages_with_no")).Rules("max:500"),
	)
}

// seoTypeTemplates are a title and a description template per page type;
// blank falls back to the site-wide ones.
func (c *CMS) seoTypeTemplates(s *admin.S, ctx *admin.Ctx, t func(string) string) admin.Node {
	nodes := []admin.Node{muted(s, t("settings.port.left_empty_a_page_type"))}
	for _, key := range c.typeOrder {
		label := c.typeLabel(ctx, key)
		nodes = append(nodes,
			s.Text(typeTemplateField(key, "title")).Label(t("settings.seo.fields.title_template")+": "+label).
				Translatable().Rules("max:255"),
			s.Text(typeTemplateField(key, "description")).Label(t("settings.seo.fields.description_template")+": "+label).
				Translatable().Rules("max:500"),
		)
	}

	return s.Stack(nodes...)
}

func seoSocial(s *admin.S, t func(string) string) admin.Node {
	return s.Stack(
		s.Media("seo_default_og_image").Label(t("settings.port.default_social_image")).Accept("image/*").
			HelperText(t("settings.port.shared_links_show_it_when")),
		s.Boolean("seo_og_generate").Label(t("settings.port.og_generate")).
			HelperText(t("settings.port.og_generate_helper")),
		s.Colorpicker("seo_og_color").Label(t("settings.port.og_color")).
			HelperText(t("settings.port.og_color_helper")).Rules("nullable", `regex:/^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/`).
			HiddenIf(admin.CondNot(admin.CondTruthy("seo_og_generate"))),
		s.Select("seo_twitter_card").Label(t("settings.seo.fields.twitter_card")).Options(
			admin.Opt("auto", t("settings.port.automatic")),
			admin.Opt("summary", t("settings.seo.twitter_card.summary")),
			admin.Opt("summary_large_image", t("settings.seo.twitter_card.summary_large_image")),
		).HelperText(t("settings.seo.helpers.twitter_card")),
	)
}

func seoNotFound(s *admin.S, t func(string) string) admin.Node {
	return s.Stack(
		s.Boolean("seo_not_found_enabled").Label(t("settings.seo.fields.not_found_enabled")).Default(true).
			HelperText(t("settings.seo.helpers.not_found_enabled")),
		s.Number("seo_not_found_retention_days").Label(t("settings.seo.fields.not_found_retention_days")).
			Rules("nullable", "integer", "min:1").Default(90).
			HelperText(t("settings.seo.helpers.not_found_retention_days")),
	)
}

func (c *CMS) seoAI(s *admin.S, ctx *admin.Ctx, t func(string) string) admin.Node {
	llmsOff := admin.CondNot(admin.CondTruthy("seo_llms_txt_enabled"))
	signalsOff := admin.CondNot(admin.CondTruthy("seo_content_signals_enabled"))
	var types []admin.Choice
	for _, key := range c.typeOrder {
		types = append(types, admin.Opt(key, c.typeLabel(ctx, key)))
	}

	return s.Stack(
		s.Boolean("seo_llms_txt_enabled").Label(t("settings.seo.fields.llms_txt_enabled")).
			HelperText(t("settings.port.serves_llms_txt_a_markdown")),
		s.Textarea("seo_llms_txt_summary").Label(t("settings.seo.fields.llms_txt_summary")).Translatable().
			Rules("max:500").HiddenIf(llmsOff),
		s.CheckboxList("seo_llms_txt_types").Label(t("settings.seo.fields.llms_txt_types")).Options(types...).
			HelperText(t("settings.port.leave_all_unticked_to_list")).HiddenIf(llmsOff),
		s.Number("seo_llms_txt_per_type").Label(t("settings.seo.fields.llms_txt_per_type")).Placeholder("50").HiddenIf(llmsOff),
		s.Boolean("seo_markdown_enabled").Label(t("settings.seo.fields.markdown_enabled")).
			HelperText(t("settings.port.serves_every_live_page_as")),
		s.Textarea("seo_llms_txt_intro").Label(t("settings.seo.fields.llms_txt_intro")).Translatable().Rules("max:5000").
			HiddenIf(admin.CondNot(admin.CondAny(admin.CondTruthy("seo_llms_txt_enabled"), admin.CondTruthy("seo_markdown_enabled")))),
		s.Boolean("seo_content_signals_enabled").Label(t("settings.seo.fields.content_signals_enabled")).
			HelperText(t("settings.seo.helpers.content_signals_enabled")),
		s.Boolean("seo_content_signals_search").Label(t("settings.seo.fields.content_signals_search")).HiddenIf(signalsOff),
		s.Boolean("seo_content_signals_ai_input").Label(t("settings.seo.fields.content_signals_ai_input")).HiddenIf(signalsOff),
		s.Boolean("seo_content_signals_ai_train").Label(t("settings.seo.fields.content_signals_ai_train")).HiddenIf(signalsOff),
	)
}
