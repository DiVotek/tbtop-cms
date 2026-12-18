import { useState } from "preact/hooks";
import { Button, Container } from "@site/ui";
import { latestPosts } from "@site/data";

export const data = { posts: latestPosts({ limit: 6 }) };

export default function LatestPosts({ title, posts = [] }) {
  const [showAll, setShowAll] = useState(false);
  const visible = showAll ? posts : posts.slice(0, 3);
  return (
    <section class="py-16">
      <Container>
        <h2 class="text-3xl font-bold tracking-tight text-slate-900">{title}</h2>
        <div class="mt-10 grid gap-8 sm:grid-cols-2 lg:grid-cols-3">
          {visible.map((post) => (
            <article
              key={post.url}
              class="flex flex-col rounded-2xl border border-slate-200 p-6 shadow-sm transition hover:shadow-md"
            >
              <div class="flex items-center gap-2 text-xs text-slate-500">
                <time dateTime={post.date}>{post.date}</time>
                <span aria-hidden="true">·</span>
                <span>{post.author}</span>
              </div>
              <h3 class="mt-3 text-lg font-semibold leading-snug text-slate-900">
                <a href={post.url} class="hover:text-indigo-600">{post.title}</a>
              </h3>
              <p class="mt-3 text-sm leading-6 text-slate-600">{post.excerpt}</p>
            </article>
          ))}
        </div>
        {posts.length > 3 && (
          <div class="mt-10 text-center">
            <Button type="button" variant="secondary" onClick={() => setShowAll(!showAll)}>
              {showAll ? "Show fewer" : "Show all"}
            </Button>
          </div>
        )}
      </Container>
    </section>
  );
}
