import { Accordion, AccordionHeader, AccordionItem, AccordionPanel, AccordionTrigger } from "@ui-sdk/react/accordion";

export default function Faq({ items }: { items: { q: string; a: string }[] }) {
  return (
    <Accordion className="my-6 divide-y rounded-xl border bg-white" data-faq="v1">
      {items.map((item) => (
        <AccordionItem key={item.q} value={item.q} className="p-4">
          <AccordionHeader><AccordionTrigger className="w-full text-left font-medium">{item.q}</AccordionTrigger></AccordionHeader>
          <AccordionPanel className="pt-2 text-stone-600">{item.a}</AccordionPanel>
        </AccordionItem>
      ))}
    </Accordion>
  );
}
