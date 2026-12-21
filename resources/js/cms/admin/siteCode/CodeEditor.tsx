import { css } from "@codemirror/lang-css";
import { javascript } from "@codemirror/lang-javascript";
import { type Diagnostic, lintGutter, setDiagnostics } from "@codemirror/lint";
import { Compartment, EditorState } from "@codemirror/state";
import { oneDark } from "@codemirror/theme-one-dark";
import { keymap } from "@codemirror/view";
import { basicSetup, EditorView } from "codemirror";
import { useEffect, useRef } from "react";

export interface LineError {
	line: number;
	column: number;
	message: string;
}

interface CodeEditorProps {
	path: string;
	source: string;
	/** Moves when the server has a new source: an agent may have saved the file meanwhile. */
	version: number;
	errors: LineError[];
	/** The undo history and cursor of each open file, kept while the editor shows another. */
	states: Map<string, EditorState>;
	onChange: (path: string, source: string) => void;
	onSave: () => void;
}

const theme = new Compartment();
const isDark = () => document.documentElement.classList.contains("dark");
const themeNow = () => (isDark() ? oneDark : []);
const size = EditorView.theme({ "&": { height: "100%", fontSize: "13px" }, ".cm-scroller": { overflow: "auto", fontFamily: "ui-monospace, monospace" } });

/** One CodeMirror view; switching files swaps its state. The default export, so the page loads it lazily. */
export default function CodeEditor({ path, source, version, errors, states, onChange, onSave }: CodeEditorProps) {
	const host = useRef<HTMLDivElement>(null);
	const view = useRef<EditorView | null>(null);
	const latest = useRef({ path, onChange, onSave });
	latest.current = { path, onChange, onSave };

	useEffect(() => {
		const editor = new EditorView({ parent: host.current as HTMLDivElement });
		view.current = editor;
		const observer = new MutationObserver(() => editor.dispatch({ effects: theme.reconfigure(themeNow()) }));
		observer.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });

		return () => {
			observer.disconnect();
			editor.destroy();
			view.current = null;
		};
	}, []);

	useEffect(() => {
		const editor = view.current;
		if (editor === null) {
			return;
		}
		const kept = states.get(path);
		const state =
			kept !== undefined && kept.doc.toString() === source
				? kept
				: EditorState.create({
						doc: source,
						extensions: [
							keymap.of([{ key: "Mod-s", preventDefault: true, run: () => (latest.current.onSave(), true) }]),
							basicSetup,
							EditorView.lineWrapping,
							lintGutter(),
							path.endsWith(".css") ? css() : javascript({ jsx: true, typescript: true }),
							theme.of(themeNow()),
							size,
							EditorView.contentAttributes.of({ "aria-label": path }),
							EditorView.updateListener.of((update) => {
								states.set(path, update.state);
								if (update.docChanged) {
									latest.current.onChange(path, update.state.doc.toString());
								}
							}),
						],
					});
		editor.setState(state);
		editor.dispatch({ effects: theme.reconfigure(themeNow()) });
		// Only a switch of files, or a source from the server, replaces the state: typing must not.
	}, [path, states, version]);

	useEffect(() => {
		const editor = view.current;
		if (editor === null) {
			return;
		}
		const { doc } = editor.state;
		const found = errors.map((error): Diagnostic => {
			const line = doc.line(Math.min(Math.max(error.line, 1), doc.lines));
			const from = Math.min(line.from + error.column, line.to);

			return { from, to: Math.max(from, line.to), severity: "error", message: error.message };
		});
		editor.dispatch(setDiagnostics(editor.state, found));
	}, [errors, path]);

	return <div ref={host} className="h-full min-h-0 overflow-hidden" />;
}
