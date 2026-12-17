import { expect, it } from "bun:test";
import { contactsOf } from "./contacts";

it("gives the contacts ready to draw, blank rows dropped", () => {
    const contacts = contactsOf({
        "site.contacts.phones": [{ number: " +38 (067) 123-45-67 " }, { number: "  " }],
        "site.contacts.emails": [{ address: "shop@example.com " }, { address: "" }],
        "site.contacts.socials": [
            { label: "Our Instagram", name: "instagram", href: "https://instagram.com/shop" },
            { label: "Blog", name: null, href: "https://blog.example.com" },
            { label: "No link", name: null, href: " " },
        ],
    });

    expect(contacts).toEqual({
        phones: [{ number: "+38 (067) 123-45-67", tel: "+380671234567" }],
        emails: [{ address: "shop@example.com" }],
        socials: [
            { name: "instagram", label: "Our Instagram", href: "https://instagram.com/shop" },
            { name: "Blog", label: "Blog", href: "https://blog.example.com" },
        ],
    });
});

it("reads settings without contacts as none", () => {
    expect(contactsOf({})).toEqual({ phones: [], emails: [], socials: [] });
});
