package cms

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/schema"
	"go.laravel.com/web"
)

/* An admin's own Telegram: the site's bot (Settings → Notifications) sends
each admin who linked a chat the notification types they picked in their
profile. Linking: the profile's button opens t.me/<bot>?start=<token>, a
single-use token that lives an hour; Telegram posts the /start to the
webhook, which ties the private chat to the token's admin (a chat belongs to
one admin: linking it elsewhere takes it over). /stop or the profile's button
unlinks; deleting the user drops the row. A chat Telegram calls unreachable
(the bot blocked, the account gone) is marked blocked and skipped until it
writes to the bot again.

The chats on Settings → Notifications stay, for groups: they get a type
while its Telegram box is ticked there, whatever the admins picked. */

const (
	tableTelegramLinks  = "tbtop_telegram_links"
	telegramWebhookPath = "/_cms/telegram/webhook"
	telegramLinkTTL     = time.Hour

	settingBotToken      = "notifications.telegram.bot_token"
	settingBotUsername   = "notifications.telegram.bot_username"
	settingWebhookSecret = "notifications.telegram.webhook_secret"
)

// telegramLink is a tbtop_telegram_links row.
type telegramLink struct {
	UserID        string     `db:"user_id"`
	ChatID        *string    `db:"chat_id"`
	Types         *string    `db:"types"`
	LinkToken     *string    `db:"link_token"`
	LinkExpiresAt *time.Time `db:"link_expires_at"`
	BlockedAt     *time.Time `db:"blocked_at"`
}

var telegramLinkColumns = []string{"user_id", "chat_id", "types", "link_token", "link_expires_at", "blocked_at"}

// createTelegramLinks: an admin's own chat, the types they get there and the
// pending link token. The row goes with its user.
func createTelegramLinks(ctx context.Context, key UserKey, users string) error {
	return createIfMissing(ctx, tableTelegramLinks, func(t *schema.Blueprint) {
		t.ID()
		userKeyColumn(t, key, "user_id").Unique()
		t.Foreign("user_id").References(users, "id").CascadeOnDelete()
		t.String("chat_id").Nullable().Unique()
		t.JSON("types").Nullable()
		t.String("link_token").Nullable().Unique()
		t.Timestamp("link_expires_at").Nullable()
		t.Timestamp("blocked_at").Nullable()
		t.Timestamps()
	})
}

func telegramLinkOf(ctx context.Context, userID string) (*telegramLink, error) {
	return firstRow[telegramLink](ctx, db.Table(tableTelegramLinks).Select(telegramLinkColumns...).WhereEq("user_id", userKeyValue(userID)))
}

// linked is whether the row has a chat.
func (l *telegramLink) linked() bool { return l != nil && l.ChatID != nil && *l.ChatID != "" }

// staffTypeKeys are the types an admin may pick for their chat: the ones that
// reach the team's bell by default (a buyer's own mail, such as a review
// request, does not).
func (c *CMS) staffTypeKeys() []string {
	var keys []string
	for _, key := range c.typeKeys {
		if slices.Contains(typeDefaultChannels(c.notificationTypes[key]), "bell") {
			keys = append(keys, key)
		}
	}

	return keys
}

// types are the types the admin picked; never picked, every staff type.
func (c *CMS) linkTypes(l *telegramLink) []string {
	if l == nil || l.Types == nil {
		return c.staffTypeKeys()
	}
	var picked []string
	_ = json.Unmarshal([]byte(*l.Types), &picked)

	return picked
}

// telegramStaff are the admins' own chats, linked and not blocked, each in its
// admin's UI locale.
func (c *CMS) telegramStaff(ctx context.Context) ([]Recipient, error) {
	links, err := db.Table(tableTelegramLinks).Select(telegramLinkColumns...).WhereNotNull("chat_id").WhereNull("blocked_at").Get[telegramLink](ctx)
	if err != nil || len(links) == 0 {
		return nil, err
	}
	admins, err := c.admins(ctx)
	if err != nil {
		return nil, err
	}
	var out []Recipient
	for _, a := range admins {
		for _, l := range links {
			if l.UserID == a.ID && l.linked() {
				out = append(out, Recipient{Audience: AudienceStaff, Locale: a.Locale, ChatID: *l.ChatID, TelegramUser: a.ID})
			}
		}
	}

	return out, nil
}

