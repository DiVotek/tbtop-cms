import * as React from "react";
import { Link } from "@inertiajs/react";
import { type ComponentType, lazy, type ReactNode, Suspense, useEffect, useState } from "react";
import * as jsxRuntime from "react/jsx-runtime";
import * as ReactDOM from "react-dom";

/**
 * The modules a page written as code imports, from the host bundle: its compiled module reads them off
 * globalThis.__tbtopSite (the cms compiles `import { useState } from "react"` to that), so the page has one
 * React, not two.
 */
const shared = globalThis as typeof globalThis & {
    __tbtopSite?: Record<string, unknown> & { components?: Record<string, ComponentType<Record<string, unknown>>> };
};
shared.__tbtopSite ??= { react: React, "react/jsx-runtime": jsxRuntime, "react-dom": ReactDOM };
// @tbtop/site's Link: an Inertia visit, so the Shell stays mounted and only the page changes.
shared.__tbtopSite.Link ??= Link;

/**
 * Lets site files import one of the host's modules, such as its UI kit: call it in the client entry and in the
 * server entry with the same name as the cms's SiteCodeConfig.Modules.
 */
export function registerSiteModule(name: string, module: unknown) {
    (shared.__tbtopSite as Record<string, unknown>)[name] = module;
}

/**
 * The server entry's half of the cms's check of a site file: with it, the cms renders the pages a save
 * changes, and the agent gets what threw. Pass react-dom/server's renderToString.
 */
export function installSiteSSR(render: (node: React.ReactElement) => string) {
    (globalThis as Record<string, unknown>).__renderSite = (src: string, props: string) => {
        const Live = shared.__tbtopSite?.components?.[src];
        if (Live === undefined) {
            throw new Error(`no module at ${src}`);
        }

        return render(React.createElement(Live, JSON.parse(props) as Record<string, unknown>));
    };
}

export interface SiteCodeProps {
    /** Which page it is, for error messages. */
    kind: string;
    /** The compiled module's URL, /_cms/ui/<hash>.js; a new source is a new URL. */
    src: string;
    /** Its Tailwind stylesheet, /_cms/ui/<hash>.css: the classes in its source, on the host's theme. */
    css?: string;
    /** Every module src imports, in load order, itself last. */
    modules?: string[];
    /** The files of @ui-sdk/react those modules import. */
    preload?: string[];
    /** What each file's data() returned, the page's row and the URLs its files link to. */
    props: Record<string, unknown>;
    /** The Shell's own module, around the page: it stays mounted across visits. */
    shell?: SiteCodeProps;
}

type Live = ComponentType<Record<string, unknown>>;

const modules = new Map<string, Live>();
/** The modules the browser has imported, by URL: rendered at once, with no Suspense. */
const loaded = new Map<string, Live>();
const loading = new Map<string, Promise<void>>();

function component(src: string) {
    let found = modules.get(src);
    if (found === undefined) {
        found = lazy(() => load(src).then(() => ({ default: loaded.get(src) as Live })));
        modules.set(src, found);
    }

    return found;
}

function load(src: string): Promise<void> {
    let pending = loading.get(src);
    if (pending === undefined) {
        pending = import(/* @vite-ignore */ src).then((m: { default: Live }) => {
            loaded.set(src, m.default);
        });
        loading.set(src, pending);
    }

    return pending;
}

/**
 * What each slot (the page, the Shell) showed last. Inertia swaps the page at once and remounts it, so a page whose
 * module is still loading shows the last one until it has, instead of an empty screen.
 */
const shown = new Map<string, { Live: Live; props: Record<string, unknown> }>();

function useModule(src: string): Live | undefined {
    const [, ready] = useState(0);
    const live = loaded.get(src);
    useEffect(() => {
        if (live === undefined) {
            let current = true;
            void load(src).then(() => current && ready((n) => n + 1));

            return () => {
                current = false;
            };
        }
    }, [src, live]);

    return live;
}

const guards = new WeakMap<object, ComponentType<Record<string, unknown>>>();

/**
 * On the server a throw inside the Suspense boundary only turns the page into a client render, silently: call the
 * component as a function (the server renders once, so its hooks stay in order) and tell the cms what threw.
 */
function serverGuard(kind: string, Live: ComponentType<Record<string, unknown>>) {
    let guard = guards.get(Live);
    if (guard === undefined) {
        guard = (p: Record<string, unknown>) => {
            try {
                return (Live as (p: Record<string, unknown>) => React.ReactNode)(p);
            } catch (error) {
                console.error(`[site ${kind}]`, error);
                throw error;
            }
        };
        guards.set(Live, guard);
    }

    return guard;
}

/** A page the cms compiled from TSX files an agent wrote, or its Shell around children, imported at runtime. */
export function SiteCode({ props, children }: { props: SiteCodeProps; children?: ReactNode }) {
    const slot = props.kind === "shell" ? "shell" : "page";
    // The cms's server render loads the component's SSR build before the page, so it renders in place there;
    // the browser imports it, and until then keeps the server's HTML of this Suspense boundary.
    const onServer = shared.__tbtopSite?.components?.[props.src];
    const imported = useModule(props.src);
    const previous = shown.get(slot);
    let Live: Live;
    let liveProps = props.props;
    if (onServer) {
        Live = serverGuard(props.kind, onServer);
    } else if (imported) {
        Live = imported;
        shown.set(slot, { Live, props: props.props });
    } else if (previous) {
        // A visit to a page whose module is loading: the last page stays until it has.
        ({ Live, props: liveProps } = previous);
    } else {
        Live = component(props.src);
    }

    return (
        <Suspense fallback={null}>
            {/* React hoists it into the head once per href and holds the block until it has loaded. */}
            {props.css ? <link rel="stylesheet" href={props.css} precedence="tbtop-site" /> : null}
            {[...(props.modules ?? []), ...(props.preload ?? [])].map((href) => (
                <link key={href} rel="modulepreload" href={href} />
            ))}
            <div data-site-code={props.kind}>
                <Live {...liveProps}>{children}</Live>
            </div>
        </Suspense>
    );
}
