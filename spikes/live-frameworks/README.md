# Spike: Svelte vs Preact for live components

Everything a site shows is written by an agent through the cms (layout and
blocks); the developer ships primitives (`@site/ui`), data functions
(`@site/data`) and actions (`@site/actions`). The cms compiles each component
in-process (esbuild Go API; the Svelte compiler in QuickJS), renders the page
in QuickJS (SSR, no Node) and serves ES modules by hash behind an import map
for hydration. Not part of the cms module; nothing here is wired into `go/`.

```bash
bun install && node dev/build.mjs                 # the developer's build: runtime, primitives, actions
go build -o /tmp/livefw .
/tmp/livefw check svelte pages/svelte/Hero.svelte # what the agent runs after each edit (logged to agent-log/)
/tmp/livefw bench
/tmp/livefw serve                                 # :8090/svelte and :8090/preact
node browser-test.cjs                             # hydration + clicks, while serve runs
```

`TASK.md` is the brief two independent agents got, one per framework.

## Results (2026-12-19, cloud container)

| | Svelte 5.61 | Preact 10.29 (now 11.3) |
|---|---|---|
| agent: failed checks before all 5 passed | 0 | 0 |
| source written (5 files) | 7.6 KB | 8.4 KB |
| compiler start (once per process) | 0.9 s | none |
| compile per component | 72 ms | 2.6 ms |
| SSR page, new VM | 24.5 ms | 24.5 ms |
| SSR page, warm VM | 1.5 ms | 5.1 ms |
| browser JS, runtime gz | 54 KB | 8 KB |
| browser JS, components gz | 6.1 KB | 3.1 KB |
| browser: hydration, menu, show all, accordion, form errors and success | all pass | all pass |

The Svelte runtime is big because an import map cannot tree-shake: every
export of `svelte/internal/client` ships. Bundling the runtime per site on
publish (only the internals the components use) would shrink it.

## ui-sdk on Preact (2026-12-19)

`@site/ui-sdk` = `@ui-sdk/react` 0.1.0-beta.26 (accordion, dialog, select)
built with `react` aliased to `preact/compat`; block `pages/preact-uisdk/Widgets.jsx`,
page `pages/page-uisdk.json`, test `uisdk-test.cjs`:

    LIVEFW_PAGE=pages/page-uisdk.json LIVEFW_PREACT_DIR=pages/preact-uisdk PORT=8091 /tmp/livefw serve
    PORT=8091 node uisdk-test.cjs

- Preact 11.3: SSR in QuickJS, hydration, accordion, select (choose an option),
  dialog (open, Esc, close button) all work, no console errors.
- Preact 10.29: the dialog opens but never takes focus and ignores Esc; the
  spike now pins Preact 11.
- Weight: ui-sdk (3 components) + compat = 95 KB gz in the browser; loading
  it into a new QuickJS VM takes the cold SSR from ~25 ms to ~180 ms, so a
  pool of warm VMs is a must with it.

## QuickJS vs moejs (2026-12-19)

`/tmp/livefw engines` renders the same resolved page in fastschema/qjs
(QuickJS compiled to wasm, run by wazero) and moejs v0.1.1 (a JS engine in
pure Go, alpha). Same HTML from both.

| page | engine | compile scripts once | new runtime + page | page, warm VM |
|---|---|---|---|---|
| Svelte (layout + 4 blocks) | QuickJS | | 22.8 ms | 1.05 ms |
| Svelte | moejs | 9 ms | 1.6 ms | 0.17 ms |
| Preact + ui-sdk in the bundle | QuickJS | | 149 ms | 4.5 ms |
| Preact + ui-sdk in the bundle | moejs | 51 ms | 4.5 ms | 0.67 ms |
| Preact page with the ui-sdk block | QuickJS | | 130 ms | 12.5 ms |
| Preact page with the ui-sdk block | moejs | 55 ms | 8.1 ms | 2.8 ms |

Svelte compiler in moejs: 179 ms to load, 9.8 ms per component (QuickJS: ~1 s, ~72 ms).
