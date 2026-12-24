package cms

import (
	"context"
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
	// saved runs after a save; what it returns, the form shows as a warning.
	saved func(actx *admin.ActionCtx, in map[string]any) (string, error)
	// show, when set, reshapes the record from the stored settings (a value
	// saved in an older shape).
	show func(record, stored map[string]any)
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
	buttons := EditButtons{Save: tr(ctx.Ctx, "tbtop-admin::action.save"), Cancel: ctx.Request.URL.Path}

	return EditForm(s, ctx.Ctx, name, buttons, fields).Record(record).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			if err := f.save(actx, in); err != nil {
				return nil, err
			}
			if f.saved != nil {
				warning, err := f.saved(actx, in)
				if err != nil {
					return nil, err
				}
				if warning != "" {
					return admin.NewEffects().Notify(tr(actx.Ctx, "settings.port.settings_saved")+" "+warning, "warning"), nil
				}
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

	return f.c.saveSettingsAudited(ctx, values, cleared, f.secretKeys())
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
	if f.show != nil {
		f.show(record, stored)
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
		Nav:  &admin.NavEntry{Label: "Site", LabelFn: navFn("nav.items.site_settings"), Group: "Settings", Icon: "settings", Order: 10},
		View: c.siteSettingsView,
	}
}

// siteTabs is the site settings page's tabs block: ?tab[site]=identity.
const siteTabs = "site"

// siteSettingsView is the site's settings with the site-wide pages as its
// tabs: identity, languages, analytics and notifications, each the view of
// its own page, which stays out of the menu for links to it.
func (c *CMS) siteSettingsView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	spec := c.siteSettingsSpec(s, ctx.Ctx)
	site, err := spec.form.view(s, ctx, spec.formName, spec.body)
	if err != nil {
		return nil, err
	}
	open := ctx.Request.URL.Query().Get("tab[" + siteTabs + "]")
	tabs := []*admin.TabSpec{s.Tab(tr(ctx.Ctx, "settings.site.tab")).Name("site").Children(site)}
	names := []string{"site"}
	add := func(name, label string, view func(*admin.S, *admin.PageCtx) (admin.Node, error), head ...admin.Node) error {
		body, err := view(s, ctx)
		if err != nil {
			return err
		}
		if len(head) > 0 {
			body = s.Stack(s.Flex(append([]admin.Node{s.Spacer()}, head...)...).Justify("end"), body)
		}
		tabs = append(tabs, s.Tab(label).Name(name).Children(body))
		names = append(names, name)

		return nil
	}
	if err := add("identity", tr(ctx.Ctx, "settings.seo.tabs.identity"), c.identitySettingsPage().View); err != nil {
		return nil, err
	}
	if !c.cfg.Roles || allows(ctx.Ctx, AbilityLanguages) {
		create, err := c.languageCreateAction(s, ctx.Ctx)
		if err != nil {
			return nil, err
		}
		if err := add("languages", tr(ctx.Ctx, "nav.items.languages"), c.languagesView, create); err != nil {
			return nil, err
		}
	}
	if !c.cfg.Analytics.Off {
		if err := add("analytics", tr(ctx.Ctx, "settings.analytics.title"), c.analyticsSettingsPage().View); err != nil {
			return nil, err
		}
	}
	if err := add("notifications", tr(ctx.Ctx, "settings.notifications.title"), c.notificationSettingsPage().View); err != nil {
		return nil, err
	}
	if i := slices.Index(names, open); i >= 0 {
		tabs[i].Active()
	}

	return s.Tabs(tabs...).Name(siteTabs), nil
}

func (c *CMS) siteSettingsSpec(s *admin.S, ctx *admin.Ctx) settingsSpec {
	form := settingsForm{c: c, fields: [][2]string{
		{"site_name", "site.name"}, {"site_logo", "site.logo"}, {"site_favicon", "site.favicon"},
	}}

	return settingsSpec{key: "site", label: tr(ctx, "settings.site.title"), formName: "siteSettings", form: form, body: s.Stack(
		s.Text("site_name").Label(tr(ctx, "settings.site.fields.site_name")).Translatable().Required().Rules("max:255"),
		s.Media("site_logo").Label(tr(ctx, "settings.site.fields.logo")).Accept("image/*"),
		s.Media("site_favicon").Label(tr(ctx, "settings.site.fields.favicon")).Accept("image/*"),
	)}
}

