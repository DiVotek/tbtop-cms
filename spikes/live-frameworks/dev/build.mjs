// The developer's build: the runtime, the primitives and the action helper as
// prebuilt modules. The cms serves dist/browser through an import map and loads
// dist/server into QuickJS; agents' components may import only these.
import * as esbuild from "esbuild";
import { compile } from "svelte/compiler";
import fs from "node:fs";
import path from "node:path";

const out = "dist";
fs.rmSync(out, { recursive: true, force: true });

const sveltePlugin = (generate) => ({
  name: "svelte",
  setup(b) {
    b.onLoad({ filter: /\.svelte$/ }, (a) => {
      const r = compile(fs.readFileSync(a.path, "utf8"), { filename: a.path, generate, runes: true });
      return { contents: r.js.code, loader: "js", resolveDir: path.dirname(a.path) };
    });
  },
});
const prod = { "process.env.NODE_ENV": '"production"' };

// Browser: one split build per framework, so every entry shares one runtime instance.
await esbuild.build({
  entryPoints: {
    svelte: "svelte", "internal-client": "svelte/internal/client", "disclose-version": "svelte/internal/disclose-version",
    "init-operations": "svelte/internal/init-operations", "flags-legacy": "svelte/internal/flags/legacy", "flags-async": "svelte/internal/flags/async",
  },
  bundle: true, splitting: true, format: "esm", minify: true, platform: "browser", conditions: ["browser"], define: prod,
  outdir: `${out}/browser/svelte`,
});
await esbuild.build({
  entryPoints: { ui: "dev/ui/svelte/index.js" }, bundle: true, format: "esm", minify: true, platform: "browser",
  external: ["svelte", "svelte/*"], plugins: [sveltePlugin("client")], define: prod, outdir: `${out}/browser/svelte`,
});
await esbuild.build({
  entryPoints: { preact: "preact", hooks: "preact/hooks", "jsx-runtime": "preact/jsx-runtime", compat: "preact/compat" },
  bundle: true, splitting: true, format: "esm", minify: true, platform: "browser", define: prod, outdir: `${out}/browser/preact`,
});
await esbuild.build({
  entryPoints: { ui: "dev/ui/preact/index.jsx" }, bundle: true, format: "esm", minify: true, platform: "browser", jsx: "automatic", jsxImportSource: "preact",
  external: ["preact", "preact/*"], define: prod, outdir: `${out}/browser/preact`,
});
await esbuild.build({
  entryPoints: { uisdk: "dev/ui/preact/uisdk.js" }, bundle: true, format: "esm", minify: true, platform: "browser", conditions: ["browser"],
  alias: { react: "preact/compat", "react-dom": "preact/compat", "react-dom/client": "preact/compat", "react/jsx-runtime": "preact/jsx-runtime", "react/jsx-dev-runtime": "preact/jsx-runtime" }, external: ["preact", "preact/hooks", "preact/jsx-runtime", "preact/compat"], define: prod, outdir: `${out}/browser/preact`,
});
await esbuild.build({ entryPoints: { actions: "dev/actions.js" }, bundle: true, format: "esm", minify: true, outdir: `${out}/browser` });

// Server: one script per framework that puts the modules on globalThis.__vendor.
fs.mkdirSync("dev/.entry", { recursive: true });
fs.writeFileSync("dev/.entry/svelte-server.js", `
import * as server from "svelte/internal/server"; import * as render from "svelte/server"; import * as svelte from "svelte";
import * as ui from "../ui/svelte/index.js"; import * as actions from "../actions.js";
globalThis.__vendor = { "svelte/internal/server": server, "svelte/server": render, svelte, "@site/ui": ui, "@site/actions": actions,
  "svelte/internal/disclose-version": {}, "svelte/internal/init-operations": {}, "svelte/internal/flags/legacy": {}, "svelte/internal/flags/async": {} };
`);
fs.writeFileSync("dev/.entry/preact-server.js", `
import * as preact from "preact"; import * as hooks from "preact/hooks"; import * as jsx from "preact/jsx-runtime";
import * as rts from "preact-render-to-string"; import * as ui from "../ui/preact/index.jsx"; import * as actions from "../actions.js";
import * as uisdk from "../ui/preact/uisdk.js";
globalThis.__vendor = { "@site/ui-sdk": uisdk, preact, "preact/hooks": hooks, "preact/jsx-runtime": jsx, "preact-render-to-string": rts, "@site/ui": ui, "@site/actions": actions };
`);
fs.writeFileSync("dev/.entry/svelte-compiler.js", `import { compile } from "svelte/compiler"; globalThis.__svelteCompiler = { compile };`);
for (const [name, extra] of [["svelte-server", { plugins: [sveltePlugin("server")] }], ["preact-server", { jsx: "automatic", jsxImportSource: "preact", alias: { react: "preact/compat", "react-dom": "preact/compat", "react-dom/client": "preact/compat", "react/jsx-runtime": "preact/jsx-runtime", "react/jsx-dev-runtime": "preact/jsx-runtime" } }], ["svelte-compiler", {}]]) {
  await esbuild.build({ entryPoints: [`dev/.entry/${name}.js`], bundle: true, format: "iife", minify: true, platform: "neutral", mainFields: ["module", "main"], define: prod, outfile: `${out}/server/${name}.js`, ...extra });
}
for (const f of fs.readdirSync(`${out}/server`)) console.log(f, fs.statSync(`${out}/server/${f}`).size);
