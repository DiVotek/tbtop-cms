//! `/admin/cms/notification-settings`: which channels each notification type uses, the mail
//! recipients, and the Telegram bot. A port of PHP `NotificationSettingsPage` without the
//! template editor, the SMTP transport (mail goes through the app's mailer), the test sends
//! and the Telegram invite flow.

use serde_json::{Map, Value};
use tbtop_admin::prelude::*;

use super::NAV_GROUP;
use super::form::{SettingsForm, keyed};
use crate::site::Site;

pub struct NotificationSettingsPage {
    pub(in crate::admin) site: Site,
}

/// `form.submission` → `channels_form_submission`.
fn channels_field(type_key: &str) -> String {
    format!("channels_{}", type_key.replace('.', "_"))
}

#[async_trait]
impl Page for NotificationSettingsPage {
    fn path(&self) -> &str {
        "cms/notification-settings"
    }

    fn title(&self) -> &str {
        "Notifications"
    }

    fn nav_group(&self) -> Option<&str> {
        Some(NAV_GROUP)
    }

    fn icon(&self) -> Option<&str> {
        Some("bell")
    }

    fn nav_sort(&self) -> i32 {
        40
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let registries = &self.site.registries;
        let channel_options: Vec<FieldOption> = registries
            .channels
            .keys()
            .into_iter()
            .filter_map(|key| registries.channels.get(&key).map(|c| FieldOption::new(&key, c.label())))
            .collect();
        let mut map = keyed(&[
            ("mail_recipients", "notifications.mail.recipients"),
            ("telegram_bot_token", "notifications.telegram.bot_token"),
            ("telegram_chat_ids", "notifications.telegram.chat_ids"),
        ]);
        let mut defaults = Map::new();
        let mut type_fields = Vec::new();
        for key in registries.notification_types.keys() {
            let Some(kind) = registries.notification_types.get(&key) else { continue };
            let field = channels_field(&key);
            map.push((field.clone(), format!("notifications.{key}.channels")));
            defaults.insert(field.clone(), Value::from(kind.default_channels()));
            type_fields
                .push(s.checkboxlist(field).label(kind.label("en")).options(channel_options.clone()).into_node());
        }
        let types = s.section().title("Delivery channels").variant(SectionVariant::Card).schema(type_fields);
        let mail = s.section().title("Mail").variant(SectionVariant::Card).schema((s
            .tags("mail_recipients")
            .label("Recipients")
            .helper_text("Type an address and press Enter to add it."),));
        let telegram = s.section().title("Telegram").variant(SectionVariant::Card).schema((
            s.password("telegram_bot_token")
                .label("Bot token")
                .rule(Rule::max(255))
                .helper_text("Token from @BotFather. Stored encrypted; leave empty to keep the saved one."),
            s.tags("telegram_chat_ids").label("Chat IDs").helper_text(
                "Type a chat ID and press Enter to add it; a label after # (\"123456789 # Dima\") is kept.",
            ),
        ));
        let secrets = vec!["telegram_bot_token".to_string()];
        let form = SettingsForm { site: self.site.clone(), map, defaults, secrets };
        form.page(s, "notificationSettings", s.stack((types, mail, telegram)).into_node()).await
    }
}
