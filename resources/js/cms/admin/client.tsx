import "./client.css";
import "./blocks";

import { createInertiaApp, type ResolvedComponent } from "@inertiajs/react";
import { AdminErrorPage, AdminPage } from "@tbtop/inertia-admin";
import { createRoot } from "react-dom/client";

// The cms admin client: the tbtop admin client with the cms field clients and
// blocks registered (./blocks). The Go cms embeds its build and the panel
// serves it, so a cms host needs no client build for the admin.
const components: Record<string, ResolvedComponent> = {
    "admin/page": AdminPage as ResolvedComponent,
    "admin/error": AdminErrorPage as ResolvedComponent,
};

createInertiaApp({
    serverHead: true,
    resolve: (name) => {
        const component = components[name];
        if (!component) {
            throw new Error(`The cms admin client has no page component ${name}`);
        }

        return component;
    },
    setup({ el, App, props }) {
        createRoot(el).render(<App {...props} />);
    },
});
