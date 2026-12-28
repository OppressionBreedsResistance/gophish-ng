import { useRef, useState } from "preact/hooks";
import { api } from "../api.ts";
import { HtmlEditor } from "../components/html-editor.tsx";
import { loadForForm } from "../components/list-page.tsx";
import { MailPreview } from "../components/preview.tsx";
import { copyName, UsageNotice, useUsage } from "../components/usage.tsx";
import { fmtSize, toastLater, useLoad, useUnsaved } from "../lib.ts";
import { hasTracker, setTracker } from "../tracker.ts";
import type { Attachment, Template } from "../types.ts";
import { Button, Check, Dialog, Field, Head, Ready, Tabs, Text, toast } from "../ui.tsx";

const blank: Template = { id: 0, name: "", envelope_sender: "", subject: "", text: "", html: "", modified_date: "", attachments: [] };

export default function TemplatePage({ id }: { id: number }) {
  const load = useLoad(() => loadForForm(id, api.templates.get, blank));
  return <Ready load={load}>{(t) => <TemplateForm template={t} />}</Ready>;
}

const readFile = (f: File) => new Promise<Attachment>((resolve, reject) => {
  const r = new FileReader();
  r.onload = () => resolve({ name: f.name, type: f.type || "application/octet-stream", content: (r.result as string).split(",")[1] ?? "", password: "" });
  r.onerror = () => reject(new Error(`Couldn't read ${f.name}.`));
  r.readAsDataURL(f);
});

function TemplateForm({ template }: { template: Template }) {
  const [t, setT] = useState(template);
  const [tracking, setTracking] = useState(template.id || template.html ? hasTracker(template.html) : true);
  const [dirty, setDirty] = useState(false);
  const [tab, setTab] = useState<"html" | "text">(!template.html && template.text ? "text" : "html");
  const [importing, setImporting] = useState(false);
  const [imports, setImports] = useState(0);
  const file = useRef<HTMLInputElement>(null);
  useUnsaved(dirty);
  const usage = useUsage("template", template.id);
  const set = (patch: Partial<Template>) => { setT((v) => ({ ...v, ...patch })); setDirty(true); };
  const files = t.attachments ?? [];
  const save = async (copy: boolean) => {
    if (!t.name.trim()) throw new Error("Give the template a name.");
    if (!t.html.trim() && !t.text.trim()) throw new Error("Write the message, as HTML or plain text.");
    const name = copy ? copyName(t.name, template.name) : t.name.trim();
    await api.templates.save({ ...t, ...(copy && { id: 0 }), name, envelope_sender: t.envelope_sender.trim(), html: t.html.trim() ? setTracker(t.html, tracking) : "", attachments: files });
    setDirty(false);
    toastLater(`Saved “${name}”`);
    setTimeout(() => location.assign("/templates"));
  };
  const attach = async (list: FileList | null) => {
    try {
      const added = await Promise.all([...(list ?? [])].map(readFile));
      set({ attachments: [...files, ...added] });
    } catch (e) {
      toast((e as Error).message, "bad");
    }
  };
  return (
    <>
      <Head title={template.id ? template.name : "New template"} back={{ href: "/templates", label: "Email templates" }} actions={<Button icon="mail" onClick={() => setImporting(true)}>Import an email</Button>} />
      <UsageNotice list={usage} kind="template" />
      <div class="panel form two" style={{ maxWidth: "none" }}>
        <Text label="Template name" value={t.name} onValue={(name) => set({ name })} autofocus={!template.id} />
        <Text label="Visible sender" mono placeholder="Anna Kowalska <anna@example.com>" value={t.envelope_sender} onValue={(envelope_sender) => set({ envelope_sender })} hint="Shown to the recipient. Empty means the address of the sending profile." />
        <Text label="Subject" wide value={t.subject} onValue={(subject) => set({ subject })} />
      </div>
      <Tabs value={tab} onValue={setTab} tabs={[{ key: "html", label: "HTML" }, { key: "text", label: "Plain text" }]} />
      {tab === "html"
        ? <HtmlEditor key={imports} value={t.html} onValue={(html) => set({ html })} preview={(html) => <MailPreview template={{ subject: t.subject, envelope_sender: t.envelope_sender, html, text: "" }} />} />
        : <Field label="Plain text version" hint="Shown by mail programs that don't display HTML. Variables such as {{.FirstName}} and {{.URL}} work here too.">{(id) => <textarea id={id} class="mono" rows={16} value={t.text} onInput={(e) => set({ text: e.currentTarget.value })} />}</Field>}
      <Check label="Track who opens the email" hint="Adds an invisible image to the HTML version." checked={tracking} onChange={(v) => { setTracking(v); setDirty(true); }} />
      <section class="panel stack">
        <h2>Attachments</h2>
        {files.length > 0 && (
          <div class="scroll"><table><thead><tr><th>File</th><th>Size</th><th>ZIP password</th><th class="shrink"><span class="sr">Delete</span></th></tr></thead><tbody>
            {files.map((a, i) => (
              <tr key={i}><td class="mono break">{a.name}</td><td class="nowrap">{fmtSize(Math.floor((a.content.replace(/=+$/, "").length * 3) / 4))}</td>
                <td>{/\.zip$/i.test(a.name) ? <input type="text" autocomplete="off" aria-label={`ZIP password for ${a.name}`} placeholder="Only if the ZIP is encrypted" value={a.password ?? ""} onInput={(e) => set({ attachments: files.map((x, j) => (j === i ? { ...x, password: e.currentTarget.value } : x)) })} /> : <span class="soft">Not a ZIP</span>}</td>
                <td class="shrink"><Button kind="quiet" icon="trash" label={`Remove ${a.name}`} onClick={() => set({ attachments: files.filter((_, j) => j !== i) })} /></td></tr>
            ))}
          </tbody></table></div>
        )}
        <div><Button icon="upload" onClick={() => file.current!.click()}>Add files</Button></div>
        <input ref={file} type="file" multiple hidden onChange={(e) => { const el = e.currentTarget; void attach(el.files).then(() => { el.value = ""; }); }} />
      </section>
      <div class="savebar"><span>{dirty ? "Unsaved changes" : ""}</span><Button href="/templates">Cancel</Button>{usage.length > 0 && <Button icon="copy" onClick={() => save(true)}>Save as a copy</Button>}<Button kind="primary" onClick={() => save(false)}>Save template</Button></div>
      {importing && <ImportEmail onClose={() => setImporting(false)} onImport={(e) => { set(e); setImports(imports + 1); setImporting(false); setTab(e.html ? "html" : "text"); toast("Email imported"); }} />}
    </>
  );
}

function ImportEmail({ onClose, onImport }: { onClose: () => void; onImport: (e: { html: string; text: string; subject: string }) => void }) {
  const [source, setSource] = useState("");
  const [links, setLinks] = useState(true);
  return (
    <Dialog title="Import an email" size="large" onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button kind="primary" disabled={!source.trim()} onClick={async () => { const { html, text, subject } = await api.importEmail(source, links); onImport({ html, text, subject }); }}>Import</Button></>}>
      <p>Paste the full source of the message. In Gmail it is under “Show original”, in Outlook save the message as .eml and open it as text. This replaces the current subject and content.</p>
      <Field label="Email source">{(id) => <textarea id={id} class="mono" rows={16} value={source} onInput={(e) => setSource(e.currentTarget.value)} />}</Field>
      <Check label="Point all links to the landing page" checked={links} onChange={setLinks} />
    </Dialog>
  );
}
