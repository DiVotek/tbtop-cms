// Plays the agent against a running go-demo: BASE=http://127.0.0.1:8097 TOKEN=… bun go-demo/site-code/run.ts
// Writes ./site through MCP, publishes it, and checks what the site answers.
import { readdirSync, readFileSync } from "node:fs";

const base = process.env.BASE ?? "http://127.0.0.1:8097";
const site = `${import.meta.dir}/site`;

async function call(name: string, args: object = {}) {
    const started = performance.now();
    const res = await fetch(`${base}/api/admin/mcp`, {
        method: "POST",
        headers: { "Content-Type": "application/json", Accept: "application/json, text/event-stream", Authorization: `Bearer ${process.env.TOKEN}` },
        body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name, arguments: args } }),
    });
    const { result, error } = await res.json();
    if (error) throw new Error(`${name}: ${JSON.stringify(error)}`);
    const text = result.content[0].text;
    let body: any = text;
    try { body = JSON.parse(text); } catch {}
    return { body, isError: result.isError === true, ms: Math.round(performance.now() - started) };
}
let failed = 0;
function check(what: string, ok: boolean, detail: unknown = "") {
    if (!ok) failed++;
    console.log(ok ? "ok  " : "FAIL", what, ok ? "" : JSON.stringify(detail)?.slice(0, 900));
}
const html = async (url: string) => (await fetch(url.startsWith("http") ? url : base + url)).text();
const pageJSON = (body: string) => JSON.parse(body.match(/<script[^>]*data-page[^>]*>([\s\S]*?)<\/script>/)?.[1] ?? "{}");

const pages = (await call("cms_list_pages", { details: true })).body.data as any[];
const home = pages.find((p) => p.type === "home" || p.url?.en === `${base}/` || p.url?.en === base) ?? pages.find((p) => p.system_key === "home");
const article = pages.find((p) => p.type === "article" && p.status === "published");
console.log("home", home?.id, "article", article?.id, article?.url?.en);
const articlePath = new URL(article.url.en).pathname;

const names: Record<string, string> = { "pages/home.tsx": `pages/${home.id}.tsx`, "pages/article.tsx": `pages/${article.id}.en.tsx` };
const current = (await call("cms_list_files")).body.data as any[];
const files = (readdirSync(site, { recursive: true }) as string[]).filter((p) => /\.(tsx|css)$/.test(p)).map((p) => {
    const path = names[p] ?? p;
    // A new comment, so that a second run has something to publish.
    const mark = path === "theme.css" ? `\n/* ${Date.now()} */\n` : "";
    return { path, source: readFileSync(`${site}/${p}`, "utf8").replace("ARTICLE", String(article.id)) + mark, lock_version: current.find((f) => f.path === path)?.lock_version };
});
const before = await html("/");
const write = await call("cms_write_files", { files });
check(`write ${files.length} files (${write.ms} ms), ${write.body.pages_affected} pages affected`, !write.isError, write.body);
check("no React warnings", write.body.warnings?.length === 0, write.body.warnings);
check("drafts are not on the site", (await html("/")).includes("We make furniture") === before.includes("We make furniture"));
const preview = write.body.previews.find((p: any) => p.page === home.id).urls.en;
check("the draft preview shows them", (await html(preview)).includes("We make furniture"));
check("an unsigned ?draft=1 does not", !pageJSON(await html("/?draft=1")).props?.isPreview);
const publish = await call("cms_publish_files", { note: "first", paths: files.map((f) => f.path) });
check(`publish (${publish.ms} ms)`, !publish.isError, publish.body);

const en = await html("/");
check("home is server-rendered", en.includes('data-server-rendered="true"') && />We make furniture<\/h1>/.test(en), en.slice(en.indexOf("<body"), 1500));
check("link(id) is the article's URL", en.includes(`href="${articlePath}"`));
check("home in Ukrainian", (await html("/uk")).includes("Робимо меблі"));
const art = await html(articlePath);
check("article: template, code and Faq inside the text", /<h1[^>]*>/.test(art) && art.includes("picked by three things") && art.includes("Which fabric?"));
const other = pages.find((p) => p.type === "article" && p.id !== article.id && p.status === "published");
if (other) check("an article without code shows its body in the template", (await html(new URL(other.url.en).pathname)).includes("Built by an agent"));

