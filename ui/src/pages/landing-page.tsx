import { useMemo, useState } from "preact/hooks";
import { api, boot } from "../api.ts";
import { HtmlEditor } from "../components/html-editor.tsx";
import { loadForForm } from "../components/list-page.tsx";
import { CreateReadCode } from "../components/read-code.tsx";
import { copyName, UsageNotice, useUsage } from "../components/usage.tsx";
import { plural, toastLater, useLoad, useUnsaved } from "../lib.ts";
import type { Page } from "../types.ts";
import { Button, Check, Dialog, Head, Notice, Ready, Text, toast } from "../ui.tsx";

const blank: Page = { id: 0, name: "", html: "", capture_credentials: false, capture_passwords: false, redirect_url: "", modified_date: "" };

/** How many fields have no name. Browsers don't send those, so they can't be saved. */
function namelessFields(html: string): number {
  const fields = new DOMParser().parseFromString(html, "text/html").querySelectorAll<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>("form input, form textarea, form select");
  return [...fields].filter((f) => !f.name && !f.dataset.name && !["password", "submit", "button", "reset", "image"].includes(f.type)).length;
}

export default function LandingPage({ id }: { id: number }) {
  const load = useLoad(() => loadForForm(id, api.pages.get, blank));
  return <Ready load={load}>{(p) => <PageForm page={p} />}</Ready>;
}

function PageForm({ page }: { page: Page }) {
  const [p, setP] = useState(page);
  const [dirty, setDirty] = useState(false);
  const [importing, setImporting] = useState(false);
  const [imports, setImports] = useState(0);
  const [url, setUrl] = useState("");
  const [creating, setCreating] = useState(false);
  useUnsaved(dirty);
  const usage = useUsage("page", page.id);
  const nameless = useMemo(() => (p.capture_credentials ? namelessFields(p.html) : 0), [p.capture_credentials, p.html]);
  const set = (patch: Partial<Page>) => { setP((v) => ({ ...v, ...patch })); setDirty(true); };
  const save = async (copy: boolean) => {
    if (!p.name.trim()) throw new Error("Give the page a name.");
    const name = copy ? copyName(p.name, page.name) : p.name.trim();
    await api.pages.save({ ...p, ...(copy && { id: 0 }), name, redirect_url: p.redirect_url.trim() });
    setDirty(false);
    toastLater(`Saved “${name}”`);
    setTimeout(() => location.assign("/landing_pages"));
  };
  const clone = async () => {
    const { html } = await api.importSite(url.trim());
    set({ html });
    setImports(imports + 1);
    setImporting(false);
    toast("Website copied");
  };
  return (
    <>
      <Head title={page.id ? page.name : "New landing page"} back={{ href: "/landing_pages", label: "Landing pages" }} actions={<Button icon="globe" onClick={() => setImporting(true)}>Copy a website</Button>} />
      <UsageNotice list={usage} kind="page" />
      <div class="form"><Text label="Page name" value={p.name} onValue={(name) => set({ name })} autofocus={!page.id} /></div>
      <HtmlEditor key={imports} value={p.html} onValue={(html) => set({ html })} />
      <section class="panel form">
        <h2>Submitted data</h2>
        <Check label="Save what people submit" hint="Everything they type into forms on this page, except passwords." checked={p.capture_credentials} onChange={(v) => set({ capture_credentials: v, capture_passwords: v && p.capture_passwords })} />
        {nameless > 0 && <Notice level="warn">{plural(nameless, "field")} on this page {nameless === 1 ? "has" : "have"} no name, so what people type there isn't saved. Give each a name in the HTML, for example <code>name="login"</code>.</Notice>}
        {p.capture_credentials && <Check label="Save passwords too" checked={p.capture_passwords} onChange={(v) => (v && !boot.readCode ? setCreating(true) : set({ capture_passwords: v }))} />}
        {p.capture_passwords && (boot.readCode ? <Notice level="info">Passwords are stored encrypted. Reading them takes your read code.</Notice> : <Notice level="error">Passwords are not saved, because you have no read code yet. <button type="button" class="link" onClick={() => setCreating(true)}>Create one</button></Notice>)}
        {p.capture_credentials && <Text label="After submitting, go to" type="url" mono placeholder="https://example.com" value={p.redirect_url} onValue={(redirect_url) => set({ redirect_url })} hint="Empty means the same page is shown again." />}
      </section>
      <div class="savebar"><span>{dirty ? "Unsaved changes" : ""}</span><Button href="/landing_pages">Cancel</Button>{usage.length > 0 && <Button icon="copy" onClick={() => save(true)}>Save as a copy</Button>}<Button kind="primary" onClick={() => save(false)}>Save page</Button></div>
      {creating && <CreateReadCode onClose={() => { setCreating(false); if (boot.readCode && !p.capture_passwords) set({ capture_passwords: true }); }} />}
      {importing && (
        <Dialog title="Copy a website" onClose={() => setImporting(false)} footer={<><Button onClick={() => setImporting(false)}>Cancel</Button><Button kind="primary" disabled={!url.trim()} onClick={clone}>Copy</Button></>}>
          <p>The gophish server downloads the HTML of this address. Images and styles are still loaded from the original site. This replaces the current code.</p>
          <Text label="Address" type="url" mono placeholder="https://example.com/login" value={url} onValue={setUrl} />
        </Dialog>
      )}
    </>
  );
}
