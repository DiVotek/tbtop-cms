package cms

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/db"
)

// notificationsTab is the profile's Notifications tab: for each staff type,
// the channels that reach the admin (their bell, their account's mail, their
// own Telegram chat). The record shows the site's defaults for a type they
// never saved; a type about a section they may not open is left out.
func (c *CMS) notificationsTab(s *admin.S, ctx *admin.PageCtx) (*admin.TabSpec, error) {
	t := func(key string) string { return tr(ctx.Ctx, key) }
	tab := s.Tab(t("profile.sections.notifications")).Name("notifications")
	keys := slices.DeleteFunc(c.staffTypeKeys(), func(key string) bool {
		ability := c.typeAbility(key)

		return c.cfg.Roles && ability != "" && !allows(ctx.Ctx, ability)
	})
	if len(keys) == 0 {
		return nil, nil
	}
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	picks, err := c.ownPicks(ctx, auth.ID(ctx))
	if err != nil {
		return nil, err
	}
	var options []admin.Choice
	for _, key := range adminChannelKeys {
		options = append(options, admin.Opt(key, tr(ctx.Ctx, "notifications.channels."+key)))
	}
	record := map[string]any{}
	fields := []admin.Node{s.DisplayText(t("profile.notifications.intro"))}
	for _, key := range keys {
		field := channelsField(key)
		record[field] = c.adminChannels(picks, key, settings)
		fields = append(fields, s.CheckboxList(field).Label(c.notificationTypes[key].Label(ctx, ui(ctx.Ctx))).Options(options...))
	}
	fields = append(fields, s.DisplayText(t("profile.notifications.telegram_hint")),
		s.Flex(s.Spacer(), s.Action("save_notifications").Label(t("tbtop-admin::action.save")).Color(admin.ColorPrimary).Submit()).Justify("end"))
	form := s.Form("notifications", fields...).Record(record).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			userID := auth.ID(actx)
			picks, err := c.ownPicks(actx, userID)
			if err != nil {
				return nil, err
			}
			for _, key := range keys {
				v, sent := in[channelsField(key)]
				if !sent {
					continue
				}
				picked := []string{}
				for _, ch := range listSetting(v) {
					if slices.Contains(adminChannelKeys, ch) && !slices.Contains(picked, ch) {
						picked = append(picked, ch)
					}
				}
				picks[key] = picked
			}
			raw, err := json.Marshal(picks)
			if err != nil {
				return nil, err
			}
			if err := c.store.updateProfile(actx, userID, db.Values{"notifications": string(raw)}); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "tbtop-admin::entity.update.success")), nil
		})

	return tab.Children(form), nil
}

// ownPicks are the admin's saved picks.
func (c *CMS) ownPicks(ctx context.Context, userID string) (channelPicks, error) {
	raw, err := db.Table(tableProfiles).WhereEq("user_id", userKeyValue(userID)).Limit(1).Pluck[*string](ctx, "notifications")
	if err != nil || len(raw) == 0 {
		return channelPicks{}, err
	}

	return parsePicks(raw[0]), nil
}
