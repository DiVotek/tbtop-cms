import { z } from "zod";

const linkProps = z.object({ href: z.string(), type: z.string(), label: z.string() }).nullable();

export const calloutProps = z.object({ heading: z.string().nullable(), cta: linkProps });

export function Callout({ props }: { props: z.infer<typeof calloutProps> }) {
    return (
        <section className="mx-auto max-w-3xl px-6 py-12 text-center">
            {props.heading ? <h2 className="text-2xl font-semibold">{props.heading}</h2> : null}
            {props.cta ? (
                <a className="mt-6 inline-block rounded bg-neutral-900 px-5 py-2 text-white" href={props.cta.href}>
                    {props.cta.label}
                </a>
            ) : null}
        </section>
    );
}
