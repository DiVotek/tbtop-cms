import Faq from "@site/components/Faq";
import Order from "@site/components/Order";
import Subscribe from "@site/components/Subscribe";
import { latestPosts, type PostCard } from "@site/data";
import { link, t } from "@tbtop/site";

export const data = () => ({ posts: latestPosts({ limit: 3 }) });

export default function Home({ posts }: { posts: PostCard[] }) {
  return (
    <>
      <h1 className="py-8 text-5xl font-bold">{t({ uk: "Робимо меблі", en: "We make furniture" })}</h1>
      <a className="text-brand underline" href={link(ARTICLE)}>{t({ uk: "Перша стаття", en: "The first article" })}</a>
      <ul className="my-6 grid gap-4 md:grid-cols-3">
        {posts.map((p) => <li key={p.id} className="rounded-xl border bg-white p-4"><a href={p.url}>{p.title}</a></li>)}
      </ul>
      <Order />
      <Faq items={[
        { q: t({ uk: "Скільки чекати?", en: "How long?" }), a: t({ uk: "14 днів", en: "14 days" }) },
        { q: t({ uk: "Є доставка?", en: "Do you deliver?" }), a: t({ uk: "По всій Україні", en: "Across Ukraine" }) },
      ]} />
      <Subscribe />
    </>
  );
}
