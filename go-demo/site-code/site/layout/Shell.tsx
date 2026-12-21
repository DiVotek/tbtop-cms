import { type PageRef, pages } from "@site/data";
import { t } from "@tbtop/site";
import type { ReactNode } from "react";

export const data = () => ({ articles: pages({ type: "article", limit: 2 }) });

export default function Shell({ articles, children }: { articles: PageRef[]; children: ReactNode }) {
  return (
    <div className="min-h-screen bg-paper text-stone-900">
      <header className="mx-auto flex max-w-4xl items-center justify-between p-4">
        <a href="/" className="text-xl font-bold text-brand">{t({ uk: "Майстерня", en: "Workshop" })}</a>
        <nav className="flex gap-4">{articles.map((a) => <a key={a.id} href={a.url} className="hover:underline">{a.name}</a>)}</nav>
      </header>
      <main className="mx-auto max-w-4xl p-4">{children}</main>
      <footer className="mx-auto max-w-4xl p-4 text-sm text-stone-500">{t({ uk: "Зроблено агентом", en: "Built by an agent" })}</footer>
    </div>
  );
}
