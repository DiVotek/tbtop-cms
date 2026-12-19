import * as React from "react";
import { type ComponentType, lazy, Suspense } from "react";
import * as jsxRuntime from "react/jsx-runtime";

/**
 * The modules a live component imports, from the host bundle: its compiled module reads them off
 * globalThis.__tbtopLive (the cms compiles `import { useState } from "react"` to that), so the page has one
 * React, not two.
 */
const shared = globalThis as typeof globalThis & {
    __tbtopLive?: Record<string, unknown> & { components?: Record<string, ComponentType<Record<string, unknown>>> };
};
shared.__tbtopLive ??= { react: React, "react/jsx-runtime": jsxRuntime };

/**
 * Lets live components import one of the host's modules, such as its UI kit: call it in the client entry and in the
 * server entry with the same name as the cms's Config.LiveModules.
 */
export function registerLiveModule(name: string, module: unknown) {
    (shared.__tbtopLive as Record<string, unknown>)[name] = module;
}

export interface LiveComponentProps {
    /** The block kind, the component's name. */
    kind: string;
    /** The compiled module's URL, /_cms/ui/<hash>.js; a new source is a new URL. */
    src: string;
    /** Its Tailwind stylesheet, /_cms/ui/<hash>.css: the classes in its source, on the host's theme. */
    css?: string;
    /** The block's props: its fields, then what its loader returned. */
    props: Record<string, unknown>;
}

const modules = new Map<string, ComponentType<Record<string, unknown>>>();

function component(src: string) {
    let found = modules.get(src);
    if (found === undefined) {
        found = lazy(() => import(/* @vite-ignore */ src));
        modules.set(src, found);
    }

    return found;
}

/** A live component: a block the cms compiled from source an agent wrote, imported at runtime. */
export function LiveComponent({ props }: { props: LiveComponentProps }) {
    // The cms's server render loads the component's SSR build before the page, so it renders in place there;
    // the browser imports it, and until then keeps the server's HTML of this Suspense boundary.
    const Live = shared.__tbtopLive?.components?.[props.src] ?? component(props.src);

    return (
        <Suspense fallback={null}>
            {/* React hoists it into the head once per href and holds the block until it has loaded. */}
            {props.css ? <link rel="stylesheet" href={props.css} precedence="tbtop-live" /> : null}
            <div data-live-component={props.kind}>
                <Live {...props.props} />
            </div>
        </Suspense>
    );
}
