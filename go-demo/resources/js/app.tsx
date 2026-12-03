import "@tbtop/inertia-admin/styles.css";

import { createInertiaApp, type ResolvedComponent } from "@inertiajs/react";
import { AdminErrorPage, AdminPage } from "@tbtop/inertia-admin";
import "@cms/admin/blocks";
import { createRoot } from "react-dom/client";

// The go-demo's client: the tbtop admin and the cms site page, as the PHP
// workbench's app.tsx.
createInertiaApp({
    // The Go cms renders the page's head on the server and ships it as the
    // head prop: client visits keep it, and CmsHead steps aside.
    serverHead: true,
    resolve: (name) => {
        if (name === "admin/page") {
            return AdminPage as ResolvedComponent;
        }

        if (name === "admin/error") {
            return AdminErrorPage as ResolvedComponent;
        }

        const pages = import.meta.glob<{ default: ResolvedComponent }>(
            "./pages/**/*.tsx",
        );

        return pages[`./pages/${name}.tsx`]().then((module) => module.default);
    },
    setup({ el, App, props }) {
        createRoot(el).render(<App {...props} />);
    },
});
