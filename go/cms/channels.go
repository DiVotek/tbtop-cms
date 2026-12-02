package cms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/mail"
	"go.laravel.com/str"
)

// MailChannel is mail through the app's mailer (MAIL_MAILER), as HTML.
type MailChannel struct{}

func (MailChannel) Key() string                { return "mail" }
func (MailChannel) Label() string              { return "Email" }
func (MailChannel) Format() Format             { return FormatHTML }
func (MailChannel) Supports(to Recipient) bool { return to.Email != "" }
func (MailChannel) Send(cc *ChannelContext, m Rendered, to Recipient) error {
	return mail.To(mail.Addr(to.Email)).Send(cc, mail.Message{Subject: m.Subject, HTML: m.Body})
}

// TelegramChannel is one Bot API message per chat id, with the
// notifications.telegram.bot_token secret.
type TelegramChannel struct{}

func (TelegramChannel) Key() string                { return "telegram" }
func (TelegramChannel) Label() string              { return "Telegram" }
func (TelegramChannel) Format() Format             { return FormatShort }
func (TelegramChannel) Supports(to Recipient) bool { return to.ChatID != "" }
func (TelegramChannel) Send(cc *ChannelContext, m Rendered, to Recipient) error {
	token := strings.TrimSpace(cc.Secret("notifications.telegram.bot_token"))
	if token == "" {
		return errors.New("Telegram notifications are enabled but the bot token is not configured.")
	}
	res, err := httpclient.JSON(map[string]any{
		"chat_id": to.ChatID, "text": m.Body, "parse_mode": "HTML", "disable_web_page_preview": true,
	}).Timeout(5*time.Second).Post(cc, "https://api.telegram.org/bot"+token+"/sendMessage")
	if err != nil {
		return fmt.Errorf("chat %s: Could not reach Telegram.", to.ChatID)
	}
	var answer struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal([]byte(res.Text()), &answer)
	if answer.OK {
		return nil
	}
	if answer.Description == "" {
		answer.Description = fmt.Sprintf("HTTP %d", res.Status)
	}

	return fmt.Errorf("chat %s: Telegram API error (sendMessage): %s", to.ChatID, answer.Description)
}

// BellChannel is an entry in the admin header's bell ([BellStore]).
type BellChannel struct{}

func (BellChannel) Key() string                { return "bell" }
func (BellChannel) Label() string              { return "Bell" }
func (BellChannel) Format() Format             { return FormatShort }
func (BellChannel) Supports(to Recipient) bool { return to.Bell != "" }
func (BellChannel) Send(cc *ChannelContext, m Rendered, to Recipient) error {
	// The short template is Telegram HTML, which repeats the title and prints
	// the link; the bell shows both already, so those lines are dropped.
	subject := strings.TrimSpace(m.Subject)
	url := ""
	if m.Action != nil {
		url = m.Action.URL
	}
	var lines []string
	for _, line := range strings.Split(htmlToText(m.Body), "\n") {
		if line = strings.TrimSpace(line); line != "" && line != subject && line != url {
			lines = append(lines, line)
		}
	}
	title, body := subject, strings.Join(lines, "\n")
	if title == "" {
		title, body = body, ""
	}
	actions := []map[string]string{}
	if m.Action != nil && m.Action.URL != "" {
		actions = append(actions, map[string]string{"label": m.Action.Label, "url": m.Action.URL})
	}
	var user any
	if to.Bell != BellPanel {
		user = to.Bell
	}

	return cc.c.store.pushBell(cc, user, title, body, actions)
}

// htmlToText is html with its tags stripped and the escaped entities decoded.
func htmlToText(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>' && inTag:
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}

	return strings.TrimSpace(html.UnescapeString(b.String()))
}

// secret is a secret setting, decrypted with the app key; "" when unset or
// unreadable.
func secret(ctx context.Context, settings map[string]any, key string) string {
	stored, _ := settings[key].(string)
	if stored == "" {
		return ""
	}
	plain, err := crypt.DecryptString(ctx, stored)
	if err != nil {
		slog.WarnContext(ctx, "settings.secret_unreadable", "key", key, "error", err)

		return ""
	}

	return plain
}

func (store) openNotificationLog(ctx context.Context, typeKey, channel string, to Recipient, address string) (int64, error) {
	at := now(ctx)

	return db.Table(tableNotifyLog).InsertGetID(ctx, db.Values{
		"type": typeKey, "channel": channel, "audience": to.Audience, "recipient": address,
		"locale": to.Locale, "status": "pending", "created_at": at, "updated_at": at,
	})
}

// closeNotificationLog ends a log row: sent, or failed with message.
func (store) closeNotificationLog(ctx context.Context, id int64, message string) error {
	at := now(ctx)
	values := db.Values{"status": "sent", "sent_at": at, "updated_at": at}
	if message != "" {
		values = db.Values{"status": "failed", "error": message, "updated_at": at}
	}
	_, err := db.Table(tableNotifyLog).WhereEq("id", id).Update(ctx, values)

	return err
}

func (store) pushBell(ctx context.Context, user any, title, body string, actions any) error {
	encoded, err := marshal(actions)
	if err != nil {
		return err
	}
	at := now(ctx)
	var text any
	if body != "" {
		text = body
	}

	return db.Table(tableBell).Insert(ctx, db.Values{
		"id": str.UUID(), "user_id": user, "title": title, "body": text, "actions": string(encoded),
		"created_at": at, "updated_at": at,
	})
}
