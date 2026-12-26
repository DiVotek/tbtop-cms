//! [`Site::notify`]: render and deliver one notification to every recipient on every enabled
//! channel, logging each delivery. A port of PHP `Notifications::send`.

use serde_json::Value;

use super::{ChannelContext, Recipient};
use crate::settings::SettingsMap;
use crate::site::{Site, SiteError};
use crate::store::NotificationLogRow;

/// One (recipient, channel) delivery this send attempted.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Delivery {
    pub channel: String,
    pub recipient: String,
    /// `None` when it went out.
    pub error: Option<String>,
    pub stage: DeliveryStage,
}

impl Delivery {
    pub fn failed(&self) -> bool {
        self.error.is_some()
    }
}

/// Where a failed delivery failed: rendering its template, or the channel's send.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum DeliveryStage {
    Render,
    Send,
}

impl Site {
    /// Sends notification `type_key` with `payload`. Synchronous by design: the result is
    /// exactly the deliveries this call made, which a caller judges its own state by (the
    /// shared log cannot tell one caller's rows from another's). A failing pair never stops
    /// the others.
    pub async fn notify(
        &self,
        type_key: &str,
        payload: &Value,
        recipients: &[Recipient],
        now: i64,
    ) -> Result<Vec<Delivery>, SiteError> {
        let Some(kind) = self.registries.notification_types.get(type_key) else {
            return Err(SiteError::Notification(format!("unknown notification type [{type_key}]")));
        };
        let settings = self.settings_map().await?;
        let channels = enabled_channels(type_key, kind.default_channels(), &settings);
        let ctx = ChannelContext { site: self, settings: &settings, now };
        let mut deliveries = Vec::new();
        for to in recipients.iter().filter(|to| kind.audiences().contains(&to.audience)) {
            for key in &channels {
                let Some(channel) = self.registries.channels.get(key).filter(|c| c.supports(to)) else { continue };
                let (rendered, stage) = match kind.render(payload, channel.format(), &to.locale) {
                    Ok(None) => continue,
                    Ok(Some(rendered)) => (Ok(rendered), DeliveryStage::Send),
                    Err(e) => (Err(e), DeliveryStage::Render),
                };
                let log = NotificationLogRow {
                    notification_type: type_key.to_string(),
                    channel: key.clone(),
                    audience: to.audience.as_str().into(),
                    recipient: to.address(key),
                    locale: to.locale.clone(),
                    status: "pending".into(),
                    ..NotificationLogRow::default()
                };
                let log_id = self.store.insert_notification_log(&log, now).await?;
                let error = match &rendered {
                    Ok(message) => channel.send(message, to, &ctx).await.err(),
                    Err(e) => Some(e.clone()),
                };
                if let Some(e) = &error {
                    tracing::error!(r#type = type_key, channel = %key, error = %e, "notifications.delivery_failed");
                }
                self.store.finish_notification_log(log_id, error.as_deref(), now).await?;
                deliveries.push(Delivery { channel: key.clone(), recipient: log.recipient, error, stage });
            }
        }
        Ok(deliveries)
    }

    /// The channels `type_key` goes out on: the `notifications.{type}.channels` setting, else
    /// the type's default.
    pub async fn enabled_channels(&self, type_key: &str) -> Result<Vec<String>, SiteError> {
        let defaults =
            self.registries.notification_types.get(type_key).map(|t| t.default_channels()).unwrap_or_default();
        Ok(enabled_channels(type_key, defaults, &self.settings_map().await?))
    }
}

fn enabled_channels(type_key: &str, defaults: Vec<String>, settings: &SettingsMap) -> Vec<String> {
    match settings.get(&format!("notifications.{type_key}.channels")) {
        Some(Value::Array(keys)) => keys.iter().filter_map(Value::as_str).map(str::to_string).collect(),
        _ => defaults,
    }
}
