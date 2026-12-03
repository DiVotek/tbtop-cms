package cms

import (
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/crypt"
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
	// secrets are fields stored encrypted, each a Secret().Clearable()
	// password: the form shows only whether one is saved, left alone it keeps
	// the saved value, and Clear removes it.
	secrets []string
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
			// A secret's sealed value only tells the field it is set: the
			// form strips it before the record reaches the browser.
			record[pair[0]] = v
		} else if v, ok := f.defaults[pair[0]]; ok {
			record[pair[0]] = v
		}
	}
	save := s.Action("save").Label(tr(ctx.Ctx, "settings.common.save")).Color(admin.ColorPrimary).Keybinding("mod+s").Submit()

	return s.Form(name, fields, s.ActionsRow(save)).Record(record).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			values, cleared := map[string]any{}, []string{}
			for _, pair := range f.fields {
				v, ok := in[pair[0]]
				if !ok {
					continue
				}
				if slices.Contains(f.secrets, pair[0]) {
					plain, _ := v.(string)
					if plain == "" {
						cleared = append(cleared, pair[1])

						continue
					}
					sealed, err := crypt.EncryptString(actx, plain)
					if err != nil {
						return nil, err
					}
					v = sealed
				}
				values[pair[1]] = v
			}
			if err := f.c.saveSettingsAudited(actx, values, cleared, f.secretKeys()); err != nil {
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
				if isSecretField(f) {
					form.secrets = append(form.secrets, f.FieldName())
				}
				if d := access(f).DefaultValue(); d != nil {
					form.defaults[f.FieldName()] = d
				}
			}
			var children []admin.Node
			if d, ok := g.(Described); ok && d.Description() != "" {
				children = append(children, muted(s, ctx.Text(d.Description())))
			}

			return form.view(s, ctx, "settingsGroup", s.Stack(append(children, nodes...)...))
		},
	}
}

func (c *CMS) notificationSettingsPage() *admin.Page {
	return &admin.Page{
		Path: "cms/notification-settings", Name: "cms.notification-settings", Title: "Notifications",
		TitleFn: trFn("settings.notifications.title"),
		Nav: &admin.NavEntry{
			Label: "Notifications", LabelFn: navFn("nav.items.notification_settings"), Group: "Settings", Icon: "bell", Order: 40,
		},
		View: c.notificationSettingsView,
	}
}

// channelsField is a type's channels field: form.submission → channels_form_submission.
func channelsField(typeKey string) string {
	return "channels_" + strings.ReplaceAll(typeKey, ".", "_")
}

// notificationSettingsView is which channels each type uses, the mail
// recipients and the Telegram bot. A port of PHP NotificationSettingsPage
// without the template editor, SMTP settings, test sends and the invite flow.
func (c *CMS) notificationSettingsView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	var options []admin.Choice
	for _, key := range c.channelKeys {
		options = append(options, admin.Opt(key, c.channels[key].Label()))
	}
	form := settingsForm{c: c, defaults: map[string]any{}, secrets: []string{"telegram_bot_token"}, fields: [][2]string{
		{"mail_recipients", "notifications.mail.recipients"},
		{"telegram_bot_token", "notifications.telegram.bot_token"},
		{"telegram_chat_ids", "notifications.telegram.chat_ids"},
	}}
	var typeFields []admin.Node
	for _, key := range c.typeKeys {
		t := c.notificationTypes[key]
		field := channelsField(key)
		form.fields = append(form.fields, [2]string{field, "notifications." + key + ".channels"})
		form.defaults[field] = typeDefaultChannels(t.NotificationType)
		typeFields = append(typeFields, s.CheckboxList(field).Label(t.Label(ui(ctx.Ctx))).Options(options...))
	}
	types := s.Section(typeFields...).Title(tr(ctx.Ctx, "settings.notifications.fields.channels")).Variant("card")
	mail := s.Section(
		s.Tags("mail_recipients").Label(tr(ctx.Ctx, "settings.notifications.fields.recipients")).
			HelperText(tr(ctx.Ctx, "settings.notifications.helpers.recipients")),
	).Title(tr(ctx.Ctx, "settings.port.mail")).Variant("card")
	telegram := s.Section(
		s.Password("telegram_bot_token").Secret().Clearable().Label(tr(ctx.Ctx, "settings.notifications.fields.telegram_bot_token")).
			Rules("max:255").HelperText(tr(ctx.Ctx, "settings.port.token_from_botfather_stored_encrypted")),
		s.Tags("telegram_chat_ids").Label(tr(ctx.Ctx, "settings.notifications.fields.telegram_chat_ids")).
			HelperText(tr(ctx.Ctx, "settings.port.chat_ids_helper")),
	).Title(tr(ctx.Ctx, "settings.notifications.sections.telegram")).Variant("card")

	return form.view(s, ctx, "notificationSettings", s.Stack(types, mail, telegram))
}

// secretKeys are the store keys of the secret fields.
func (f settingsForm) secretKeys() []string {
	keys := []string{}
	for _, pair := range f.fields {
		if slices.Contains(f.secrets, pair[0]) {
			keys = append(keys, pair[1])
		}
	}

	return keys
}
