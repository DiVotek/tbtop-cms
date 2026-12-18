/** A button or, with href, a link styled as one. */
export function Button({ href, variant = "primary", type = "button", disabled = false, onClick, children }) {
  const cls =
    "inline-flex items-center justify-center rounded-lg px-5 py-2.5 text-sm font-semibold transition " +
    (variant === "primary" ? "bg-indigo-600 text-white hover:bg-indigo-500" : "border border-gray-300 text-gray-900 hover:bg-gray-50") +
    (disabled ? " opacity-50 pointer-events-none" : "");
  return href ? <a href={href} class={cls}>{children}</a> : <button type={type} disabled={disabled} onClick={onClick} class={cls}>{children}</button>;
}
/** Centers content at the site's max width. */
export function Container({ class: extra = "", children }) {
  return <div class={"mx-auto max-w-6xl px-6 " + extra}>{children}</div>;
}
