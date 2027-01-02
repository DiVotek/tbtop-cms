import { z } from "zod";

const review = z.object({ id: z.number(), author: z.string().nullable(), quote: z.string().nullable() });

export const reviewsProps = z.object({ heading: z.string().nullable(), items: z.array(review) });

export function Reviews({ props }: { props: z.infer<typeof reviewsProps> }) {
    if (props.items.length === 0) return null;
    return (
        <section className="mx-auto max-w-3xl px-6 py-12">
            {props.heading ? <h2 className="text-center text-2xl font-semibold">{props.heading}</h2> : null}
            <ul className="mt-8 grid gap-6 sm:grid-cols-2">
                {props.items.map((item) => (
                    <li key={item.id} className="rounded border border-neutral-200 p-5">
                        {item.quote ? <blockquote className="italic">“{item.quote}”</blockquote> : null}
                        {item.author ? <p className="mt-3 text-sm text-neutral-600">{item.author}</p> : null}
                    </li>
                ))}
            </ul>
        </section>
    );
}
