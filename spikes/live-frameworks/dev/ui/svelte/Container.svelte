<script>
  /** Centers content at the site's max width. */
  let { class: extra = "", children } = $props();
</script>
<div class={"mx-auto max-w-6xl px-6 " + extra}>{@render children?.()}</div>
