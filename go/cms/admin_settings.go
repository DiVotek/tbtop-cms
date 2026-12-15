package cms

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/crypt"
)

/* Settings pages: the site's own (name, logo, favicon), SEO, and one per host
SettingsGroup. Each edits tbtop_settings keys through a settingsForm. */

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
	// saved is told the fields a save changed; nil for none (SavedSettings).
	saved func(ctx context.Context, changed map[string]any) error
}

// view is the page: fields, then Save, in a form named name.
func (f settingsForm) view(s *admin.S, ctx *admin.PageCtx, name string, fields admin.Node) (admin.Node, error) {
	stored, err := f.c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	// A secret's sealed value only tells the field it is set: the form
	// strips it before the record reaches the browser.
	record := f.record(stored)
	// Cancel opens the page again, as saved.
	buttons := EditButtons{Save: tr(ctx.Ctx, "settings.common.save"), Cancel: ctx.Request.URL.Path}

	return EditForm(s, ctx.Ctx, name, buttons, fields).Record(record).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			if err := f.save(actx, in); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "settings.port.settings_saved")), nil
		}), nil
}

// save stores the submitted fields under their keys: a secret is sealed, an
// empty one cleared.
func (f settingsForm) save(ctx context.Context, in map[string]any) error {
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
			sealed, err := crypt.EncryptString(ctx, plain)
			if err != nil {
				return err
			}
			v = sealed
		}
		values[pair[1]] = v
	}

	var before map[string]any
	if f.saved != nil {
		stored, err := f.c.store.settingsMap(ctx)
		if err != nil {
			return err
		}
		before = f.record(stored)
	}
	if err := f.c.saveSettingsAudited(ctx, values, cleared, f.secretKeys()); err != nil {
		return err
	}
	if f.saved == nil {
		return nil
	}
	changed := map[string]any{}
	for _, pair := range f.fields {
		v, ok := in[pair[0]]
		if ok && !slices.Contains(f.secrets, pair[0]) && !sameSetting(before[pair[0]], v) {
			changed[pair[0]] = v
		}
	}
	if len(changed) == 0 {
		return nil
	}

	return f.saved(ctx, changed)
}

// sameSetting: a and b store the same, compared as JSON (a stored number
// reads back as float64, a submitted one may be an int).
func sameSetting(a, b any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)

	return errA == nil && errB == nil && string(ja) == string(jb)
}

// record is what the form shows: each field's stored value, else its default.
func (f settingsForm) record(stored map[string]any) map[string]any {
	record := map[string]any{}
	for _, pair := range f.fields {
		if v, ok := stored[pair[1]]; ok {
			record[pair[0]] = v
		} else if v, ok := f.defaults[pair[0]]; ok {
			record[pair[0]] = v
		}
	}

	return record
}

// settingsSpec is one settings page: its form and body, for the page and
// for the API's settings calls alike.
type settingsSpec struct {
	key, label, formName string
	form                 settingsForm
	body                 admin.Node
}

// settingsSpecs are every settings page the site has, built in ctx.
func (c *CMS) settingsSpecs(s *admin.S, ctx *admin.Ctx) ([]settingsSpec, error) {
	out := []settingsSpec{c.siteSettingsSpec(s, ctx), c.seoSettingsSpec(s, ctx), c.identitySettingsSpec(s, ctx), c.notificationSettingsSpec(s, ctx)}
	if !c.cfg.Analytics.Off {
		spec, err := c.analyticsSettingsSpec(s, ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, spec)
	}
	for _, g := range c.groups {
		spec, err := c.groupSettingsSpec(s, ctx, g)
		if err != nil {
			return nil, err
		}
		out = append(out, spec)
	}

	return out, nil
}

func (c *CMS) siteSettingsPage() *admin.Page {
	return &admin.Page{
		Path: "cms/site-settings", Name: "cms.site-settings", Title: "Site", TitleFn: trFn("settings.site.title"),
		Nav: &admin.NavEntry{Label: "Site", LabelFn: navFn("nav.items.site_settings"), Group: "Settings", Icon: "settings", Order: 20},
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			spec := c.siteSettingsSpec(s, ctx.Ctx)

			return spec.form.view(s, ctx, spec.formName, spec.body)
		},
	}
}

func (c *CMS) siteSettingsSpec(s *admin.S, ctx *admin.Ctx) settingsSpec {
	form := settingsForm{c: c, fields: [][2]string{
		{"site_name", "site.name"}, {"site_logo", "site.logo"}, {"site_favicon", "site.favicon"},
	}}

	return settingsSpec{key: "site", label: tr(ctx, "settings.site.title"), formName: "siteSettings", form: form, body: s.Stack(
		s.Text("site_name").Label(tr(ctx, "settings.site.fields.site_name")).Required().Rules("max:255"),
		s.Media("site_logo").Label(tr(ctx, "settings.site.fields.logo")).Accept("image/*"),
		s.Media("site_favicon").Label(tr(ctx, "settings.site.fields.favicon")).Accept("image/*"),
	)}
}

