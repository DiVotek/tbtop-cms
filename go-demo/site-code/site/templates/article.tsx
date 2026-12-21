import type { SiteRecord } from "@tbtop/site";
import type { ReactNode } from "react";

export default function Article({ record, children }: { record: SiteRecord; children?: ReactNode }) {
  return (
    <article>
      <h1 className="mb-2 text-4xl font-bold">{record.heading ?? record.name}</h1>
      {record.summary && <p className="mb-6 text-lg text-stone-600">{record.summary}</p>}
      {children ?? <div className="space-y-4" dangerouslySetInnerHTML={{ __html: record.body }} />}
    </article>
  );
}
