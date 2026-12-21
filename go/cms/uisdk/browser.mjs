// The browser half of gen.go: every @ui-sdk/react entry as an ES module with
// shared chunks. Rolldown, not esbuild, whose splitting made a button load
// 119 KB gzip instead of 24. `bun browser.mjs OUT` from this folder.
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { rolldown } from "../../../node_modules/rolldown/dist/index.mjs";

const out = process.argv[2];
const root = new URL("../../../", import.meta.url).pathname;
const { exports } = JSON.parse(readFileSync(`${root}node_modules/@ui-sdk/react/package.json`, "utf8"));
const names = Object.keys(exports).map((k) => k.slice(2)).filter((n) => /^[a-z-]+$/.test(n));
// React comes off the host bundle, so the page has one copy.
const shared = ["react", "react/jsx-runtime", "react-dom"];
const shim = {
    name: "shim",
    resolveId: (id) => (shared.includes(id) ? `\0${id}` : null),
    load: (id) => (shared.includes(id.slice(1)) ? `module.exports = globalThis.__tbtopSite[${JSON.stringify(id.slice(1))}];` : null),
};
const bundle = await rolldown({
    cwd: root,
    input: Object.fromEntries(names.map((n) => [n, `@ui-sdk/react/${n}`])),
    platform: "browser",
    plugins: [shim],
    // Only "use client" directives, one warning per file.
    checks: { moduleLevelDirective: false },
    transform: { define: { "process.env.NODE_ENV": '"production"' } },
});
const { output } = await bundle.generate({ format: "esm", minify: true, entryFileNames: "[name].js", chunkFileNames: "c-[hash].js" });
mkdirSync(out, { recursive: true });
const chunks = Object.fromEntries(output.filter((o) => o.type === "chunk").map((o) => [o.fileName, o]));
for (const [file, chunk] of Object.entries(chunks)) {
    writeFileSync(`${out}/${file}`, chunk.code);
}
/** What an entry loads with it, for modulepreload. */
function needs(file, seen = new Set()) {
    if (chunks[file] && !seen.has(file)) {
        seen.add(file);
        for (const i of chunks[file].imports) needs(i, seen);
    }

    return [...seen];
}
const entries = names.map((n) => [n, { files: needs(`${n}.js`), exports: chunks[`${n}.js`].exports.toSorted() }]);
writeFileSync(`${out}/entries.json`, JSON.stringify(Object.fromEntries(entries)));
