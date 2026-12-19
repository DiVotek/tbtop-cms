import { useState } from "preact/hooks";
import { Container } from "@site/ui";
import {
  Accordion, AccordionHeader, AccordionItem, AccordionPanel, AccordionTrigger,
  Dialog, DialogBackdrop, DialogClose, DialogContent, DialogDescription, DialogTitle, DialogTrigger,
  Select, SelectContent, SelectItem, SelectLabel, SelectTrigger, SelectValue,
} from "@site/ui-sdk";

export default function Widgets({ title }) {
  const [plan, setPlan] = useState(null);
  return (
    <section class="py-16" id="widgets">
      <Container>
        <h2 class="text-2xl font-bold mb-6">{title}</h2>
        <Accordion defaultValue={["a"]} class="divide-y border rounded-xl mb-8">
          {[["a", "First section", "First panel text."], ["b", "Second section", "Second panel text."]].map(([v, l, c]) => (
            <AccordionItem key={v} value={v}>
              <AccordionHeader><AccordionTrigger class="w-full text-left p-4 font-medium" data-test={"acc-" + v}>{l}</AccordionTrigger></AccordionHeader>
              <AccordionPanel class="px-4 pb-4" data-test={"panel-" + v}>{c}</AccordionPanel>
            </AccordionItem>
          ))}
        </Accordion>
        <div class="flex gap-6 items-start">
          <Select placeholder="Pick a plan" value={plan} onValueChange={setPlan}>
            <SelectLabel class="block text-sm mb-1">Plan</SelectLabel>
            <SelectTrigger class="border rounded-lg px-3 py-2 min-w-48 text-left" data-test="select-trigger"><SelectValue /></SelectTrigger>
            <SelectContent class="border rounded-lg bg-white shadow p-1">
              <SelectItem value="free" class="px-3 py-1.5">Free</SelectItem>
              <SelectItem value="pro" class="px-3 py-1.5" data-test="opt-pro">Pro</SelectItem>
            </SelectContent>
          </Select>
          <p data-test="plan-out">Chosen: {plan ?? "none"}</p>
          <Dialog>
            <DialogTrigger class="border rounded-lg px-4 py-2" data-test="dialog-open">Share</DialogTrigger>
            <DialogBackdrop class="fixed inset-0 bg-black/40" />
            <DialogContent class="fixed left-1/2 top-1/3 -translate-x-1/2 bg-white rounded-xl p-6 shadow-xl" data-test="dialog">
              <DialogTitle class="text-lg font-semibold">Share link</DialogTitle>
              <DialogDescription class="text-sm text-gray-600">Anyone with the link can view.</DialogDescription>
              <DialogClose class="mt-4 border rounded-lg px-4 py-2" data-test="dialog-close">Done</DialogClose>
            </DialogContent>
          </Dialog>
        </div>
      </Container>
    </section>
  );
}
