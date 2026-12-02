import { heroProps } from "@cms/blocks.generated";
import { defineCatalog } from "@json-render/core";
import { schema } from "@json-render/react/schema";
import { z } from "zod";
import { calloutProps } from "./blocks/Callout";
import { faqProps } from "./blocks/Faq";

/** Every block the site draws: the cms ones it uses and its own. */
export const catalog = defineCatalog(schema, {
    components: {
        Fragment: { props: z.object({}), slots: ["default"], description: "Renders its child blocks in order." },
        Hero: { props: heroProps, description: "Hero section with heading, optional subtitle, image and CTA." },
        faq: { props: faqProps, description: "Questions and answers." },
        callout: { props: calloutProps, description: "A heading and one link button." },
    },
    actions: {},
});
