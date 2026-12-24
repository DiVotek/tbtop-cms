import { Link, usePage } from "@inertiajs/react";
import { JSONUIProvider } from "@json-render/react";
import { type CSSProperties, useContext } from "react";
import { hasElements, type RenderSpec } from "./blockErrors";
import { CmsHead, type Seo } from "./CmsHead";
import { SiteCode, type SiteCodeProps } from "./SiteCode";
import { type LayoutComponent, SiteShellFramed, useCmsRender, withCmsLayouts } from "./CmsLayout";
import { CmsRenderer } from "./CmsRenderer";

export interface CmsPageProps {
    page?: { id: number | null; heading?: string | null };
    render: RenderSpec;
    seo: Seo;
    isPreview?: boolean;
    path?: string | null;
    /** A page drawn from the site files an agent writes: its modules, layout included. */
    code?: SiteCodeProps;
    cms?: { debug?: boolean; locale?: string; strings?: { previewBanner?: string } };
    [key: string]: unknown;
}

const bannerStyle: CSSProperties = {
    position: "sticky",
    top: 0,
    zIndex: 9999,
    padding: "6px 12px",
    background: "#1f2937",
    color: "#ffffff",
    fontSize: "12px",
    textAlign: "center",
};

/** The spec's root draws something: an empty Fragment, or no spec at all, does not. */
function hasBlocks(spec: unknown): boolean {
    if (!hasElements(spec)) {
        return false;
    }
    const root = (spec.elements as Record<string, { children?: unknown[] } | undefined>)[spec.root];

    return Array.isArray(root?.children) && root.children.length > 0;
}

/** The page itself, without layouts: wrap it with withCmsLayouts() for your own Shell and Layouts. */
export function CmsPageContent() {
    const { page, render, seo, isPreview, path, cms, code } = usePage<CmsPageProps>().props;
    const { catalog, registry } = useCmsRender();
    const isFramed = useContext(SiteShellFramed);
    // A 404/500 with no error page in the database comes with no blocks, only a heading (FallbackProps);
    // an error page (no path of its own) whose editor added no blocks shows its heading the same way.
    const isErrorPage = page?.id === null || (path === null && !hasBlocks(render));
    // A page drawn from site files shows its heading itself, if it wants one.
    const fallbackHeading = isErrorPage && !code ? page?.heading : null;

    return (
        <>
            <CmsHead seo={seo} />
            {isPreview ? <div style={bannerStyle}>{cms?.strings?.previewBanner ?? "Draft preview — this page is not published."}</div> : null}
            {fallbackHeading ? <h1>{fallbackHeading}</h1> : null}
            {code ? (
                code.shell && !isFramed ? (
                    <SiteCode props={code.shell}>
                        <SiteCode props={code} />
                    </SiteCode>
                ) : (
                    <SiteCode props={code} />
                )
            ) : (
                <JSONUIProvider registry={registry}>
                    <CmsRenderer spec={render} catalog={catalog} registry={registry} showErrors={isPreview === true || cms?.debug === true} />
                </JSONUIProvider>
            )}
        </>
    );
}

/** A resolved link field (`{href, type, label}`); null when left empty. */
type ShellLink = { link?: { href: string; type: string; label?: string | null } | null };

function ShellNav({ items, label }: { items: unknown; label: string }) {
    const links = (Array.isArray(items) ? (items as ShellLink[]) : []).flatMap((item) => (item.link ? [item.link] : []));
    if (links.length === 0) {
        return null;
    }

    return (
        <nav aria-label={label}>
            {links.map((link) =>
                // A page link is a visit, so the persistent Shell keeps its state; anything else leaves the site.
                link.type === "page" ? (
                    <Link key={link.href} href={link.href}>
                        {link.label ?? link.href}
                    </Link>
                ) : (
                    <a key={link.href} href={link.href}>
                        {link.label ?? link.href}
                    </a>
                ),
            )}
        </nav>
    );
}

/** The default Shell's landmark names for a screen reader, in the languages the packages ship; others read en. */
const shellLabels: Record<string, { main: string; footer: string }> = {
    en: { main: "Main", footer: "Footer" },
    uk: { main: "Головне меню", footer: "Меню у підвалі" },
    pl: { main: "Menu główne", footer: "Menu w stopce" },
};

/** The default Shell: its header links above the page, footer links and copyright below. */
export const DefaultShell: LayoutComponent = ({ data, children }) => {
    const { cms } = usePage<CmsPageProps>().props;
    const labels = shellLabels[(cms?.locale ?? "en").split("-")[0]] ?? shellLabels.en;

    return (
        <>
            <header>
                <ShellNav items={data.header_links} label={labels.main} />
            </header>
            {children}
            <footer>
                <ShellNav items={data.footer_links} label={labels.footer} />
                {typeof data.copyright === "string" && data.copyright !== "" ? <p>{data.copyright}</p> : null}
            </footer>
        </>
    );
};

export default withCmsLayouts(CmsPageContent, { shell: DefaultShell });
