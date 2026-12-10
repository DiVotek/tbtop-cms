import "@tbtop/inertia-admin/styles.css";
// The cms `link` field (page picker, per-locale text).
import "@cms/admin/link/linkField";
// The cms `collection` field (mode, how many, entries picked by hand).
import "@cms/admin/collection/collectionField";
import { createInertiaApp } from "@inertiajs/react";
import { AdminErrorPage, AdminPage } from "@tbtop/inertia-admin";
import { createRoot } from "react-dom/client";

void createInertiaApp({
    title: (title) => (title ? `${title} · tbtop cms` : "tbtop cms"),
    resolve: (name) => (name === "admin/error" ? AdminErrorPage : AdminPage),
    setup({ el, App, props }) {
        createRoot(el).render(<App {...props} />);
    },
});
