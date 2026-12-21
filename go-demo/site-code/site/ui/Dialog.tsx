import { Dialog as Root, DialogBackdrop, DialogClose, DialogContent, DialogTitle, DialogTrigger } from "@ui-sdk/react/dialog";
import { t } from "@tbtop/site";
import type { ReactNode } from "react";

export default function Dialog({ trigger, title, children }: { trigger: string; title: string; children: ReactNode }) {
  return (
    <Root>
      <DialogTrigger className="rounded-lg border bg-white px-4 py-2 font-medium">{trigger}</DialogTrigger>
      <DialogBackdrop className="fixed inset-0 bg-black/40" />
      <DialogContent className="fixed inset-0 m-auto h-fit w-full max-w-md rounded-xl bg-white p-6 shadow-xl transition-opacity duration-200 data-starting-style:opacity-0 data-ending-style:opacity-0">
        <DialogTitle className="mb-3 text-xl font-bold">{title}</DialogTitle>
        {children}
        <DialogClose className="mt-4 text-sm text-stone-500 underline">{t({ uk: "Закрити", en: "Close" })}</DialogClose>
      </DialogContent>
    </Root>
  );
}
