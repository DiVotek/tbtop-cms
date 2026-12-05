import { fileURLToPath, URL } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// The cms admin client the Go cms embeds (go/cms/client/bundle): the tbtop
// admin client plus resources/js/cms/admin. Build it with go/bin/build-admin-client,
// which points TBTOP_CLIENT at packages/client/src of the tbtop commit go.mod pins.
const here = (path) => fileURLToPath(new URL(path, import.meta.url));
const tbtopClient = process.env.TBTOP_CLIENT;
if (!tbtopClient) {
    throw new Error("TBTOP_CLIENT is not set: build with go/bin/build-admin-client");
}

export default defineConfig({
    root: here("../../../resources/js/cms/admin"),
    base: "./",
    plugins: [react(), tailwindcss()],
    resolve: {
        dedupe: ["react", "react-dom", "@inertiajs/react"],
        alias: [
            { find: "@tbtop/inertia-admin/styles.css", replacement: `${tbtopClient}/styles.css` },
            { find: /^@tbtop\/inertia-admin\/styles\/(.+)$/, replacement: `${tbtopClient}/styles/$1` },
            { find: "@tbtop/inertia-admin", replacement: `${tbtopClient}/index.ts` },
        ],
    },
    build: {
        outDir: here("bundle"),
        emptyOutDir: true,
        manifest: true,
        sourcemap: false,
        rollupOptions: { input: here("../../../resources/js/cms/admin/client.tsx") },
    },
});
