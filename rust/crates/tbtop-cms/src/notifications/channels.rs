//! The built-in channels: `mail`, `telegram` and `bell`.

use laravel::http::client;
use laravel::mail::{self, Message};
use laravel::time::ToSpan;
use serde_json::{Value, json};

use super::{BellTo, Channel, ChannelContext, Format, Recipient, Rendered};
use crate::store::BellRow;

/// Mail through the app's mailer (`MAIL_MAILER`), as HTML.
pub struct MailChannel;

impl Channel for MailChannel {
    fn label(&self) -> &str {
        "Email"
    }

    fn format(&self) -> Format {
        Format::Html
    }

    fn supports(&self, to: &Recipient) -> bool {
        to.email.is_some()
    }

    async fn send(&self, message: &Rendered, to: &Recipient, _ctx: &ChannelContext<'_>) -> Result<(), String> {
        let email = to.email.clone().unwrap_or_default();
        let message = Message::new().subject(message.subject.clone()).html(message.body.clone());
        mail::to(email).send(message).await.map(|_| ()).map_err(|e| e.to_string())
    }
}

/// One Bot API message per chat id, with the `notifications.telegram.bot_token` secret.
pub struct TelegramChannel;

impl Channel for TelegramChannel {
    fn label(&self) -> &str {
        "Telegram"
    }

    fn format(&self) -> Format {
        Format::Short
    }

    fn supports(&self, to: &Recipient) -> bool {
        to.chat_id.is_some()
    }

    async fn send(&self, message: &Rendered, to: &Recipient, ctx: &ChannelContext<'_>) -> Result<(), String> {
        let Some(token) = ctx.secret("notifications.telegram.bot_token").filter(|t| !t.trim().is_empty()) else {
            return Err("Telegram notifications are enabled but the bot token is not configured.".into());
        };
        let chat = to.chat_id.clone().unwrap_or_default();
        let body = json!({
            "chat_id": chat,
            "text": message.body,
            "parse_mode": "HTML",
            "disable_web_page_preview": true,
        });
        let response = client::post(format!("https://api.telegram.org/bot{token}/sendMessage"))
            .json(body)
            .timeout(5.seconds())
            .send()
            .await
            .map_err(|_| format!("chat {chat}: Could not reach Telegram."))?;
        let answer: Value = response.json().unwrap_or(Value::Null);
        if answer.get("ok") == Some(&Value::Bool(true)) {
            return Ok(());
        }
        let description = answer
            .get("description")
            .and_then(Value::as_str)
            .map_or_else(|| format!("HTTP {}", response.status().as_u16()), str::to_string);
        Err(format!("chat {chat}: Telegram API error (sendMessage): {description}"))
    }
}

/// An entry in the admin header's bell, read through [`BellStore`](super::BellStore).
pub struct BellChannel;

impl Channel for BellChannel {
    fn label(&self) -> &str {
        "Bell"
    }

    fn format(&self) -> Format {
        Format::Short
    }

    fn supports(&self, to: &Recipient) -> bool {
        to.bell.is_some()
    }

    async fn send(&self, message: &Rendered, to: &Recipient, ctx: &ChannelContext<'_>) -> Result<(), String> {
        // The Short template is Telegram HTML, which repeats the title and prints the link;
        // the bell shows both already, so those lines are dropped.
        let subject = message.subject.trim().to_string();
        let url = message.action.as_ref().map(|a| a.url.as_str()).unwrap_or_default();
        let body: Vec<String> = plain_text(&message.body)
            .lines()
            .map(str::trim)
            .filter(|line| !line.is_empty() && *line != subject && *line != url)
            .map(str::to_string)
            .collect();
        let (title, body) = if subject.is_empty() { (body.join("\n"), None) } else { (subject, Some(body.join("\n"))) };
        let actions = match &message.action {
            Some(action) if !action.url.is_empty() => json!([{ "label": action.label, "url": action.url }]),
            _ => json!([]),
        };
        let row = BellRow {
            id: laravel::str::uuid().to_string(),
            user_id: match &to.bell {
                Some(BellTo::User(id)) => Some(id.clone()),
                _ => None,
            },
            title,
            body: body.filter(|b| !b.is_empty()),
            actions,
            ..BellRow::default()
        };
        ctx.site.store.push_bell(&row, ctx.now).await.map_err(|e| e.to_string())
    }
}

/// Tags stripped, the entities a template escapes decoded.
fn plain_text(html: &str) -> String {
    let mut out = String::with_capacity(html.len());
    let mut in_tag = false;
    for c in html.chars() {
        match c {
            '<' => in_tag = true,
            '>' if in_tag => in_tag = false,
            _ if !in_tag => out.push(c),
            _ => {}
        }
    }
    out.replace("&lt;", "<")
        .replace("&gt;", ">")
        .replace("&quot;", "\"")
        .replace("&#039;", "'")
        .replace("&amp;", "&")
        .trim()
        .to_string()
}
