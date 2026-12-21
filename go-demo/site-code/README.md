# An example front as site code

`site/` is what an agent would write: a Shell, an article template, two pages,
components and a theme. How it works: [Site code](../../go/README.md#site-code).

`run.ts` plays the agent against a running go-demo. It writes `site/` through
MCP, publishes it, and checks the pages, the draft preview, the refusals, a
two-file edit and a rollback. Start go-demo with `INERTIA_SSR=true` and a free
`INERTIA_SSR_URL`, issue a token with `cms:api-token`, then

    BASE=http://127.0.0.1:8097 TOKEN=... bun go-demo/site-code/run.ts

The type checks run when the server has them: `bun install` here, and
`CMS_TSC=$PWD/node_modules/@typescript/typescript-<os>-<arch>/lib/tsc`.
