import type { EditorState } from "@codemirror/state";
import { router } from "@inertiajs/react";
import { Badge, Button, defineBlock, Input, type RenderProps, Spinner, useClient } from "@tbtop/inertia-admin";
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { LineError } from "./CodeEditor";

// CodeMirror is loaded with this page only, not with the whole admin.
const CodeEditor = lazy(() => import("./CodeEditor"));

type Label =
	| "save" | "publish" | "new_file" | "create" | "delete" | "restore" | "releases" | "rollback" | "preview" | "empty" | "errors"
	| "warnings" | "saved" | "published" | "unsaved" | "failed" | "path_hint" | "bad_path" | "drafts" | "deleted";

interface SiteCodeOptions {
	endpoint: string;
	labels: Record<Label, string>;
}

interface SiteFile {
	path: string;
	source: string;
	lock_version: number;
	state: "same" | "changed" | "new";
	page?: string;
}

interface Listing {
	data: SiteFile[];
	deleted: string[];
	pages: { path: string; name: string }[];
}

interface Release {
	id: number;
	note: string;
	created_at: string;
	files: number;
}

interface Preview {
	page: number;
	urls: Record<string, string>;
}

type Notice = { kind: "ok" | "error"; text: string; lines?: string[] };

const PATH = /^(theme\.css|(layout|components|ui|templates|pages)(\/[A-Za-z0-9_-]+)*\/[A-Za-z0-9._-]+\.tsx)$/;

function starter(path: string): string {
	if (path.endsWith(".css")) {
		return '@import "tailwindcss";\n';
	}
	const name = (path.split("/").pop() ?? "").replace(/\.tsx$/, "").replace(/[^A-Za-z]/g, "");
	const component = name === "" ? "Page" : name[0].toUpperCase() + name.slice(1);
	const props = path.startsWith("templates/") ? "{ record, children }" : path.startsWith("layout/") ? "{ children }" : "";
	const body = path.startsWith("templates/") || path.startsWith("layout/") ? "<div>{children}</div>" : "<section></section>";

	return `export default function ${component}(${props}) {\n  return ${body};\n}\n`;
}

/** The compiler's "components/Faq:12:4: message" lines, for the file they name. */
function errorsOf(path: string, lines: string[]): LineError[] {
	const name = path.replace(/\.tsx$/, "");

	return lines.flatMap((line) => {
		const found = /^(.+?):(\d+):(\d+): (.*)$/s.exec(line);

		return found !== null && found[1] === name ? [{ line: Number(found[2]), column: Number(found[3]), message: found[4] }] : [];
	});
}

