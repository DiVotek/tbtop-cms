# @tbtop/cms-client

The React site client of tbtop cms for an Inertia app: it draws a cms page's
blocks with the host's components, wraps pages in the cms layouts and writes
the page head. The admin is not in it: the cms serves its own admin client.

The version follows the Go module `github.com/DiVotek/tbtop-cms/go`: npm
`0.2.0` is the site client of Go `v0.2.0`. Bump both together.

```sh
bun add @tbtop/cms-client @inertiajs/react @json-render/core @json-render/react react zod
```

`react`, `@inertiajs/react`, `@json-render/*` and `zod` are peer dependencies:
the host's generated catalog and registry must use the same instances.

## Use

```tsx
// resources/js/pages/Cms/Page.tsx
import { CmsBlocks, CmsPageContent, DefaultShell, type LayoutComponent, withCmsLayouts } from "@tbtop/cms-client";
import type { LayoutData } from "../../cms/cms.generated";
import { catalog } from "../../cms/catalog";
import { registry } from "../../cms/registry";

const Promo: LayoutComponent<LayoutData["promo"]> = ({ data, children }) => (
    <>
        <CmsBlocks spec={data.banner} />
        {children}
    </>
);

export default withCmsLayouts<object, LayoutData>(CmsPageContent, {
    shell: DefaultShell,
    layouts: { promo: Promo },
    catalog,
    registry,
});
```

Without `catalog`/`registry` the page draws the stock blocks only
(`Fragment`, `Hero`, `ContactForm`). `cms:blocks:types` writes
`blocks.generated.ts`, `pages.generated.ts`, `cms.generated.ts` and, with a
`blocks/` folder next to them (or `--components <folder>`),
`registry.generated.ts`; a block without its component is left out with a
warning. Build the catalog and registry from it:

```ts
// resources/js/cms/catalog.ts
import { defineCatalog } from "@json-render/core";
import { schema } from "@json-render/react/schema";
import { z } from "zod";
import { blockCatalog } from "./registry.generated";

export const catalog = defineCatalog(schema, {
    components: { Fragment: { props: z.object({}), slots: ["default"], description: "" }, ...blockCatalog },
    actions: {},
});
```

A stock block the host registers still needs its file in `blocks/`:
`export { Hero } from "@tbtop/cms-client";`.

Turn on `serverHead` when the server renders the head (the Go cms does), so
`<CmsHead>` steps aside: `createInertiaApp({ serverHead: true, resolve, setup })`.

## Exports

| Export | What it is |
|---|---|
| `CmsPage` | The page in the default Shell, ready as an Inertia page component |
| `CmsPageContent` | The page without layouts, for `withCmsLayouts` |
| `withCmsLayouts(Page, { shell, layouts, catalog, registry })` | The Shell and the page type's Layout as an Inertia persistent layout |
| `CmsBlocks` | A layout's blocks field (`data.header`), drawn like the page's blocks |
| `DefaultShell` | Header links, footer links and copyright; its menus named in the site's language (en, uk, pl) |
| `CmsImage`, `MediaImage` | An `<img>` of a resolved media field: srcset, width, height, the editor's alt, lazy by default |
| `contactsOf(settings)`, `telOf` | The contacts of Settings → Site from `cms.settings`, blank rows dropped, a `tel:` value per phone |
| `CmsHead`, `Seo` | The page head from the `seo` prop |
| `CmsRenderer`, `useCmsRender` | The renderer that drops blocks it cannot draw, and the catalog/registry in use |
| `Hero`, `ContactForm`, `heroProps`, `contactFormProps` | The stock blocks and their props schemas |
| `catalog`, `registry` | The stock catalog and registry |

`cms.generated.ts` (written by `cms:blocks:types`) adds the hooks typed by the
host's own definitions: `useCms()` is the `cms` prop, `useSystemPath("cart")`
the URL of a live system page (it follows a renamed slug; null while the page
has none), so a site never spells `/cart` by hand.

## Develop

The source is `resources/js/cms` in this repository (`index.ts` is the public
API); `bun run build` here bundles it into `dist/`. `go/bin/release vX.Y.Z`
writes the version into `package.json` and tags `go/vX.Y.Z`; pushing the tag
runs `.github/workflows/cms-client.yml`, which publishes to npm.
