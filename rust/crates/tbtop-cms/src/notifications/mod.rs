//! Notifications: a type renders its payload per [`Format`], a channel delivers what it
//! rendered to a [`Recipient`]. A port of PHP `Notifications`, `TypeDefinition` and `Channel`.
//!
//! The cms registers the `mail`, `telegram` and `bell` channels and the `form.submission` type;
//! a host adds its own to [`Registries::notification_types`](crate::Registries) and
//! [`Registries::channels`](crate::Registries), then calls [`Site::notify`](crate::Site::notify).
//! Which channels a type uses is the `notifications.{type}.channels` setting, else the type's
//! default.
//!
//! Not ported: templates edited in the admin (the built-in ones are Rust functions), the
//! merchant's own SMTP settings (mail goes through the app's mailer) and the Telegram invite flow.

mod bell;
mod channels;
mod send;

use std::future::Future;

use serde_json::Value;

use crate::BoxFuture;
use crate::settings::SettingsMap;
use crate::site::Site;

pub use bell::BellStore;
pub use channels::{BellChannel, MailChannel, TelegramChannel};
pub use send::{Delivery, DeliveryStage};

/// The shape a channel consumes: full HTML (mail), plain text, or a short message (chat, bell).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Format {
    Html,
    Text,
    Short,
}

impl Format {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::Html => "html",
            Self::Text => "text",
            Self::Short => "short",
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Audience {
    Customer,
    Staff,
}

impl Audience {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::Customer => "customer",
            Self::Staff => "staff",
        }
    }
}

/// Who a notification is for, with only the addresses it has: a channel's
/// [`supports`](Channel::supports) picks the recipients it can reach.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Recipient {
    pub audience: Audience,
    pub locale: String,
    pub email: Option<String>,
    /// A Telegram chat id.
    pub chat_id: Option<String>,
    pub bell: Option<BellTo>,
}

/// Whose bell an entry goes to.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum BellTo {
    /// Every user of the panel (the panel has no users of its own yet).
    Panel,
    User(String),
}

impl Recipient {
    pub fn new(audience: Audience, locale: impl Into<String>) -> Self {
        Self { audience, locale: locale.into(), email: None, chat_id: None, bell: None }
    }

    pub fn email(mut self, email: impl Into<String>) -> Self {
        self.email = Some(email.into());
        self
    }

    pub fn chat(mut self, chat_id: impl Into<String>) -> Self {
        self.chat_id = Some(chat_id.into());
        self
    }

    pub fn bell(mut self, to: BellTo) -> Self {
        self.bell = Some(to);
        self
    }

    /// What the delivery log calls this recipient on `channel`.
    pub(crate) fn address(&self, channel: &str) -> String {
        let bell = || match &self.bell {
            Some(BellTo::User(id)) => id.clone(),
            Some(BellTo::Panel) => "panel".into(),
            None => String::new(),
        };
        match channel {
            "mail" => self.email.clone().unwrap_or_default(),
            "telegram" => self.chat_id.clone().unwrap_or_default(),
            "bell" => bell(),
            _ => self.email.clone().or_else(|| self.chat_id.clone()).unwrap_or_else(bell),
        }
    }
}

/// A rendered notification.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Rendered {
    pub subject: String,
    pub body: String,
    /// Where the notification points (the bell shows it as a button).
    pub action: Option<Action>,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Action {
    pub label: String,
    pub url: String,
}

/// A kind of notification: what it is called, who may get it, and how it renders.
pub trait NotificationType: Send + Sync + 'static {
    fn label(&self, locale: &str) -> String;

    /// The settings tab it is grouped under: `forms`, `orders`, …
    fn group(&self) -> &str {
        "other"
    }

    fn audiences(&self) -> &[Audience] {
        &[Audience::Staff]
    }

    /// Channels on until the `notifications.{type}.channels` setting says otherwise.
    fn default_channels(&self) -> Vec<String> {
        vec!["bell".into()]
    }

    /// `payload` in `format` for `locale`; `Ok(None)` when the type has no template for it
    /// (that channel is skipped). An error is that delivery's failure.
    fn render(&self, payload: &Value, format: Format, locale: &str) -> Result<Option<Rendered>, String>;
}

/// What a channel may read while it sends.
pub struct ChannelContext<'a> {
    pub site: &'a Site,
    pub settings: &'a SettingsMap,
    pub now: i64,
}

impl ChannelContext<'_> {
    /// A secret setting, decrypted (`None` when unset or unreadable).
    pub fn secret(&self, key: &str) -> Option<String> {
        crate::settings::secret(self.settings, key)
    }
}

/// A way to deliver: mail, a chat, the admin bell, a host's own.
pub trait Channel: Send + Sync + 'static {
    fn label(&self) -> &str;

    /// Which of a type's renderings this channel sends.
    fn format(&self) -> Format;

    /// Whether `to` has the address this channel needs.
    fn supports(&self, to: &Recipient) -> bool;

    /// Delivers `message`; the error text lands in the log and the caller's outcome.
    fn send(
        &self,
        message: &Rendered,
        to: &Recipient,
        ctx: &ChannelContext<'_>,
    ) -> impl Future<Output = Result<(), String>> + Send;
}

/// [`Channel`] as the registry holds it.
pub trait AnyChannel: Send + Sync {
    fn label(&self) -> &str;
    fn format(&self) -> Format;
    fn supports(&self, to: &Recipient) -> bool;
    fn send<'a>(
        &'a self,
        message: &'a Rendered,
        to: &'a Recipient,
        ctx: &'a ChannelContext<'a>,
    ) -> BoxFuture<'a, Result<(), String>>;
}

impl<T: Channel> AnyChannel for T {
    fn label(&self) -> &str {
        Channel::label(self)
    }

    fn format(&self) -> Format {
        Channel::format(self)
    }

    fn supports(&self, to: &Recipient) -> bool {
        Channel::supports(self, to)
    }

    fn send<'a>(
        &'a self,
        message: &'a Rendered,
        to: &'a Recipient,
        ctx: &'a ChannelContext<'a>,
    ) -> BoxFuture<'a, Result<(), String>> {
        Box::pin(Channel::send(self, message, to, ctx))
    }
}
