import { contactFormProps, heroProps } from "@cms/blocks.generated";
import { defineCatalog } from "@json-render/core";
import { schema } from "@json-render/react/schema";
import { z } from "zod";
import { calloutProps } from "./blocks/Callout";
import { faqProps } from "./blocks/Faq";
import { reviewsProps } from "./blocks/Reviews";

/** Every block the site draws: the cms ones it uses and its own. */
export const catalog = defineCatalog(schema, {
    components: {
        Fragment: { props: z.object({}), slots: ["default"], description: "Renders its child blocks in order." },
        Hero: { props: heroProps, description: "Hero section with heading, optional subtitle, image and CTA." },
        ContactForm: { props: contactFormProps, description: "Anonymous contact form that posts to the cms." },
        faq: { props: faqProps, description: "Questions and answers." },
        callout: { props: calloutProps, description: "A heading and one link button." },
        reviews: { props: reviewsProps, description: "A heading over client reviews." },
    },
    actions: {},
});
