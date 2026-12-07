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

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/crypt"
	"go.laravel.com/httpclient"
	"go.laravel.com/notification"
	"go.laravel.com/view"
)

// notificationChannels are the channels the cms adds to laravel-go's mail
// one: telegram and the bell.
func notificationChannels() []notification.Channel {
	return []notification.Channel{
		notification.NewChannel("telegram", TelegramNotifiable.TelegramChat, sendTelegram),
		notification.NewChannel("bell", BellNotifiable.BellUserID, sendBell),
	}
}

// ChannelError is a telegram or bell delivery that failed: the message the
// submissions inbox shows.
type ChannelError struct {
	Channel string
	Err     error
}

// Error implements error.
func (e *ChannelError) Error() string {
	if e.Channel == "bell" {
		return "Bell notification failed: " + e.Err.Error()
	}

	return "Telegram delivery failed: " + e.Err.Error()
}

// Unwrap returns the underlying delivery error.
func (e *ChannelError) Unwrap() error { return e.Err }

// shortText is a short form's text: Body, else its view rendered with Data.
func shortText(ctx context.Context, m Short) (string, error) {
	if m.View == "" {
		return m.Body, nil
	}
	out, err := view.Render(ctx, m.View, m.Data)
	if err != nil {
		return "", fmt.Errorf("Couldn't render the notification: %w", err)
	}

	return strings.TrimSpace(string(out)), nil
}

// sendTelegram is one Bot API message, with the
// notifications.telegram.bot_token secret.
func sendTelegram(ctx context.Context, chat string, m TelegramMessage) error {
	fail := func(err error) error { return &ChannelError{"telegram", err} }
	text, err := shortText(ctx, m.Short)
	if err != nil {
		return fail(err)
	}
	settings, err := From(ctx).store.settingsMap(ctx)
	if err != nil {
		return fail(err)
	}
	token := strings.TrimSpace(secret(ctx, settings, "notifications.telegram.bot_token"))
	if token == "" {
		return fail(errors.New("Telegram notifications are enabled but the bot token is not configured."))
	}
	res, err := httpclient.JSON(map[string]any{
		"chat_id": chat, "text": text, "parse_mode": "HTML", "disable_web_page_preview": true,
	}).Timeout(5*time.Second).Post(ctx, "https://api.telegram.org/bot"+token+"/sendMessage")
	if err != nil {
		return fail(fmt.Errorf("chat %s: Could not reach Telegram.", chat))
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

	return fail(fmt.Errorf("chat %s: Telegram API error (sendMessage): %s", chat, answer.Description))
}

// sendBell is an entry in the admin header's bell: a row of Laravel's
// notifications table for the admin, through the panel's store.
func sendBell(ctx context.Context, user string, m BellMessage) error {
	text, err := shortText(ctx, m.Short)
	if err != nil {
		return &ChannelError{"bell", err}
	}
	// The short form is Telegram HTML, which repeats the title and prints
	// the link; the bell shows both already, so those lines are dropped.
	title := strings.TrimSpace(m.Title)
	url := ""
	if m.Action != nil {
		url = m.Action.URL
	}
	var lines []string
	for _, line := range strings.Split(htmlToText(text), "\n") {
		if line = strings.TrimSpace(line); line != "" && line != title && line != url {
			lines = append(lines, line)
		}
	}
	data := admin.NotificationData{Title: title, Body: strings.Join(lines, "\n")}
	if data.Title == "" {
		data.Title, data.Body = data.Body, ""
	}
	if url != "" {
		label := m.Action.Label
		if label == "" {
			label = lang.T(From(ctx).uiDefault(), "notifications.bell.open")
		}
		data.Actions = []admin.NotificationLink{{Label: label, URL: url}}
	}
	if err := From(ctx).bell().Send(ctx, []any{BellUser{ID: user}}, data); err != nil {
		return &ChannelError{"bell", err}
	}

	return nil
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
