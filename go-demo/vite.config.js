import { fileURLToPath, URL } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import laravel from "laravel-vite-plugin";
import { defineConfig } from "vite";

// go-demo's client bundle, built into go-demo/public/build from the repo
// root's node_modules: `bun run build:go-demo`. TBTOP_CLIENT points the
// admin client at a tbtop checkout's packages/client/src (the Go admin
// lives on tbtop's go branch, ahead of the npm release).
const local = (path) => fileURLToPath(new URL(path, import.meta.url));
const tbtopClient = process.env.TBTOP_CLIENT;
const clientAlias = tbtopClient
    ? [
          { find: "@tbtop/inertia-admin/styles.css", replacement: `${tbtopClient}/styles.css` },
          { find: /^@tbtop\/inertia-admin\/styles\/(.+)$/, replacement: `${tbtopClient}/styles/$1` },
          { find: "@tbtop/inertia-admin", replacement: `${tbtopClient}/index.ts` },
      ]
    : [];

export default defineConfig(({ isSsrBuild }) => ({
    root: local("."),
    plugins: [
        laravel({
            input: ["resources/js/app.tsx"],
            publicDirectory: "public",
            refresh: true,
        }),
        react(),
        tailwindcss(),
    ],
    resolve: {
        dedupe: ["react", "react-dom", "@inertiajs/react"],
        alias: [
            ...clientAlias,
            // The site client as a host gets it from npm, built from this source.
            { find: "@tbtop/cms-client", replacement: local("../resources/js/cms/index.ts") },
            { find: "@cms", replacement: local("../resources/js/cms") },
        ],
    },
    optimizeDeps: tbtopClient ? { exclude: ["@tbtop/inertia-admin"] } : {},
    // The server render (spike): one self-contained script that the cms's JS
    // engine runs inside the Go process, no Node: `bun run build:go-demo-ssr`.
    ssr: { noExternal: true, target: "webworker" },
    build: isSsrBuild
        ? { outDir: "bootstrap/ssr", emptyOutDir: true, minify: true, ssrManifest: false, rollupOptions: { output: { format: "iife", entryFileNames: "ssr.js" } } }
        : {},
}));
