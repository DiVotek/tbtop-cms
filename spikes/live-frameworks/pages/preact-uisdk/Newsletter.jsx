import { useState } from "preact/hooks";
import { Button, Container } from "@site/ui";
import { action } from "@site/actions";

export default function Newsletter({ title, text }) {
  const [email, setEmail] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");

  async function onSubmit(e) {
    e.preventDefault();
    setPending(true);
    setError("");
    try {
      const res = await action("subscribe", { email });
      if (res.ok) {
        setMessage(res.data?.message ?? "");
      } else {
        setError(res.errors?.email ?? "");
      }
    } finally {
      setPending(false);
    }
  }

  return (
    <section class="py-16">
      <Container class="max-w-2xl">
        <div class="rounded-2xl bg-indigo-600 px-6 py-10 text-center text-white sm:px-12">
          <h2 class="text-2xl font-bold tracking-tight sm:text-3xl">{title}</h2>
          <p class="mt-3 text-indigo-100">{text}</p>
          {message ? (
            <p class="mt-8 rounded-lg bg-white/10 px-4 py-3 font-medium" role="status">{message}</p>
          ) : (
            <form class="mt-8 flex flex-col gap-3 sm:flex-row sm:items-start" onSubmit={onSubmit} noValidate>
              <div class="flex-1 text-left">
                <label for="newsletter-email" class="sr-only">Email</label>
                <input
                  id="newsletter-email"
                  type="email"
                  name="email"
                  required
                  placeholder="you@example.com"
                  value={email}
                  onInput={(e) => setEmail(e.currentTarget.value)}
                  aria-invalid={error ? "true" : undefined}
                  aria-describedby={error ? "newsletter-error" : undefined}
                  class="w-full rounded-lg border-0 px-4 py-2.5 text-slate-900 placeholder:text-slate-400 focus:ring-2 focus:ring-white"
                />
                {error && (
                  <p id="newsletter-error" class="mt-2 text-sm text-red-100">{error}</p>
                )}
              </div>
              <Button type="submit" variant="secondary" disabled={pending}>
                {pending ? "Subscribing…" : "Subscribe"}
              </Button>
            </form>
          )}
        </div>
      </Container>
    </section>
  );
}