func (c *CMS) settingsGroupPage(g SettingsGroup, index int) *admin.Page {
	var nav *admin.NavEntry
	if _, tabbed := g.(Tabbed); !tabbed {
		nav = &admin.NavEntry{Label: g.Label(), Group: "Settings", Icon: "sliders-horizontal", Order: 100 + index}
	}

	return &admin.Page{
		Path: "cms/settings/" + g.Key(), Name: "cms.settings." + g.Key(), Title: g.Label(),
		Nav: nav,
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			spec, err := c.groupSettingsSpec(s, ctx.Ctx, g)
			if err != nil {
				return nil, err
			}

			return spec.form.view(s, ctx, spec.formName, spec.body)
		},
	}
}

// settingsPages are the pages of the Tabbed groups, each with its groups,
// in the order the first of each was registered.
func (c *CMS) settingsPages() []tabbedPage {
	var out []tabbedPage
	for _, g := range c.groups {
		t, ok := g.(Tabbed)
		if !ok {
			continue
		}
		sp := t.SettingsPage()
		i := slices.IndexFunc(out, func(p tabbedPage) bool { return p.page.Key == sp.Key })
		if i < 0 {
			out = append(out, tabbedPage{page: sp})
			i = len(out) - 1
		}
		out[i].groups = append(out[i].groups, g)
	}

	return out
}

type tabbedPage struct {
	page   SettingsPage
	groups []SettingsGroup
}

// settingsTabs is the query's tabs block name: ?tab[settings]={group key}
// opens a group's tab.
const settingsTabs = "settings"

// SettingsTabURL is the link to group's tab on its SettingsPage, under the
// panel prefix (/admin).
func SettingsTabURL(prefix, pageKey, groupKey string) string {
	return "/" + strings.Trim(prefix, "/") + "/cms/settings-pages/" + pageKey + "?tab%5B" + settingsTabs + "%5D=" + groupKey
}

func (c *CMS) tabbedSettingsPage(tp tabbedPage) *admin.Page {
	label := func(ctx *admin.Ctx) string {
		if tp.page.LabelFn != nil {
			return tp.page.LabelFn(ctx)
		}

		return tp.page.Key
	}

	return &admin.Page{
		Path: "cms/settings-pages/" + tp.page.Key, Name: "cms.settings-pages." + tp.page.Key, Title: tp.page.Key,
		TitleFn: func(ctx *admin.PageCtx) string { return label(ctx.Ctx) },
		Nav:     &admin.NavEntry{Label: tp.page.Key, LabelFn: label, Group: "Settings", Icon: tp.page.Icon, Order: tp.page.Order},
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			open := ctx.Request.URL.Query().Get("tab[" + settingsTabs + "]")
			tabs := make([]*admin.TabSpec, 0, len(tp.groups))
			for _, g := range tp.groups {
				spec, err := c.groupSettingsSpec(s, ctx.Ctx, g)
				if err != nil {
					return nil, err
				}
				body, err := spec.form.view(s, ctx, spec.formName+"_"+g.Key(), spec.body)
				if err != nil {
					return nil, err
				}
				tab := s.Tab(spec.label).Name(g.Key()).Children(body)
				if g.Key() == open {
					tab = tab.Active()
				}
				tabs = append(tabs, tab)
			}

			return s.Tabs(tabs...).Name(settingsTabs), nil
		},
	}
}

