import Dialog from "@site/ui/Dialog";
import Select from "@site/ui/Select";
import { t } from "@tbtop/site";
import { useState } from "react";

export default function Order() {
  const [wood, setWood] = useState<string | null>(null);
  const woods = [{ value: "oak", label: t({ uk: "Дуб", en: "Oak" }) }, { value: "ash", label: t({ uk: "Ясен", en: "Ash" }) }];
  return (
    <Dialog trigger={t({ uk: "Замовити стіл", en: "Order a table" })} title={t({ uk: "Ваш стіл", en: "Your table" })}>
      <Select label={t({ uk: "Дерево", en: "Wood" })} placeholder={t({ uk: "Оберіть", en: "Choose" })} options={woods} value={wood} onChange={setWood} />
      <p className="mt-3" data-wood={wood}>{wood && t({ uk: "Обрано: ", en: "Chosen: " }) + woods.find((w) => w.value === wood).label}</p>
    </Dialog>
  );
}
