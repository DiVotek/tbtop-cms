package cms

import (
	"encoding/json"
	"errors"
	"html"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/db"
)

// telegramTab is the profile's Telegram tab: the link button, or, once linked,
// the types the chat gets, a test message and unlinking.
func (c *CMS) telegramTab(s *admin.S, ctx *admin.PageCtx) (*admin.TabSpec, error) {
	t := func(key string, pairs ...string) string { return tr(ctx.Ctx, key, pairs...) }
	tab := s.Tab(t("profile.sections.telegram")).Name("telegram")
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	username := strings.TrimSpace(asString(settings[settingBotUsername]))
	if username == "" || strings.TrimSpace(secret(ctx, settings, settingBotToken)) == "" {
		return tab.Children(s.DisplayAlert(t("profile.telegram.not_configured"))), nil
	}
	userID := auth.ID(ctx)
	link, err := telegramLinkOf(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !link.linked() {
		token, err := c.telegramStartToken(ctx, userID, link)
		if err != nil {
			return nil, err
		}

		return tab.Children(s.Stack(
			s.DisplayText(t("profile.telegram.intro", "bot", "@"+username)),
			s.Flex(s.Action("telegram_connect").Label(t("profile.telegram.connect")).Color(admin.ColorPrimary).Icon("send").
				URL("https://t.me/"+username+"?start="+token).OpenURLInNewTab()),
			s.DisplayText(t("profile.telegram.after_start")),
		)), nil
	}

	status := s.DisplayAlert(t("profile.telegram.linked", "bot", "@"+username)).Color(admin.ColorSuccess)
	if link.BlockedAt != nil {
		status = s.DisplayAlert(t("profile.telegram.blocked", "bot", "@"+username)).Color(admin.ColorWarning)
	}
	var options []admin.Choice
	for _, key := range c.staffTypeKeys() {
		options = append(options, admin.Opt(key, c.notificationTypes[key].Label(ui(ctx.Ctx))))
	}
	types := s.Form("telegram",
		s.CheckboxList("types").Label(t("profile.telegram.types")).Options(options...),
		s.Flex(s.Spacer(), s.Action("save_telegram").Label(t("profile.actions.save")).Color(admin.ColorPrimary).Submit()).Justify("end"),
	).Record(map[string]any{"types": c.linkTypes(link)}).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			picked := []string{}
			for _, key := range listSetting(in["types"]) {
				if slices.Contains(c.staffTypeKeys(), key) {
					picked = append(picked, key)
				}
			}
			raw, _ := json.Marshal(picked)
			if _, err := db.Table(tableTelegramLinks).WhereEq("user_id", userKeyValue(auth.ID(actx))).
				Update(actx, db.Values{"types": string(raw), "updated_at": now(actx)}); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "profile.actions.saved")), nil
		})
	test := s.Action("telegram_test").Label(t("profile.telegram.test")).Outlined().
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			return c.telegramTest(actx)
		})
	disconnect := s.Action("telegram_disconnect").Label(t("profile.telegram.disconnect")).Color(admin.ColorDanger).Outlined().
		Confirm(t("profile.telegram.disconnect_title"), t("profile.telegram.disconnect_confirm")).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			if _, err := db.Table(tableTelegramLinks).WhereEq("user_id", userKeyValue(auth.ID(actx))).
				Update(actx, db.Values{"chat_id": nil, "blocked_at": nil, "updated_at": now(actx)}); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "profile.telegram.disconnected")).Redirect(c.cfg.AdminPath + "/profile?tab[profile]=telegram"), nil
		})

	return tab.Children(s.Stack(status, types, s.Flex(test, disconnect))), nil
}

// telegramTest sends the admin's own chat a test message.
func (c *CMS) telegramTest(actx *admin.ActionCtx) (admin.Outcome, error) {
	link, err := telegramLinkOf(actx, auth.ID(actx))
	if err != nil {
		return nil, err
	}
	settings, err := c.store.settingsMap(actx)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(secret(actx, settings, settingBotToken))
	if !link.linked() || token == "" {
		return admin.NewEffects().Notify(tr(actx.Ctx, "profile.telegram.not_configured"), "error"), nil
	}
	site := strings.TrimSpace(asString(settings["site.name"]))
	if site == "" {
		site = c.baseURL()
	}
	err = telegramText(actx, token, *link.ChatID, tr(actx.Ctx, "profile.telegram.test_message", "site", html.EscapeString(site)))
	var refused *telegramError
	if errors.As(err, &refused) && refused.unreachable() {
		blockTelegram(actx, *link.ChatID)
	}
	if err != nil {
		return admin.NewEffects().Notify(tr(actx.Ctx, "profile.telegram.test_failed", "reason", err.Error()), "error"), nil
	}

	return admin.NewEffects().Notify(tr(actx.Ctx, "profile.telegram.test_sent")), nil
}
