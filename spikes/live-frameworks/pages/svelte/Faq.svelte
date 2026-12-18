<script>
  import { Container } from '@site/ui';

  let { title, items = [] } = $props();
  let openIndex = $state(-1);

  function toggle(i) {
    openIndex = openIndex === i ? -1 : i;
  }
</script>

<section class="bg-slate-50 py-16 sm:py-20">
  <Container class="max-w-3xl">
    <h2 class="text-3xl font-bold tracking-tight text-slate-900">{title}</h2>
    <div class="mt-8 divide-y divide-slate-200 rounded-2xl border border-slate-200 bg-white">
      {#each items as item, i (i)}
        <div>
          <h3>
            <button
              type="button"
              id={`faq-q-${i}`}
              class="flex w-full items-center justify-between gap-4 px-6 py-4 text-left font-medium text-slate-900 hover:bg-slate-50"
              aria-expanded={openIndex === i}
              aria-controls={`faq-a-${i}`}
              onclick={() => toggle(i)}
            >
              <span>{item.question}</span>
              <span class="text-xl text-slate-400 transition-transform {openIndex === i ? 'rotate-45' : ''}" aria-hidden="true">+</span>
            </button>
          </h3>
          {#if openIndex === i}
            <div id={`faq-a-${i}`} role="region" aria-labelledby={`faq-q-${i}`} class="px-6 pb-5 text-slate-600">
              {item.answer}
            </div>
          {/if}
        </div>
      {/each}
    </div>
  </Container>
</section>
