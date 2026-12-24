import { usePage } from "@inertiajs/react";
import { JSONUIProvider } from "@json-render/react";
import { type ComponentType, createContext, type ReactNode, useContext } from "react";
import { type CatalogLike, hasElements } from "./blockErrors";
import { catalog } from "./catalog";
import { CmsRenderer } from "./CmsRenderer";
import { registry } from "./registry";
import { SiteCode, type SiteCodeProps } from "./SiteCode";

/** `cms.shell` and `page.layout`: a Layout's resolve() output, its blocks fields as render specs. */
export interface LayoutProp<D = Record<string, unknown>> {
    key: string;
    data: D;
}

export type LayoutComponent<D = Record<string, unknown>> = ComponentType<{ data: D; children: ReactNode }>;

/** Layout data by layout key: the generated `LayoutData` (cms.generated.ts), else untyped. */
type LayoutDataMap = Record<string, unknown>;

export interface CmsLayouts<M extends LayoutDataMap = Record<string, Record<string, unknown>>> {
    /** Wraps every page; gets `cms.shell.data`. */
    shell?: LayoutComponent<M extends { shell: infer S } ? S : Record<string, unknown>>;
    /** By Layout key; gets `page.layout.data`. A key with no component renders the Shell alone. */
    layouts?: { [K in Exclude<keyof M, "shell">]?: LayoutComponent<M[K]> };
    /** What <CmsBlocks> draws with; default the package's own. Pass the host's generated ones. */
    catalog?: CatalogLike;
    registry?: Registry;
}

type Registry = Parameters<typeof JSONUIProvider>[0]["registry"];

const RenderContext = createContext<{ catalog: CatalogLike; registry: Registry }>({ catalog, registry });

export interface LayoutPageProps {
    page?: { layout?: LayoutProp | null };
    cms?: { shell?: LayoutProp; debug?: boolean };
    isPreview?: boolean;
    code?: unknown;
    [key: string]: unknown;
}

/** True inside withCmsLayouts' frame, which draws the site files' Shell: CmsPageContent draws it only outside one. */
export const SiteShellFramed = createContext(false);

/** The catalog and registry withCmsLayouts was given, else the package's own. */
export function useCmsRender(): { catalog: CatalogLike; registry: Registry } {
    return useContext(RenderContext);
}

/** A blocks field of a layout (`data.header`), drawn like the page's own blocks. */
export function CmsBlocks({ spec }: { spec: unknown }) {
    const { cms, isPreview } = usePage<LayoutPageProps>().props;
    const render = useCmsRender();

    if (!hasElements(spec)) {
        return null;
    }

    return (
        <JSONUIProvider registry={render.registry}>
            <CmsRenderer spec={spec} catalog={render.catalog} registry={render.registry} showErrors={isPreview === true || cms?.debug === true} />
        </JSONUIProvider>
    );
}

/**
 * Gives a page component an Inertia persistent layout: the Shell around the
 * page type's Layout around the page. A component keeps its state across
 * visits while the page keeps the same Layout key. Pass the generated
 * `LayoutData` as M to type each component's `data` by its layout key.
 */
export function withCmsLayouts<P extends object, M extends LayoutDataMap = Record<string, Record<string, unknown>>>(
    Page: ComponentType<P>,
    layouts: CmsLayouts<M>,
): ComponentType<P> & { layout: (page: ReactNode) => ReactNode } {
    const Wrapped = (props: P) => <Page {...props} />;
    Wrapped.displayName = `withCmsLayouts(${Page.displayName ?? Page.name ?? "Page"})`;
    Wrapped.layout = (page: ReactNode) => <CmsLayoutFrame layouts={layouts as CmsLayouts}>{page}</CmsLayoutFrame>;

    return Wrapped;
}

function CmsLayoutFrame({ layouts, children }: { layouts: CmsLayouts; children: ReactNode }) {
    const { page, cms, code } = usePage<LayoutPageProps>().props;
    const layout = page?.layout ?? null;
    const Layout = layout ? (layouts.layouts as Record<string, LayoutComponent | undefined> | undefined)?.[layout.key] : undefined;
    // A page drawn from site files brings its own Shell.
    const Shell = code ? undefined : layouts.shell;

    const inner = Layout && layout ? <Layout data={layout.data}>{children}</Layout> : children;

    // The site files' Shell is its own module, here in the persistent layout, so a visit keeps it mounted.
    const siteShell = (code as { shell?: SiteCodeProps } | undefined)?.shell;
    const framed = siteShell ? (
        <SiteCode props={siteShell}>{inner}</SiteCode>
    ) : Shell && cms?.shell ? (
        <Shell data={cms.shell.data}>{inner}</Shell>
    ) : (
        <>{inner}</>
    );

    return (
        <SiteShellFramed.Provider value={true}>
            <RenderContext.Provider value={{ catalog: layouts.catalog ?? catalog, registry: layouts.registry ?? registry }}>{framed}</RenderContext.Provider>
        </SiteShellFramed.Provider>
    );
}