func (c *CMS) groupSettingsSpec(s *admin.S, ctx *admin.Ctx, g SettingsGroup) (settingsSpec, error) {
	description := ""
	if d, ok := g.(Described); ok {
		description = ctx.Text(d.Description())
	}

	return c.fieldsSettingsSpec(s, ctx, g.Key(), ctx.Text(g.Label()), "settingsGroup", description, g.Fields(s))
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
		// The built-in channels are named in the admin's language; a host's
		// by its Label.
		label := c.channelNames[key]
		if label == "" {
			label = tr(ctx, "notifications.channels."+key)
		}
		options = append(options, admin.Opt(key, label))
	}
	form := settingsForm{c: c, defaults: map[string]any{}, secrets: []string{"telegram_bot_token"}, fields: [][2]string{
		{"mail_recipients", "notifications.mail.recipients"},
		{"telegram_bot_token", "notifications.telegram.bot_token"},
		{"telegram_chat_ids", "notifications.telegram.chat_ids"},
	}, saved: func(actx *admin.ActionCtx, in map[string]any) (string, error) {
		// Only a token typed in now: a save that leaves it alone keeps the bot as it is.
		typed, present := in["telegram_bot_token"]
		if !present {
			return "", nil
		}
		if token, _ := typed.(string); token == "" {
			return "", c.store.forgetSettings(actx, []string{settingBotUsername, settingWebhookSecret})
		}
		note, err := c.connectBot(actx)
		if note != "" {
			note = tr(actx.Ctx, "settings.notifications.telegram_not_connected", "reason", note)
		}

		return note, err
	}, show: func(record, stored map[string]any) {
		// Bare addresses, saved before an address had types, show the
		// types the site mails.
		rows := []any{}
		for _, e := range extraAddresses(stored) {
			types := e.Types
			if types == nil {
				types = []string{}
				for _, key := range c.staffTypeKeys() {
					if e.mailsType(c, key, stored) {
						types = append(types, key)
					}
				}
			}
			rows = append(rows, map[string]any{"email": e.Email, "types": types})
		}
		if _, saved := stored["notifications.mail.recipients"]; saved {
			record["mail_recipients"] = rows
		}
		// Chats saved as one string show as tags.
		if chats, ok := stored["notifications.telegram.chat_ids"].(string); ok {
			tags := []any{}
			for _, chat := range listSetting(chats) {
				tags = append(tags, chat)
			}
			record["telegram_chat_ids"] = tags
		}
	}}
	var typeFields []admin.Node
	for _, key := range c.typeKeys {
		t := c.notificationTypes[key]
		field := channelsField(key)
		form.fields = append(form.fields, [2]string{field, "notifications." + key + ".channels"})
		form.defaults[field] = typeDefaultChannels(t)
		typeOptions := options
		if c.mailsCustomer(key) {
			// The buyer's mail apart from the team's.
			typeOptions = []admin.Choice{admin.Opt(ChannelCustomerMail, tr(ctx, "notifications.channels."+ChannelCustomerMail))}
			for _, o := range options {
				if o.Value == "mail" {
					o = admin.Opt("mail", tr(ctx, "notifications.channels.team_mail"))
				}
				typeOptions = append(typeOptions, o)
			}
		}
		typeFields = append(typeFields, s.CheckboxList(field).Label(t.Label(ctx, ui(ctx))).Options(typeOptions...))
	}
	typeFields = append([]admin.Node{s.DisplayText(tr(ctx, "settings.notifications.channels_helper"))}, typeFields...)
	types := s.Section(typeFields...).Title(tr(ctx, "settings.notifications.fields.channels")).Variant("card")
	var staffTypes []admin.Choice
	for _, key := range c.staffTypeKeys() {
		staffTypes = append(staffTypes, admin.Opt(key, c.notificationTypes[key].Label(ctx, ui(ctx))))
	}
	mail := s.Section(
		s.Repeater("mail_recipients").Label(tr(ctx, "settings.notifications.extra.label")).
			HelperText(tr(ctx, "settings.notifications.extra.helper")).Fields(
			s.Text("email").InputMode("email").Label(tr(ctx, "settings.notifications.extra.email")).Required().Rules("email", "max:255"),
			s.CheckboxList("types").Label(tr(ctx, "settings.notifications.extra.types")).Options(staffTypes...),
		),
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
