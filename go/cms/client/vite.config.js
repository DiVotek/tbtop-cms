import { fileURLToPath, URL } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// The cms admin plugin the Go cms embeds (go/cms/client/bundle): the cms field
// clients and blocks, built on top of the tbtop admin client, whose import map
// provides the modules below. Build it with go/bin/build-admin-client, which
// points TBTOP_CLIENT at packages/client/src of the tbtop commit go.mod pins
// (for plugin.css, the admin's tokens and variants).
const here = (path) => fileURLToPath(new URL(path, import.meta.url));
const tbtopClient = process.env.TBTOP_CLIENT;
if (!tbtopClient) {
    throw new Error("TBTOP_CLIENT is not set: build with go/bin/build-admin-client");
}
// Drops the rules the admin's stylesheet already has (see plugin.mjs).
const { adminPluginCss } = await import(`${tbtopClient}/../standalone/plugin.mjs`);
const shared = ["react", "react-dom", "react-dom/client", "react/jsx-runtime", "@inertiajs/react", "@tbtop/inertia-admin"];

export default defineConfig({
    root: here("../../../resources/js/cms/admin"),
    base: "./",
    plugins: [react(), tailwindcss(), adminPluginCss()],
    resolve: {
        alias: [{ find: "@tbtop/inertia-admin/plugin.css", replacement: `${tbtopClient}/plugin.css` }],
    },
    build: {
        outDir: here("bundle"),
        emptyOutDir: true,
        manifest: true,
        sourcemap: false,
        rollupOptions: { input: here("../../../resources/js/cms/admin/plugin.ts"), external: shared },
    },
});
