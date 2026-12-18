import { defineCatalog } from "@json-render/core";
import { schema } from "@json-render/react/schema";
import { z } from "zod";
import { contactFormProps, heroProps } from "./blocks.generated";

export const catalog = defineCatalog(schema, {
    components: {
        Fragment: {
            props: z.object({}),
            slots: ["default"],
            description: "Layout passthrough that renders its child blocks in order.",
        },
        Hero: {
            props: heroProps,
            description: "Hero section with heading, optional subtitle, image and CTA.",
        },
        ContactForm: {
            props: contactFormProps,
            description: "Anonymous contact form that posts to the CMS submit endpoint.",
        },
        LiveComponent: {
            props: z.object({ kind: z.string(), src: z.string(), css: z.string().optional(), props: z.record(z.string(), z.unknown()) }),
            description: "A live component: a block compiled by the cms from an agent's source and imported at runtime.",
        },
    },
    actions: {},
});
