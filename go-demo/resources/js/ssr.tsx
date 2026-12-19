import { createInertiaApp, type ResolvedComponent } from "@inertiajs/react";
import { installLiveSSR, registerLiveModule } from "@tbtop/cms-client";
import { renderToString } from "react-dom/server";
import * as ui from "./site/ui";

registerLiveModule("@site/ui", ui);
installLiveSSR(renderToString);

// The go-demo's server render, run inside the Go process by the cms's JS
// engine (spike): globalThis.__inertiaRender(page) answers Inertia's
// {head, body}, the same pair its Node SSR server answers.
const pages = import.meta.glob<{ default: ResolvedComponent }>("./pages/**/*.tsx", { eager: true });

(globalThis as Record<string, unknown>).__inertiaRender = (page: object) =>
    createInertiaApp({
        page: page as never,
        render: renderToString,
        serverHead: true,
        resolve: (name) => pages[`./pages/${name}.tsx`].default,
        setup: ({ App, props }) => <App {...props} />,
    });
