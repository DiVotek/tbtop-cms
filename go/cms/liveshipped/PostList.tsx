import { f } from "@tbtop/live";
import { pages } from "@site/data";

// Shipped with the cms: a list of a type's newest pages. Fork it
// (cms_put_component under the same name) to change it; a fork no longer
// follows the cms's updates.
export const fields = {
  title: f.text().label("Title").translatable(),
  type: f.text().label("Page type").default("article"),
  limit: f.number().label("How many").default(6),
};

export function data({ props }) {
  return { items: pages({ type: props.type ?? "article", limit: props.limit ?? 6 }) };
}

export default function PostList({ title, items }) {
  return (
    <section className="mx-auto max-w-5xl px-4 py-8">
      {title ? <h2 className="mb-4 text-2xl font-semibold">{title}</h2> : null}
      <ul className="grid gap-3 md:grid-cols-3">
        {items.map((p) => (
          <li key={p.id} className="rounded border p-4"><a href={p.url}>{p.name}</a></li>
        ))}
      </ul>
    </section>
  );
}