export function SiteCodeBlock({ options }: RenderProps<SiteCodeOptions>) {
	const { endpoint, labels } = options;
	const client = useClient();
	const [listing, setListing] = useState<Listing>({ data: [], deleted: [], pages: [] });
	// What differs from the saved drafts: the new source, or null for a file to delete.
	const [edits, setEdits] = useState<Record<string, string | null>>({});
	const [open, setOpen] = useState<string | null>(null);
	const [isBusy, setBusy] = useState(false);
	const [notice, setNotice] = useState<Notice | null>(null);
	const [previews, setPreviews] = useState<Preview[]>([]);
	const [releases, setReleases] = useState<Release[] | null>(null);
	const [newPath, setNewPath] = useState("");
	const states = useRef(new Map<string, EditorState>());

	const saved = useMemo(() => new Map(listing.data.map((f) => [f.path, f])), [listing]);
	const paths = useMemo(() => [...new Set([...saved.keys(), ...Object.keys(edits)])].sort(), [saved, edits]);
	const isDirty = Object.keys(edits).length > 0;
	const draftCount = listing.data.filter((f) => f.state !== "same").length + listing.deleted.length;
	const sourceOf = (path: string) => edits[path] ?? saved.get(path)?.source ?? "";

	const call = useCallback(
		async (op: string, input: object = {}) => {
			setBusy(true);
			try {
				const { status, body } = (await client.post(endpoint, { op, ...input })) as { status: number; body: Record<string, unknown> };
				if (status >= 400) {
					setNotice({ kind: "error", text: String(body.message ?? labels.errors), lines: (body.errors as string[] | undefined) ?? [] });

					return null;
				}

				return body;
			} catch {
				setNotice({ kind: "error", text: labels.failed });

				return null;
			} finally {
				setBusy(false);
			}
		},
		[client, endpoint, labels],
	);
	const load = useCallback(async () => {
		const body = (await call("list")) as Listing | null;
		if (body !== null) {
			setListing(body);
			setOpen((current) => current ?? body.data[0]?.path ?? null);
		}
	}, [call]);

	useEffect(() => {
		void load();
	}, [load]);

	useEffect(() => {
		if (!isDirty) {
			return;
		}
		const beforeUnload = (event: BeforeUnloadEvent) => event.preventDefault();
		window.addEventListener("beforeunload", beforeUnload);
		const stop = router.on("before", (event) => {
			if (event.detail.visit.url.pathname !== window.location.pathname && !window.confirm(labels.unsaved)) {
				event.preventDefault();
			}
		});

		return () => {
			window.removeEventListener("beforeunload", beforeUnload);
			stop();
		};
	}, [isDirty, labels.unsaved]);

	const change = useCallback(
		(path: string, source: string | null) => {
			setEdits((prev) => {
				const { [path]: _, ...rest } = prev;

				return source === saved.get(path)?.source ? rest : { ...rest, [path]: source };
			});
		},
		[saved],
	);

	async function save() {
		if (!isDirty || isBusy) {
			return;
		}
		const sent = edits;
		const files = Object.entries(sent).map(([path, source]) => ({ path, source, lock_version: saved.get(path)?.lock_version }));
		const body = await call("write", { files });
		if (body === null) {
			return;
		}
		// Typing goes on while the save runs: keep what changed since.
		setEdits((now) => Object.fromEntries(Object.entries(now).filter(([path, source]) => sent[path] !== source)));
		setPreviews(body.previews as Preview[]);
		setNotice({ kind: "ok", text: `${labels.saved}${body.pages_affected}`, lines: (body.warnings as string[]).map((w) => `${labels.warnings}: ${w}`) });
		if (open !== null && sent[open] === null) {
			setOpen(null);
		}
		await load();
	}

	async function publish() {
		// The drafts on this screen: one an agent saved since stays a draft.
		const drafts = [...listing.data.filter((f) => f.state !== "same").map((f) => f.path), ...listing.deleted];
		const body = await call("publish", { note: "admin", paths: drafts });
		if (body !== null) {
			setNotice({ kind: "ok", text: `${labels.published}${body.release}` });
			setPreviews([]);
			setReleases(null);
			await load();
		}
	}

	async function toggleReleases() {
		if (releases !== null) {
			setReleases(null);

			return;
		}
		const body = await call("releases");
		if (body !== null) {
			setReleases(body.data as Release[]);
		}
	}

	async function rollback(id: number) {
		const body = await call("rollback", { release: id });
		if (body !== null) {
			states.current.clear();
			setOpen(null);
			setNotice({ kind: "ok", text: `${labels.published}${body.release}` });
			setReleases(null);
			await load();
		}
	}

	function create() {
		const path = newPath.trim();
		if (!PATH.test(path)) {
			setNotice({ kind: "error", text: labels.bad_path });

			return;
		}
		if (!paths.includes(path)) {
			change(path, starter(path));
		}
		setOpen(path);
		setNewPath("");
		setNotice(null);
	}

	const lines = notice?.lines ?? [];
	const isDeleted = open !== null && edits[open] === null;
	const openErrors = useMemo(() => (open === null || notice?.kind !== "error" ? [] : errorsOf(open, notice.lines ?? [])), [open, notice]);

	return (
		<div className="flex flex-col gap-3">
			<div className="flex flex-wrap items-center gap-2">
				<Button onClick={() => void save()} disabled={!isDirty || isBusy}>
					{labels.save}
				</Button>
				<Button variant="outline" onClick={() => void publish()} disabled={isDirty || isBusy || draftCount === 0}>
					{labels.publish}
				</Button>
				<Button variant="ghost" onClick={() => void toggleReleases()} disabled={isBusy} aria-expanded={releases !== null}>
					{labels.releases}
				</Button>
				{draftCount > 0 ? <span className="text-sm text-muted-foreground">{`${draftCount} ${labels.drafts}`}</span> : null}
				{isBusy ? <Spinner /> : null}
				{previews.flatMap((p) =>
					Object.entries(p.urls).map(([locale, url]) => (
						<a key={`${p.page}.${locale}`} href={url} target="_blank" rel="noreferrer" className="text-sm underline">
							{`${labels.preview} #${p.page} ${locale}`}
						</a>
					)),
				)}
			</div>

			{notice ? (
				<div
					role={notice.kind === "error" ? "alert" : "status"}
					className={`rounded-lg border px-3 py-2 text-sm ${notice.kind === "error" ? "border-destructive text-destructive" : "text-foreground"}`}
				>
					<p className="font-medium">{notice.text}</p>
					{lines.map((line) => (
						<pre key={line} className="mt-1 whitespace-pre-wrap font-mono text-xs">
							{line}
						</pre>
					))}
				</div>
			) : null}

			{releases !== null ? (
				<ul className="divide-y rounded-lg border text-sm">
					{releases.map((r, i) => (
						<li key={r.id} className="flex items-center gap-3 px-3 py-2">
							<span className="font-medium">{`#${r.id}`}</span>
							<span className="flex-1 truncate text-muted-foreground">{`${new Date(r.created_at).toLocaleString()} ${r.note}`}</span>
							{i > 0 ? (
								<Button size="sm" variant="outline" disabled={isBusy || isDirty} onClick={() => void rollback(r.id)}>
									{labels.rollback}
								</Button>
							) : null}
						</li>
					))}
				</ul>
			) : null}

			<div className="grid h-[70vh] grid-cols-[16rem_minmax(0,1fr)] overflow-hidden rounded-lg border">
				<div className="flex min-h-0 flex-col border-r">
					<form
						className="flex gap-1 border-b p-2"
						onSubmit={(event) => {
							event.preventDefault();
							create();
						}}
					>
						<Input
							value={newPath}
							onChange={(event) => setNewPath(event.target.value)}
							placeholder={labels.path_hint}
							aria-label={labels.new_file}
							list="site-code-pages"
						/>
						<datalist id="site-code-pages">
							{listing.pages.map((p) => (
								<option key={p.path} value={p.path}>
									{p.name}
								</option>
							))}
						</datalist>
						<Button type="submit" variant="outline" disabled={newPath.trim() === ""}>
							{labels.create}
						</Button>
					</form>
					<ul className="min-h-0 flex-1 overflow-auto p-1 text-sm">
						{paths.map((path) => {
							const file = saved.get(path);
							const mark = path in edits ? "●" : file !== undefined && file.state !== "same" ? "○" : "";

							return (
								<li key={path}>
									<button
										type="button"
										aria-current={open === path}
										onClick={() => setOpen(path)}
										className={`flex w-full items-center gap-2 rounded px-2 py-1 text-left ${open === path ? "bg-muted font-medium" : "hover:bg-muted/50"}`}
									>
										<span className={`min-w-0 flex-1 truncate ${edits[path] === null ? "line-through" : ""}`}>
											{path}
											{file?.page ? <span className="block truncate text-xs text-muted-foreground">{file.page}</span> : null}
										</span>
										<span aria-hidden>{mark}</span>
									</button>
								</li>
							);
						})}
						{listing.deleted.map((path) => (
							<li key={path} className="truncate px-2 py-1 text-muted-foreground line-through" title={labels.deleted}>
								{path}
							</li>
						))}
					</ul>
				</div>
				<div className="flex min-h-0 min-w-0 flex-col">
					{open === null ? (
						<p className="p-4 text-sm text-muted-foreground">{labels.empty}</p>
					) : (
						<>
							<div className="flex items-center gap-2 border-b px-3 py-1.5 text-sm">
								<span className="flex-1 truncate font-mono">{open}</span>
								{isDeleted ? <Badge variant="outline">{labels.deleted}</Badge> : null}
								<Button
									size="sm"
									variant="ghost"
									onClick={() => {
										if (isDeleted) {
											change(open, saved.get(open)?.source ?? "");
										} else if (saved.has(open)) {
											change(open, null);
										} else {
											setEdits(({ [open]: _, ...rest }) => rest);
											setOpen(null);
										}
									}}
								>
									{isDeleted ? labels.restore : labels.delete}
								</Button>
							</div>
							{isDeleted ? null : (
								<div className="min-h-0 flex-1">
									<Suspense fallback={<Spinner />}>
										<CodeEditor
											path={open}
											source={sourceOf(open)}
											version={saved.get(open)?.lock_version ?? -1}
											errors={openErrors}
											states={states.current}
											onChange={change}
											onSave={() => void save()}
										/>
									</Suspense>
								</div>
							)}
						</>
					)}
				</div>
			</div>
		</div>
	);
}

export const siteCodeBlock = defineBlock<"cms:siteCode", SiteCodeOptions>("cms:siteCode", {
	behavior: "leaf",
	render: SiteCodeBlock,
});
