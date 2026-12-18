<script>
  import { action } from '@site/actions';
  import { Button, Container } from '@site/ui';

  let { title, text } = $props();
  let email = $state('');
  let pending = $state(false);
  let message = $state('');
  let error = $state('');

  async function submit(e) {
    e.preventDefault();
    pending = true;
    error = '';
    try {
      const res = await action('subscribe', { email });
      if (res.ok) {
        message = res.data?.message ?? '';
      } else {
        error = res.errors?.email ?? 'Something went wrong.';
      }
    } catch {
      error = 'Something went wrong.';
    } finally {
      pending = false;
    }
  }
</script>

<section class="py-16 sm:py-20">
  <Container class="max-w-2xl">
    <div class="rounded-3xl bg-indigo-600 px-6 py-10 text-white sm:px-10">
      <h2 class="text-2xl font-bold tracking-tight sm:text-3xl">{title}</h2>
      {#if text}<p class="mt-3 text-indigo-100">{text}</p>{/if}
      {#if message}
        <p class="mt-6 rounded-lg bg-white/10 px-4 py-3 font-medium" role="status">{message}</p>
      {:else}
        <form class="mt-6" onsubmit={submit} novalidate>
          <div class="flex flex-col gap-3 sm:flex-row">
            <label for="newsletter-email" class="sr-only">Email</label>
            <input
              id="newsletter-email"
              name="email"
              type="email"
              required
              placeholder="you@example.com"
              bind:value={email}
              aria-invalid={error ? 'true' : undefined}
              aria-describedby={error ? 'newsletter-error' : undefined}
              class="w-full flex-1 rounded-lg border-0 px-4 py-2.5 text-slate-900 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-white"
            />
            <Button type="submit" variant="secondary" disabled={pending}>
              {pending ? 'Subscribing…' : 'Subscribe'}
            </Button>
          </div>
          {#if error}
            <p id="newsletter-error" class="mt-2 text-sm text-red-100">{error}</p>
          {/if}
        </form>
      {/if}
    </div>
  </Container>
</section>
