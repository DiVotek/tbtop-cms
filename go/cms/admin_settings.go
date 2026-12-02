package cms

import (
	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* Settings pages: the site's own (name, logo, favicon), SEO, and one per
host SettingsGroup. Each edits tbtop_settings keys through a settingsForm.
A port of PHP SettingsPageBase + SettingsForm (no audit). */

// settingsForm maps form fields to settings keys.
type settingsForm struct {
	c *CMS
	// fields are (field name, settings key) pairs.
	fields [][2]string
	// defaults are what a field shows until its key is saved.
	defaults map[string]any
}

// view is the page: fields, then Save, in a form named name.
func (f settingsForm) view(s *admin.S, ctx *admin.PageCtx, name string, fields admin.Node) (admin.Node, error) {
	stored, err := f.c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	record := map[string]any{}
	for _, pair := range f.fields {
		if v, ok := stored[pair[1]]; ok {
			record[pair[0]] = v
		} else if v, ok := f.defaults[pair[0]]; ok {
			record[pair[0]] = v
		}
	}
	save := s.Action("save").Label(tr(ctx.Ctx, "settings.common.save")).Color(admin.ColorPrimary).Keybinding("mod+s").Submit()

	return s.Form(name, fields, s.ActionsRow(save)).Record(record).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			values := map[string]any{}
			for _, pair := range f.fields {
				if v, ok := in[pair[0]]; ok {
					values[pair[1]] = v
				}
			}
			if err := f.c.store.saveSettings(actx, values); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "settings.port.settings_saved")), nil
		}), nil
}

func (c *CMS) siteSettingsPage() *admin.Page {
	return &admin.Page{
		Path: "cms/site-settings", Name: "cms.site-settings", Title: "Site", TitleFn: trFn("settings.site.title"),
		Nav: &admin.NavEntry{Label: "Site", LabelFn: navFn("nav.items.site_settings"), Group: "Settings", Icon: "settings", Order: 20},
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			form := settingsForm{c: c, fields: [][2]string{
				{"site_name", "site.name"}, {"site_logo", "site.logo"}, {"site_favicon", "site.favicon"},
			}}

			return form.view(s, ctx, "siteSettings", s.Stack(
				s.Text("site_name").Label(tr(ctx.Ctx, "settings.site.fields.site_name")).Required().Rules("max:255"),
				s.Media("site_logo").Label(tr(ctx.Ctx, "settings.site.fields.logo")).Accept("image/*"),
				s.Media("site_favicon").Label(tr(ctx.Ctx, "settings.site.fields.favicon")).Accept("image/*"),
			))
		},
	}
}

func (c *CMS) settingsGroupPage(g SettingsGroup, index int) *admin.Page {
	return &admin.Page{
		Path: "cms/settings/" + g.Key(), Name: "cms.settings." + g.Key(), Title: g.Label(),
		Nav: &admin.NavEntry{Label: g.Label(), Group: "Settings", Icon: "sliders-horizontal", Order: 100 + index},
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			ec, err := c.editorContext(ctx.Ctx)
			if err != nil {
				return nil, err
			}
			nodes := c.renamedForm(g.Fields(s), func(name string) string { return name }, ec)
			form := settingsForm{c: c, defaults: map[string]any{}}
			for _, f := range formFields(nodes) {
				form.fields = append(form.fields, [2]string{f.FieldName(), g.Key() + "." + f.FieldName()})
				if d := access(f).DefaultValue(); d != nil {
					form.defaults[f.FieldName()] = d
				}
			}
			var children []admin.Node
			if d, ok := g.(Described); ok && d.Description() != "" {
				children = append(children, muted(s, d.Description()))
			}

			return form.view(s, ctx, "settingsGroup", s.Stack(append(children, nodes...)...))
		},
	}
}
