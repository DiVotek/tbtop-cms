import { Select as Root, SelectContent, SelectItem, SelectLabel, SelectTrigger, SelectValue } from "@ui-sdk/react/select";

export interface Option { value: string; label: string }

export default function Select({ label, placeholder, options, value, onChange }: { label: string; placeholder: string; options: Option[]; value: string | null; onChange: (value: string | null) => void }) {
  return (
    <Root items={options} placeholder={placeholder} value={value} onValueChange={onChange}>
      <SelectLabel className="mb-1 block text-sm text-stone-600">{label}</SelectLabel>
      <SelectTrigger className="min-w-48 rounded-lg border bg-white px-3 py-2 text-left"><SelectValue /></SelectTrigger>
      <SelectContent className="rounded-lg border bg-white p-1 shadow-lg">
        {options.map((o) => <SelectItem key={o.value} value={o.value} className="rounded px-3 py-1.5 data-highlighted:bg-paper data-selected:font-bold">{o.label}</SelectItem>)}
      </SelectContent>
    </Root>
  );
}
