import { Hero } from "@cms/blocks/Hero";
import { defineRegistry } from "@json-render/react";
import { Faq } from "./blocks/Faq";
import { catalog } from "./catalog";

export const { registry } = defineRegistry(catalog, {
    components: {
        Fragment: ({ children }) => <>{children}</>,
        Hero,
        faq: Faq,
    },
});
