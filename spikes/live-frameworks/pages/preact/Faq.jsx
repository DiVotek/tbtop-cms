import { useState } from "preact/hooks";
import { Container } from "@site/ui";

export default function Faq({ title, items = [] }) {
  const [openIndex, setOpenIndex] = useState(-1);
  return (
    <section class="bg-slate-50 py-16">
      <Container class="max-w-3xl">
        <h2 class="text-3xl font-bold tracking-tight text-slate-900">{title}</h2>
        <div class="mt-8 divide-y divide-slate-200 rounded-2xl border border-slate-200 bg-white">
          {items.map((item, i) => {
            const open = openIndex === i;
            return (
              <div key={i}>
                <h3>
                  <button
                    type="button"
                    id={`faq-q-${i}`}
                    aria-expanded={open ? "true" : "false"}
                    aria-controls={`faq-a-${i}`}
                    class="flex w-full items-center justify-between px-6 py-4 text-left font-medium text-slate-900 hover:bg-slate-50"
                    onClick={() => setOpenIndex(open ? -1 : i)}
                  >
                    <span>{item.question}</span>
                    <span class={`ml-4 text-slate-400 transition ${open ? "rotate-45" : ""}`} aria-hidden="true">+</span>
                  </button>
                </h3>
                <div
                  id={`faq-a-${i}`}
                  role="region"
                  aria-labelledby={`faq-q-${i}`}
                  hidden={!open}
                  class="px-6 pb-4 text-slate-600"
                >
                  {item.answer}
                </div>
              </div>
            );
          })}
        </div>
      </Container>
    </section>
  );
}