func (c *CMS) settingsGroupPage(g SettingsGroup, index int) *admin.Page {
	return &admin.Page{
		Path: "cms/settings/" + g.Key(), Name: "cms.settings." + g.Key(), Title: g.Label(),
		Nav: &admin.NavEntry{Label: g.Label(), Group: "Settings", Icon: "sliders-horizontal", Order: 100 + index},
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			spec, err := c.groupSettingsSpec(s, ctx.Ctx, g)
			if err != nil {
				return nil, err
			}

			return spec.form.view(s, ctx, spec.formName, spec.body)
		},
	}
}

func (c *CMS) groupSettingsSpec(s *admin.S, ctx *admin.Ctx, g SettingsGroup) (settingsSpec, error) {
	description := ""
	if d, ok := g.(Described); ok {
		description = ctx.Text(d.Description())
	}

	spec, err := c.fieldsSettingsSpec(s, ctx, g.Key(), ctx.Text(g.Label()), "settingsGroup", description, g.Fields(s))
	if listener, ok := g.(SavedSettings); ok {
		spec.form.saved = listener.Saved
	}

	return spec, err
}

// fieldsSettingsSpec is a settings page whose fields store as "{key}.{field}":
// a Secret() password sealed, a Translatable one per locale.
func (c *CMS) fieldsSettingsSpec(s *admin.S, ctx *admin.Ctx, key, label, formName, description string, fields []admin.Node) (settingsSpec, error) {
	ec, err := c.editorContext(ctx)
	if err != nil {
		return settingsSpec{}, err
	}
	nodes := c.renamedForm(fields, func(name string) string { return name }, ec)
	form := settingsForm{c: c, defaults: map[string]any{}}
	for _, f := range formFields(nodes) {
		form.fields = append(form.fields, [2]string{f.FieldName(), key + "." + f.FieldName()})
		if isSecretField(f) {
			form.secrets = append(form.secrets, f.FieldName())
		}
		if d := access(f).DefaultValue(); d != nil {
			form.defaults[f.FieldName()] = d
		}
	}
	var children []admin.Node
	if description != "" {
		children = append(children, muted(s, description))
	}

	return settingsSpec{key: key, label: label, formName: formName, form: form, body: s.Stack(append(children, nodes...)...)}, nil
}

func (c *CMS) notificationSettingsPage() *admin.Page {
	return &admin.Page{
		Path: "cms/notification-settings", Name: "cms.notification-settings", Title: "Notifications",
		TitleFn: trFn("settings.notifications.title"),
		Nav: &admin.NavEntry{
			Label: "Notifications", LabelFn: navFn("nav.items.notification_settings"), Group: "Settings", Icon: "bell", Order: 40,
		},
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			spec := c.notificationSettingsSpec(s, ctx.Ctx)

			return spec.form.view(s, ctx, spec.formName, spec.body)
		},
	}
}

// channelsField is a type's channels field: form.submission → channels_form_submission.
func channelsField(typeKey string) string {
	return "channels_" + strings.ReplaceAll(typeKey, ".", "_")
}

// notificationSettingsSpec is which channels each type uses, the mail
// recipients and the Telegram bot.
func (c *CMS) notificationSettingsSpec(s *admin.S, ctx *admin.Ctx) settingsSpec {
	var options []admin.Choice
	for _, key := range c.channelKeys {
		options = append(options, admin.Opt(key, c.channelNames[key]))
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
		form.defaults[field] = typeDefaultChannels(t)
		typeFields = append(typeFields, s.CheckboxList(field).Label(t.Label(ui(ctx))).Options(options...))
	}
	types := s.Section(typeFields...).Title(tr(ctx, "settings.notifications.fields.channels")).Variant("card")
	mail := s.Section(
		s.Tags("mail_recipients").Label(tr(ctx, "settings.notifications.fields.recipients")).
			HelperText(tr(ctx, "settings.notifications.helpers.recipients")),
	).Title(tr(ctx, "settings.port.mail")).Variant("card")
	telegram := s.Section(
		s.Password("telegram_bot_token").Secret().Clearable().Label(tr(ctx, "settings.notifications.fields.telegram_bot_token")).
			Rules("max:255").HelperText(tr(ctx, "settings.port.token_from_botfather_stored_encrypted")),
		s.Tags("telegram_chat_ids").Label(tr(ctx, "settings.notifications.fields.telegram_chat_ids")).
			HelperText(tr(ctx, "settings.port.chat_ids_helper")),
	).Title(tr(ctx, "settings.notifications.sections.telegram")).Variant("card")

	return settingsSpec{key: "notifications", label: tr(ctx, "settings.notifications.title"), formName: "notificationSettings",
		form: form, body: s.Stack(types, mail, telegram)}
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
