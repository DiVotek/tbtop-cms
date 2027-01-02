import { ContactForm } from "@cms/blocks/ContactForm";
import { Hero } from "@cms/blocks/Hero";
import { defineRegistry } from "@json-render/react";
import { Callout } from "./blocks/Callout";
import { Faq } from "./blocks/Faq";
import { Reviews } from "./blocks/Reviews";
import { catalog } from "./catalog";

export const { registry } = defineRegistry(catalog, {
    components: {
        Fragment: ({ children }) => <>{children}</>,
        Hero,
        ContactForm,
        faq: Faq,
        callout: Callout,
        reviews: Reviews,
    },
});
