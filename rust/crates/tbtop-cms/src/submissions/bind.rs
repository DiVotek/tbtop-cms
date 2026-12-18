//! A form block's props learn where to POST. A port of PHP `FormActionBinder`: json-render
//! gives a component only its props, not its element id, so the URL travels in `action`.

use serde_json::Value;

use crate::blocks::ResolvedBlock;
use crate::site::Site;

impl Site {
    /// The submit URL of a block on a page: `{base}/_cms/forms/{locale}/{page}/{block}`.
    pub fn form_action(&self, locale: &str, page_id: i64, block_id: &str) -> String {
        self.absolute(&format!("/_cms/forms/{locale}/{page_id}/{block_id}"))
    }
}

/// Adds `action` and `honeypotField` (when one is set) to each form block's props.
pub(crate) fn bind_actions(site: &Site, blocks: &mut [ResolvedBlock], locale: &str, page_id: i64) {
    let honeypot = site.config.forms.honeypot_field.as_deref().filter(|f| !f.is_empty());
    for block in blocks {
        let is_form = site.registries.blocks.get(&block.kind).is_some_and(|b| b.as_form().is_some());
        let Some(props) = block.props.as_object_mut().filter(|_| is_form) else { continue };
        props.insert("action".into(), Value::from(site.form_action(locale, page_id, &block.id)));
        if let Some(field) = honeypot {
            props.insert("honeypotField".into(), Value::from(field));
        }
    }
}
