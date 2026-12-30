import { autocompletion, type CompletionContext } from "@codemirror/autocomplete";
import { html as htmlLanguage } from "@codemirror/lang-html";
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { Annotation, EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { tags } from "@lezer/highlight";
import { basicSetup } from "codemirror";
import { useEffect, useRef, useState } from "preact/hooks";
import { Button, Notice } from "../ui.tsx";
import { serialize, survives } from "../visual.ts";
import { PagePreview } from "./preview.tsx";

export const VARIABLES: [string, string][] = [
  ["{{.FirstName}}", "First name"], ["{{.LastName}}", "Last name"], ["{{.Email}}", "Email address"], ["{{.Position}}", "Position"], ["{{.Phone}}", "Phone number"],
  ["{{.URL}}", "Tracked link"], ["{{.QR}}", "QR code with the tracked link"], ["{{.Attachment}}", "Link for an attachment to call"], ["{{.Tracker}}", "Tracking image"],
  ["{{.TrackingURL}}", "Address of the tracking image"], ["{{.From}}", "Sender name"], ["{{.BaseURL}}", "Link without path"], ["{{.RId}}", "Recipient ID"],
];

const complete = (c: CompletionContext) => {
  const m = c.matchBefore(/\{\{?\.?\w*/);
  return m ? { from: m.from, options: VARIABLES.map(([label, detail]) => ({ label, detail, type: "variable" })) } : null;
};
const colors = syntaxHighlighting(HighlightStyle.define([
  { tag: tags.tagName, color: "var(--code-tag)" }, { tag: tags.attributeName, color: "var(--ink-2)" }, { tag: tags.attributeValue, color: "var(--code-value)" },
  { tag: [tags.comment, tags.angleBracket], color: "var(--ink-3)" }, { tag: [tags.keyword, tags.propertyName], color: "var(--code-tag)" }, { tag: [tags.string, tags.number], color: "var(--code-value)" },
]));

// Marks changes that came from the visual editor, which must not be sent back.
const fromVisual = Annotation.define<boolean>();

/** Starts with the value and then owns it. Changes from outside go through the handle. */
function CodeEditor({ value, onValue, handle }: { value: string; onValue: (v: string) => void; handle: { current?: EditorView } }) {
  const host = useRef<HTMLDivElement>(null);
  const change = useRef(onValue);
  change.current = onValue;
  useEffect(() => {
    const view = new EditorView({
      parent: host.current!,
      state: EditorState.create({
        doc: value,
        extensions: [
          basicSetup, htmlLanguage(), autocompletion({ override: undefined }), EditorState.languageData.of(() => [{ autocomplete: complete }]), colors, EditorView.lineWrapping,
          EditorView.contentAttributes.of({ "aria-label": "HTML source" }),
          EditorView.updateListener.of((u) => { if (u.docChanged && !u.transactions.some((t) => t.annotation(fromVisual))) change.current(u.state.doc.toString()); }),
        ],
      }),
    });
    handle.current = view;
    return () => view.destroy();
  }, []);
  return <div class="code" ref={host} />;
}

/** The document itself, editable in place. Scripts stay off. Give it a new key to load another source. */
function VisualEditor({ source, onValue }: { source: string; onValue: (v: string) => void }) {
  const frame = useRef<HTMLIFrameElement>(null);
  const [blocked, setBlocked] = useState(false);
  const load = () => {
    const doc = frame.current?.contentDocument;
    if (!doc?.body) return;
    if (!survives(doc, source)) return setBlocked(true);
    doc.designMode = "on";
    doc.addEventListener("input", () => onValue(serialize(doc, source)));
    doc.addEventListener("click", (e) => { if ((e.target as Element).closest("a")) e.preventDefault(); });
  };
  const run = (command: string, arg?: string) => { frame.current?.contentWindow?.focus(); frame.current?.contentDocument?.execCommand(command, false, arg); };
  if (blocked) return <Notice level="info">This template uses conditions inside a table. Editing it here would move them, so change it in the code instead.</Notice>;
  return (
    <div class="visual">
      <div class="format" role="toolbar" aria-label="Formatting" onMouseDown={(e) => (e.target as Element).closest("button") && e.preventDefault()}>
        <Button kind="quiet" title="Bold" onClick={() => run("bold")}><b>B</b></Button>
        <Button kind="quiet" title="Italic" onClick={() => run("italic")}><i>I</i></Button>
        <Button kind="quiet" title="Underline" onClick={() => run("underline")}><u>U</u></Button>
        <Button kind="quiet" title="Turn the selected text into the tracked link" onClick={() => run("createLink", "{{.URL}}")}>Tracked link</Button>
        <Button kind="quiet" title="Remove the link" onClick={() => run("unlink")}>Unlink</Button>
        <VariableMenu onPick={(v) => run("insertText", v)} />
      </div>
      <iframe ref={frame} class="sandbox" title="Edit text" sandbox="allow-same-origin" referrerpolicy="no-referrer" srcdoc={source} onLoad={load} />
    </div>
  );
}

function VariableMenu({ onPick }: { onPick: (v: string) => void }) {
  return (
    <select class="small" aria-label="Insert a variable" value="" onChange={(e) => { const v = e.currentTarget.value; e.currentTarget.value = ""; onPick(v); }}>
      <option value="">Insert variable…</option>
      {VARIABLES.map(([v, label]) => <option key={v} value={v}>{label}</option>)}
    </select>
  );
}

/**
 * Code on the left, preview or visual editing on the right. A change goes one
 * way, from the side that is typed in to the other one. If both followed the
 * value instead, fast typing would make them overwrite each other forever.
 * After replacing the value from outside, give the editor a new key.
 */
export function HtmlEditor({ value, onValue, preview }: { value: string; onValue: (v: string) => void; preview?: (html: string) => preact.JSX.Element }) {
  const view = useRef<EditorView | undefined>(undefined);
  const [edit, setEdit] = useState(false);
  const [source, setSource] = useState(value);
  const typedInCode = (v: string) => { setSource(v); onValue(v); };
  const typedInPreview = (v: string) => {
    const cm = view.current!;
    cm.dispatch({ changes: { from: 0, to: cm.state.doc.length, insert: v }, annotations: fromVisual.of(true) });
    onValue(v);
  };
  const insert = (v: string) => { const cm = view.current!; cm.dispatch(cm.state.replaceSelection(v)); cm.focus(); };
  return (
    <div class="editor">
      <section>
        <div class="editor-bar"><h3>Code</h3><VariableMenu onPick={insert} /></div>
        <CodeEditor value={value} onValue={typedInCode} handle={view} />
      </section>
      <section>
        <div class="editor-bar">
          <h3>{edit ? "Edit text" : "Preview"}</h3>
          <Button kind="quiet" icon={edit ? "eye" : "pencil"} onClick={() => { setSource(value); setEdit(!edit); }}>{edit ? "Back to preview" : "Edit text here"}</Button>
        </div>
        {edit ? <VisualEditor key={source} source={source} onValue={typedInPreview} /> : preview ? preview(value) : <PagePreview html={value} />}
      </section>
    </div>
  );
}
