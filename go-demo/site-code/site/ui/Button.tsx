import type { ButtonHTMLAttributes } from "react";

export default function Button({ children, ...rest }: ButtonHTMLAttributes<HTMLButtonElement>) {
  return <button className="rounded-lg bg-brand px-4 py-2 font-medium text-white disabled:opacity-50" {...rest}>{children}</button>;
}
