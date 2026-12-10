import { defineConfig } from "tsdown";

// The source is resources/js/cms (shared with the PHP workbench and go-demo);
// its index.ts is the package's public API. One ESM file and one .d.ts, peers
// left as imports.
export default defineConfig({
    entry: { index: "../../resources/js/cms/index.ts" },
    format: "esm",
    platform: "neutral",
    target: "es2022",
    dts: true,
    clean: true,
    tsconfig: "tsconfig.json",
    deps: { neverBundle: [/^react($|\/)/, /^@inertiajs\/react/, /^@json-render\//, /^zod($|\/)/] },
});
