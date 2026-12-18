<script>
  import { Button, Container } from '@site/ui';

  let { title, subtitle, cta } = $props();
</script>

<section class="bg-gradient-to-b from-indigo-50 to-white py-20 sm:py-28">
  <Container class="text-center">
    <h1 class="mx-auto max-w-3xl text-4xl font-bold tracking-tight text-slate-900 sm:text-6xl">{title}</h1>
    {#if subtitle}
      <p class="mx-auto mt-6 max-w-2xl text-lg leading-8 text-slate-600">{subtitle}</p>
    {/if}
    {#if cta}
      <div class="mt-10 flex justify-center">
        <Button href={cta.href} variant="primary">{cta.label}</Button>
      </div>
    {/if}
  </Container>
</section>
