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

| | Svelte 5.61 | Preact 10.29 |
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