// telegramWanted are the admins (by id) whose own chat gets typeKey.
func (c *CMS) telegramWanted(ctx context.Context, typeKey string) (map[string]bool, error) {
	links, err := db.Table(tableTelegramLinks).Select(telegramLinkColumns...).WhereNotNull("chat_id").WhereNull("blocked_at").Get[telegramLink](ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for i := range links {
		if slices.Contains(c.linkTypes(&links[i]), typeKey) {
			out[links[i].UserID] = true
		}
	}

	return out, nil
}

// channelsFor are typeKey's channels: the setting's, plus telegram while an
// admin picked the type for their own chat.
func (c *CMS) channelsFor(ctx context.Context, typeKey string, settings map[string]any) ([]string, error) {
	var defaults []string
	if t, ok := c.notificationTypes[typeKey]; ok {
		defaults = typeDefaultChannels(t)
	}
	enabled := enabledChannels(typeKey, defaults, settings)
	if slices.Contains(enabled, "telegram") {
		return enabled, nil
	}
	wanted, err := c.telegramWanted(ctx, typeKey)
	if err != nil || len(wanted) == 0 {
		return enabled, err
	}

	return append(slices.Clone(enabled), "telegram"), nil
}

// routeTelegram keeps each recipient's chat only where typeKey goes to it: an
// admin's own chat when they picked the type, any other chat (a group) when
// the type's Telegram box is ticked. A recipient left with no route is dropped.
func (c *CMS) routeTelegram(ctx context.Context, typeKey string, to []Recipient) ([]Recipient, error) {
	if !slices.ContainsFunc(to, func(r Recipient) bool { return r.ChatID != "" }) {
		return to, nil
	}
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	var defaults []string
	if t, ok := c.notificationTypes[typeKey]; ok {
		defaults = typeDefaultChannels(t)
	}
	groups := slices.Contains(enabledChannels(typeKey, defaults, settings), "telegram")
	wanted, err := c.telegramWanted(ctx, typeKey)
	if err != nil {
		return nil, err
	}
	out := make([]Recipient, 0, len(to))
	for _, r := range to {
		if r.ChatID != "" && ((r.TelegramUser != "" && !wanted[r.TelegramUser]) || (r.TelegramUser == "" && !groups)) {
			r.ChatID = ""
			if r.Email == "" && r.Bell == "" {
				continue
			}
		}
		out = append(out, r)
	}

	return out, nil
}

// telegramError is a Bot API call Telegram refused.
type telegramError struct {
	Method      string
	Code        int
	Description string
}

func (e *telegramError) Error() string {
	return fmt.Sprintf("Telegram API error (%s): %s", e.Method, e.Description)
}

// unreachable is whether the chat cannot get messages: the bot blocked or
// kicked, the account deactivated, the chat gone.
func (e *telegramError) unreachable() bool {
	d := strings.ToLower(e.Description)

	return e.Code == 403 || strings.Contains(d, "chat not found") || strings.Contains(d, "user is deactivated")
}

// errTelegramUnreachable is a failed request: Telegram never answered.
var errTelegramUnreachable = errors.New("Could not reach Telegram.")

// telegramCall is one Bot API method; out takes its result.
func telegramCall(ctx context.Context, token, method string, body map[string]any, out any) error {
	res, err := httpclient.JSON(body).Timeout(5*time.Second).Post(ctx, "https://api.telegram.org/bot"+token+"/"+method)
	if err != nil {
		return errTelegramUnreachable
	}
	var answer struct {
		OK          bool            `json:"ok"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
	}
	_ = json.Unmarshal([]byte(res.Text()), &answer)
	if answer.OK {
		if out != nil && len(answer.Result) > 0 {
			return json.Unmarshal(answer.Result, out)
		}

		return nil
	}
	if answer.Description == "" {
		answer.Description = fmt.Sprintf("HTTP %d", res.Status)
	}
	if answer.ErrorCode == 0 {
		answer.ErrorCode = res.Status
	}

	return &telegramError{Method: method, Code: answer.ErrorCode, Description: answer.Description}
}

// telegramText sends text (Telegram HTML) to chat.
func telegramText(ctx context.Context, token, chat, text string) error {
	return telegramCall(ctx, token, "sendMessage", map[string]any{
		"chat_id": chat, "text": text, "parse_mode": "HTML", "disable_web_page_preview": true,
	}, nil)
}

// blockTelegram marks an admin's chat unreachable; a group's is not stored.
func blockTelegram(ctx context.Context, chat string) {
	if _, err := db.Table(tableTelegramLinks).WhereEq("chat_id", chat).WhereNull("blocked_at").
		Update(ctx, db.Values{"blocked_at": now(ctx), "updated_at": now(ctx)}); err != nil {
		report(ctx, err, "marking a Telegram chat blocked")
	}
}

// connectBot answers the saved bot token: its username for the profile's
// link, and the webhook, registered with a fresh secret. "" when it went
// through, else why not (Telegram's own answer: an http site, a wrong token).
// No token clears both.
func (c *CMS) connectBot(ctx context.Context) (string, error) {
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(secret(ctx, settings, settingBotToken))
	if token == "" {
		return "", c.store.forgetSettings(ctx, []string{settingBotUsername, settingWebhookSecret})
	}
	var me struct {
		Username string `json:"username"`
	}
	if err := telegramCall(ctx, token, "getMe", map[string]any{}, &me); err != nil {
		return err.Error(), nil
	}
	values := map[string]any{settingBotUsername: me.Username}
	key := make([]byte, 24)
	_, _ = rand.Read(key)
	plain := hex.EncodeToString(key)
	note := ""
	if err := telegramCall(ctx, token, "setWebhook", map[string]any{
		"url": c.baseURL() + telegramWebhookPath, "secret_token": plain, "allowed_updates": []string{"message"},
	}, nil); err != nil {
		note = err.Error()
	} else {
		sealed, err := crypt.EncryptString(ctx, plain)
		if err != nil {
			return "", err
		}
		values[settingWebhookSecret] = sealed
	}

	return note, c.store.saveSettings(ctx, values)
}

// telegramUpdate is the part of a Bot API update the webhook reads.
type telegramUpdate struct {
	Message *struct {
		Text string `json:"text"`
		Chat struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
	} `json:"message"`
}

// telegramWebhook takes the bot's updates: /start <token> links the chat,
// /stop unlinks it, anything else says what the bot is for.
func (c *CMS) telegramWebhook(r *web.Request) *web.Response {
	settings, err := c.store.settingsMap(r)
	if err != nil {
		return web.Fail(err)
	}
	want := secret(r, settings, settingWebhookSecret)
	got := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
	if want == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return web.JSON(map[string]any{"ok": false}).WithStatus(403)
	}
	ok := web.JSON(map[string]any{"ok": true})
	var u telegramUpdate
	if err := r.JSONInto(&u); err != nil || u.Message == nil || u.Message.Chat.Type != "private" {
		return ok
	}
	chat := strconv.FormatInt(u.Message.Chat.ID, 10)
	if _, err := db.Table(tableTelegramLinks).WhereEq("chat_id", chat).WhereNotNull("blocked_at").
		Update(r, db.Values{"blocked_at": nil, "updated_at": now(r)}); err != nil {
		report(r, err, "unblocking a Telegram chat")
	}
	command, arg, _ := strings.Cut(strings.TrimSpace(u.Message.Text), " ")
	command, _, _ = strings.Cut(command, "@")
	var reply string
	switch command {
	case "/start":
		reply, err = c.linkTelegram(r, chat, strings.TrimSpace(arg), settings)
	case "/stop":
		reply, err = c.unlinkTelegramChat(r, chat)
	default:
		reply, err = c.telegramHelp(r, chat)
	}
	if err != nil {
		report(r, err, "answering a Telegram update")

		return ok
	}
	if token := strings.TrimSpace(secret(r, settings, settingBotToken)); token != "" {
		if err := telegramText(r, token, chat, reply); err != nil {
			report(r, err, "replying in Telegram")
		}
	}

	return ok
}

// linkTelegram ties chat to the admin whose link token it brought.
func (c *CMS) linkTelegram(ctx context.Context, chat, token string, settings map[string]any) (string, error) {
	locale := c.uiDefault()
	if token == "" {
		return lang.T(locale, "telegram.bot.start_from_profile"), nil
	}
	userID, err := db.TransactionValue(ctx, func(ctx context.Context) (string, error) {
		l, err := firstRow[telegramLink](ctx, db.Table(tableTelegramLinks).Select(telegramLinkColumns...).
			WhereEq("link_token", token).WhereGt("link_expires_at", now(ctx)))
		if err != nil || l == nil {
			return "", err
		}
		if admin, err := c.IsAdmin(ctx, l.UserID); err != nil || !admin {
			return "", err
		}
		if _, err := db.Table(tableTelegramLinks).WhereEq("chat_id", chat).Where("user_id", "<>", userKeyValue(l.UserID)).
			Update(ctx, db.Values{"chat_id": nil, "updated_at": now(ctx)}); err != nil {
			return "", err
		}
		_, err = db.Table(tableTelegramLinks).WhereEq("user_id", userKeyValue(l.UserID)).Update(ctx, db.Values{
			"chat_id": chat, "link_token": nil, "link_expires_at": nil, "blocked_at": nil, "updated_at": now(ctx),
		})

		return l.UserID, err
	})
	if err != nil {
		return "", err
	}
	if userID == "" {
		return lang.T(locale, "telegram.bot.link_expired"), nil
	}
	if p, err := c.store.adminProfile(ctx, userID); err == nil && p != nil {
		locale = c.adminLocale(p.Locale)
	}
	site := strings.TrimSpace(asString(settings["site.name"]))
	if site == "" {
		site = c.baseURL()
	}

	return lang.With(locale, "telegram.bot.linked", "site", site), nil
}

// unlinkTelegramChat forgets chat.
func (c *CMS) unlinkTelegramChat(ctx context.Context, chat string) (string, error) {
	_, err := db.Table(tableTelegramLinks).WhereEq("chat_id", chat).Update(ctx, db.Values{"chat_id": nil, "blocked_at": nil, "updated_at": now(ctx)})

	return lang.T(c.uiDefault(), "telegram.bot.unlinked"), err
}

// telegramHelp says what the bot does, for a linked chat or a stranger.
func (c *CMS) telegramHelp(ctx context.Context, chat string) (string, error) {
	linked, err := db.Table(tableTelegramLinks).WhereEq("chat_id", chat).Exists(ctx)
	if err != nil {
		return "", err
	}
	if linked {
		return lang.T(c.uiDefault(), "telegram.bot.help_linked"), nil
	}

	return lang.T(c.uiDefault(), "telegram.bot.start_from_profile"), nil
}

// telegramStartToken is userID's link token, a new one when there is none or
// it is about to expire.
func (c *CMS) telegramStartToken(ctx context.Context, userID string, l *telegramLink) (string, error) {
	if l != nil && l.LinkToken != nil && l.LinkExpiresAt != nil && l.LinkExpiresAt.After(now(ctx).Add(10*time.Minute)) {
		return *l.LinkToken, nil
	}
	key := make([]byte, 16)
	_, _ = rand.Read(key)
	token := hex.EncodeToString(key)
	values := db.Values{"link_token": token, "link_expires_at": now(ctx).Add(telegramLinkTTL), "updated_at": now(ctx)}
	if l == nil {
		values["user_id"] = userKeyValue(userID)
		values["created_at"] = now(ctx)

		return token, db.Table(tableTelegramLinks).Insert(ctx, values)
	}
	_, err := db.Table(tableTelegramLinks).WhereEq("user_id", userKeyValue(userID)).Update(ctx, values)

	return token, err
}
