import { useEffect, useRef, useState } from "preact/hooks";
import { api, boot, postForm } from "../api.ts";
import { errorText, fmtDate, plural } from "../lib.ts";
import type { Passwords } from "../passwords.ts";
import { Button, Check, Copyable, Dialog, Notice, Text } from "../ui.tsx";

/** The section of the settings about reading submitted passwords. */
export function ReadCode() {
  const [created, setCreated] = useState(boot.readCode);
  const [open, setOpen] = useState(false);
  return (
    <section class="panel stack">
      <h2>Read code for passwords</h2>
      <p>Landing pages can save the passwords people submit. They are stored encrypted, and this code is the only way to read them. It is not kept on the server.</p>
      {created && <p class="soft">Created {fmtDate(created)}. Passwords saved before that take an earlier code.</p>}
      <div><Button kind={created ? "plain" : "primary"} onClick={() => setOpen(true)}>{created ? "Create a new read code" : "Create read code"}</Button></div>
      {open && <CreateReadCode onClose={() => { setOpen(false); setCreated(boot.readCode); }} />}
    </section>
  );
}

async function post<V>(path: string, fields: Record<string, string>): Promise<V> {
  const body = (await (await postForm(`/settings/read_code${path}`, fields)).json()) as { success: boolean; message: string; data: V };
  if (!body.success) throw new Error(body.message);
  return body.data;
}

/** Shows a new read code once. It takes effect when the user has saved it, so that leaving before that changes nothing. */
export function CreateReadCode({ onClose }: { onClose: () => void }) {
  const [again] = useState(!!boot.readCode);
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState("");
  const attempt = (run: () => Promise<void>) => async () => {
    setError("");
    try { await run(); } catch (e) { setError(errorText(e)); }
  };
  const create = attempt(async () => setCode((await post<{ code: string }>("", { password })).code));
  const use = attempt(async () => { boot.readCode = (await post<{ created: string }>("/use", { password, code })).created; onClose(); });
  if (code) {
    return (
      <Dialog title="Your read code" onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button kind="primary" disabled={!saved} onClick={use}>Use this code</Button></>}>
        <p>Keep it in your password manager. <b>It is not shown again</b>, and without it nobody can read the saved passwords.</p>
        <p><Copyable text={code} /></p>
        <Check label="I have saved the code" checked={saved} onChange={setSaved} />
        {error && <Notice level="error">{error}</Notice>}
      </Dialog>
    );
  }
  const form = "read-code";
  return (
    <Dialog title={again ? "Create a new read code" : "Create a read code"} onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button form={form} type="submit" kind="primary" disabled={again && !password} onClick={create}>Create</Button></>}>
      <form id={form} class="form" onSubmit={(e) => e.preventDefault()}>
        <p>{again ? "Passwords submitted from now on take the new code. Keep the earlier one for those saved before." : "The passwords people submit are encrypted, and this code reads them. It is shown only once, so have your password manager ready."}</p>
        {again && <><input type="text" name="username" autocomplete="username" value={boot.user} hidden /><Text label="Your password" type="password" autocomplete="current-password" value={password} onValue={setPassword} autofocus /></>}
        {error && <Notice level="error">{error}</Notice>}
      </form>
    </Dialog>
  );
}

export interface Reader {
  passwords: Passwords;
  /** Reads what the given code opens, or without one what those entered before open. */
  read: (code?: string) => Promise<Passwords>;
}

/** Reads the passwords of a campaign. The codes are only kept until the page is left. */
export function useReader(campaign: number): Reader {
  const codes = useRef(new Set<string>());
  const [passwords, setPasswords] = useState<Passwords>({});
  const all = useRef(passwords);
  const read = async (code?: string) => {
    for (const c of code ? [code] : codes.current) {
      all.current = { ...all.current, ...(await api.campaigns.passwords(campaign, c)).passwords };
      codes.current.add(c);
    }
    setPasswords(all.current);
    return all.current;
  };
  return { passwords, read };
}

/** Asks for the read code until the submissions can be read. */
export function AskReadCode({ ids, reader, onRead, onClose }: { ids: string[]; reader: Reader; onRead: (read: Passwords) => void; onClose: () => void }) {
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const submit = async () => {
    setError("");
    try {
      const read = await reader.read(code);
      if (ids.every((id) => read[id])) return onRead(read);
      setError("The code is right, but this password was saved with another one.");
    } catch (e) {
      setError(errorText(e));
    }
  };
  const form = "ask-read-code";
  return (
    <Dialog title="Read passwords" onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button form={form} type="submit" kind="primary" disabled={!code.trim()} onClick={submit}>Read</Button></>}>
      <form id={form} class="form" onSubmit={(e) => e.preventDefault()}>
        <CodeField code={code} setCode={setCode} />
        {error && <Notice level="error">{error}</Notice>}
      </form>
    </Dialog>
  );
}

function CodeField({ code, setCode }: { code: string; setCode: (v: string) => void }) {
  return <Text label="Read code" mono hint="The one from Settings, valid when the passwords were submitted." value={code} onValue={setCode} autofocus />;
}

/** Asks whether the exported events should contain the passwords. */
export function ExportEvents({ missing, reader, run, onClose }: { missing: (read: Passwords) => number; reader: Reader; run: (read: Passwords, include: boolean) => void; onClose: () => void }) {
  const [include, setInclude] = useState(false);
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  // Of submissions that need another code, once the user knows about them.
  const [left, setLeft] = useState(0);
  const need = missing(reader.passwords);
  // New submissions may have arrived since a code was entered.
  useEffect(() => { if (include && need) void reader.read().catch(() => {}); }, [include]);
  const submit = async () => {
    setError("");
    try {
      const read = include && code.trim() ? await reader.read(code) : reader.passwords;
      const still = include ? missing(read) : 0;
      if (still && code.trim()) {
        setLeft(still);
        setCode("");
        return;
      }
      run(read, include);
      onClose();
    } catch (e) {
      setError(errorText(e));
    }
  };
  const form = "export-events";
  return (
    <Dialog title="Export events" onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button form={form} type="submit" kind="primary" icon="download" disabled={include && need > 0 && !left && !code.trim()} onClick={submit}>{left > 0 && include && !code.trim() ? "Export without them" : "Export"}</Button></>}>
      <form id={form} class="form" onSubmit={(e) => e.preventDefault()}>
        <Check label="Include passwords" hint="Without this, the file says (hidden) in their place." checked={include} onChange={(v) => { setInclude(v); setError(""); }} />
        {include && left > 0 && <Notice level="warn">{plural(left, "submission was", "submissions were")} saved with another read code. Enter it as well, or export without {left === 1 ? "its password" : "their passwords"}.</Notice>}
        {include && need > 0 && <CodeField code={code} setCode={setCode} />}
        {include && <Notice level="info">The file contains the passwords as plain text. Keep it somewhere safe.</Notice>}
        {error && <Notice level="error">{error}</Notice>}
      </form>
    </Dialog>
  );
}
