<script>
  import { Container } from '@site/ui';

  let { siteName, nav = [], children } = $props();
  let open = $state(false);
</script>

<div class="flex min-h-screen flex-col bg-white text-slate-900">
  <header class="border-b border-slate-200 bg-white/90 backdrop-blur">
    <Container class="flex items-center justify-between py-4">
      <a href="/" class="text-lg font-semibold tracking-tight text-slate-900 hover:text-indigo-600">{siteName}</a>
      <nav class="hidden gap-6 md:flex" aria-label="Main">
        {#each nav as item (item.href)}
          <a href={item.href} class="text-sm font-medium text-slate-600 hover:text-slate-900">{item.label}</a>
        {/each}
      </nav>
      <button
        type="button"
        class="rounded-md p-2 text-slate-600 hover:bg-slate-100 md:hidden"
        aria-expanded={open}
        aria-controls="mobile-nav"
        aria-label="Menu"
        onclick={() => (open = !open)}
      >
        <svg class="h-6 w-6" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true">
          {#if open}
            <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
          {:else}
            <path stroke-linecap="round" stroke-linejoin="round" d="M4 6h16M4 12h16M4 18h16" />
          {/if}
        </svg>
      </button>
    </Container>
    {#if open}
      <nav id="mobile-nav" class="border-t border-slate-200 md:hidden" aria-label="Mobile">
        <Container class="flex flex-col gap-1 py-3">
          {#each nav as item (item.href)}
            <a href={item.href} class="rounded-md px-2 py-2 text-sm font-medium text-slate-700 hover:bg-slate-100">{item.label}</a>
          {/each}
        </Container>
      </nav>
    {/if}
  </header>

  <main class="flex-1">
    {@render children?.()}
  </main>

  <footer class="border-t border-slate-200 py-8">
    <Container class="text-sm text-slate-500">© 2026 {siteName}</Container>
  </footer>
</div>
