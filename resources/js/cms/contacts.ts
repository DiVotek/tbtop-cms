/** The contacts of Settings → Site as cms.settings holds them (cms.generated.ts types them as CmsSettings). */
export type ContactSettings = {
    "site.contacts.phones"?: { number: string }[];
    "site.contacts.emails"?: { address: string }[];
    "site.contacts.socials"?: { label: string; name: string | null; href: string }[];
};

/** The site's contacts, ready to draw: rows the editor left blank dropped, values trimmed. */
export type Contacts = {
    /** number as the editor typed it; tel is what a tel: link takes. */
    phones: { number: string; tel: string }[];
    emails: { address: string }[];
    /** name is the network ("instagram") when the editor picked one, else the label; label is the editor's text. */
    socials: { name: string; label: string | null; href: string }[];
};

/** Digits and a leading +: what a tel: link takes; the stored number keeps the editor's spacing. */
export const telOf = (phone: string): string => `${phone.trim().startsWith("+") ? "+" : ""}${phone.replace(/\D/g, "")}`;

/** The contacts of Settings → Site from cms.settings, blank rows dropped. */
export function contactsOf(settings: ContactSettings): Contacts {
    return {
        phones: (settings["site.contacts.phones"] ?? []).flatMap(({ number }) => {
            const trimmed = number.trim();

            return trimmed ? [{ number: trimmed, tel: telOf(trimmed) }] : [];
        }),
        emails: (settings["site.contacts.emails"] ?? []).flatMap(({ address }) => {
            const trimmed = address.trim();

            return trimmed ? [{ address: trimmed }] : [];
        }),
        socials: (settings["site.contacts.socials"] ?? []).flatMap(({ name, label, href }) => {
            const shown = name?.trim() || label.trim();

            return href.trim() && shown ? [{ name: shown, label: label.trim() || null, href: href.trim() }] : [];
        }),
    };
}
