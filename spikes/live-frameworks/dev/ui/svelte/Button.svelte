<script>
  /** A button or, with href, a link styled as one. */
  let { href = undefined, variant = "primary", type = "button", disabled = false, onclick = undefined, children } = $props();
  const cls = $derived(
    "inline-flex items-center justify-center rounded-lg px-5 py-2.5 text-sm font-semibold transition " +
      (variant === "primary" ? "bg-indigo-600 text-white hover:bg-indigo-500" : "border border-gray-300 text-gray-900 hover:bg-gray-50") +
      (disabled ? " opacity-50 pointer-events-none" : ""),
  );
</script>
{#if href}<a {href} class={cls}>{@render children?.()}</a>{:else}<button {type} {disabled} {onclick} class={cls}>{@render children?.()}</button>{/if}
