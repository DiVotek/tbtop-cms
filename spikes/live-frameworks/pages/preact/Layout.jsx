import { useState } from "preact/hooks";
import { Container } from "@site/ui";

export default function Layout({ siteName, nav = [], children }) {
  const [open, setOpen] = useState(false);
  return (
    <div class="flex min-h-screen flex-col bg-white text-slate-900">
      <header class="border-b border-slate-200 bg-white/80 backdrop-blur">
        <Container class="flex items-center justify-between py-4">
          <a href="/" class="text-lg font-semibold tracking-tight hover:text-indigo-600">
            {siteName}
          </a>
          <button
            type="button"
            class="rounded-md p-2 text-slate-600 hover:bg-slate-100 md:hidden"
            aria-expanded={open}
            aria-controls="site-nav"
            aria-label="Menu"
            onClick={() => setOpen(!open)}
          >
            <span class="block h-0.5 w-5 bg-current" />
            <span class="mt-1 block h-0.5 w-5 bg-current" />
            <span class="mt-1 block h-0.5 w-5 bg-current" />
          </button>
          <nav id="site-nav" class="hidden md:block">
            <ul class="flex gap-6 text-sm font-medium text-slate-600">
              {nav.map((item) => (
                <li key={item.href}>
                  <a href={item.href} class="hover:text-slate-900">{item.label}</a>
                </li>
              ))}
            </ul>
          </nav>
        </Container>
        {open && (
          <nav class="border-t border-slate-200 md:hidden">
            <Container>
              <ul class="flex flex-col py-2 text-sm font-medium text-slate-700">
                {nav.map((item) => (
                  <li key={item.href}>
                    <a href={item.href} class="block py-2 hover:text-slate-900">{item.label}</a>
                  </li>
                ))}
              </ul>
            </Container>
          </nav>
        )}
      </header>
      <main class="flex-1">{children}</main>
      <footer class="border-t border-slate-200 py-8 text-sm text-slate-500">
        <Container>© 2026 {siteName}</Container>
      </footer>
    </div>
  );
}
