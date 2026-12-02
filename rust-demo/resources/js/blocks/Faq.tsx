import { z } from "zod";

export const faqProps = z.object({
    heading: z.string(),
    items: z.array(z.object({ question: z.string(), answer: z.string() })),
});

export function Faq({ props }: { props: z.infer<typeof faqProps> }) {
    return (
        <section className="mx-auto max-w-3xl px-6 py-12">
            {props.heading ? <h2 className="text-2xl font-semibold">{props.heading}</h2> : null}
            <dl className="mt-6 space-y-4">
                {props.items.map((item, i) => (
                    <div key={i}>
                        <dt className="font-medium">{item.question}</dt>
                        <dd className="mt-1 text-neutral-600">{item.answer}</dd>
                    </div>
                ))}
            </dl>
        </section>
    );
}