const inUse = (await call("cms_read_files", { paths: ["components/Faq.tsx", "ui/Button.tsx"] })).body.data;
const broken = await call("cms_write_files", { files: [{ path: "components/Faq.tsx", lock_version: inUse[0].lock_version, source: "export default ({ items }: { items: any }) => (undefined as any).x" }] });
check("a Faq that throws is refused, with the pages it breaks", broken.isError && JSON.stringify(broken.body).includes(`page ${home.id} (en)`), broken.body);
const removed = await call("cms_write_files", { files: [{ path: "components/Faq.tsx", source: null, lock_version: inUse[0].lock_version }] });
check("a file in use cannot be deleted", removed.isError && JSON.stringify(removed.body).includes("does not exist"), removed.body);

// Types: needs CMS_TSC on the server.
if (write.body.types_checked) {
    const listed = (await call("cms_read_files", { paths: ["components/Faq.tsx"], types: true })).body.data as any[];
    const signature = listed[0].types ?? "";
    check("types show a component's props", signature.includes("q: string"), signature);
    const refused = async (what: string, source: string, want: string, path = "components/Try.tsx", lock_version?: number) => {
        const res = await call("cms_write_files", { files: [{ path, source, lock_version }] });
        check(`${what} (${res.ms} ms)`, res.isError && JSON.stringify(res.body).includes(want), res.body);
    };
    await refused("a misspelled prop", 'import Faq from "@site/components/Faq";\nexport default () => <Faq itmes={[]} />;', "components/Try:2:");
    await refused("a missing prop", 'import Faq from "@site/components/Faq";\nexport default () => <Faq />;', "'items' is missing");
    await refused("a wrong prop of the host's UI kit", 'import { Button } from "@site/ui";\nexport default () => <Button variant="huge">x</Button>;', "huge");
    await refused("a wrong argument of a data function", 'import { latestPosts } from "@site/data";\nexport const data = () => ({ p: latestPosts({ limt: 3 }) });\nexport default () => null;', "limt");
    await refused("a renamed prop, at the page that still uses the old name", inUse[0].source.replace("{ items }: { items:", "{ rows: items }: { rows:"), `pages/${home.id}:`, "components/Faq.tsx", inUse[0].lock_version);
}

const oldModules = pageJSON(en).props.code.modules as string[];
const two = await call("cms_write_files", {
    files: [
        { path: "components/Faq.tsx", lock_version: inUse[0].lock_version, source: inUse[0].source.replace('data-faq="v1"', 'data-faq="v2"') },
        { path: "ui/Button.tsx", lock_version: inUse[1].lock_version, source: inUse[1].source.replace("rounded-lg", "rounded-full") },
    ],
});
check(`edit Faq and Button together (${two.ms} ms), ${two.body.pages_affected} pages affected`, !two.isError, two.body);
const second = await call("cms_publish_files", { note: "faq v2, round buttons", paths: ["components/Faq.tsx", "ui/Button.tsx"] });
const en2 = await html("/");
check("both are on the home page", en2.includes('data-faq="v2"') && en2.includes("rounded-full"));
check("the Faq is new in the article too", (await html(articlePath)).includes('data-faq="v2"'));
const newModules = pageJSON(en2).props.code.modules as string[];
console.log("    modules kept:", newModules.filter((m) => oldModules.includes(m)).length, "of", newModules.length);
const back = await call("cms_rollback_files", { release: publish.body.release });
check("rollback", !back.isError && (await html("/")).includes('data-faq="v1"'), back.body);
check("modules of the release before still load", (await Promise.all(newModules.map((m) => fetch(base + m)))).every((r) => r.status === 200));
console.log("    releases:", publish.body.release, second.body.release, back.body.release, "old module:", newModules.at(-1));
process.exit(failed ? 1 : 0);
