import { z } from "zod";

const linkProps = z.object({ href: z.string(), type: z.string(), label: z.string() }).nullable();

const pageItem = z.object({ id: z.string(), name: z.string(), url: z.string() });

export const calloutProps = z.object({ heading: z.string().nullable(), cta: linkProps, related: z.array(pageItem) });

export function Callout({ props }: { props: z.infer<typeof calloutProps> }) {
    return (
        <section className="mx-auto max-w-3xl px-6 py-12 text-center">
            {props.heading ? <h2 className="text-2xl font-semibold">{props.heading}</h2> : null}
            {props.cta ? (
                <a className="mt-6 inline-block rounded bg-neutral-900 px-5 py-2 text-white" href={props.cta.href}>
                    {props.cta.label}
                </a>
            ) : null}
            {props.related.length > 0 ? (
                <ul className="mt-8 flex justify-center gap-4 text-sm underline">
                    {props.related.map((page) => (
                        <li key={page.id}>
                            <a href={page.url}>{page.name}</a>
                        </li>
                    ))}
                </ul>
            ) : null}
        </section>
    );
}
