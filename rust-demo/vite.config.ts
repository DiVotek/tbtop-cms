import { fileURLToPath, URL } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// The cms React package is read from the repo (`resources/js/cms`), as the PHP workbench does.
export default defineConfig({
    base: "/build/",
    plugins: [react(), tailwindcss()],
    build: {
        manifest: true,
        outDir: "public/build",
        rollupOptions: { input: ["resources/js/app.tsx", "resources/js/admin.tsx"] },
    },
    resolve: {
        // The cms sources live outside this app: resolve their packages from here.
        dedupe: ["react", "react-dom", "@inertiajs/react", "@tbtop/inertia-admin", "@json-render/core", "@json-render/react", "zod"],
        alias: { "@cms": fileURLToPath(new URL("../resources/js/cms", import.meta.url)) },
    },
});
