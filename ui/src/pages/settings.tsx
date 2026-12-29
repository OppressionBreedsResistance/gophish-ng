import { useState } from "preact/hooks";
import { api, boot, postForm } from "../api.ts";
import { NewPassword } from "../components/password.tsx";
import { ReadCode } from "../components/read-code.tsx";
import { Connection, imapServer, leaveToConnect, SignIn, stillConnected, trimLogin } from "../components/sign-in.tsx";
import { TwoFactor } from "../components/two-factor.tsx";
import { errorText, fmtDate, hasDate, useLoad } from "../lib.ts";
import type { Imap } from "../types.ts";
import { Button, Check, confirm, Copyable, Head, Notice, Ready, Tabs, Text, toast } from "../ui.tsx";

type Tab = "account" | "display" | "reporting";
const TABS: { key: Tab; label: string }[] = [{ key: "account", label: "Account" }, { key: "display", label: "Display" }, { key: "reporting", label: "Reported emails" }];

export default function Settings() {
  const [tab, setTab] = useState<Tab>(() => TABS.find((t) => `#${t.key}` === location.hash)?.key ?? "account");
  const open = (t: Tab) => { setTab(t); history.replaceState(null, "", `#${t}`); };
  return (
    <>
      <Head title="Settings" meta={boot.admin && <span>gophish-ng {boot.version}</span>} />
      <Tabs value={tab} onValue={open} tabs={TABS} />
      {tab === "account" && <Account />}
      {tab === "display" && <Display />}
      {tab === "reporting" && <Reporting />}
    </>
  );
}

function Account() {
  const [key, setKey] = useState(boot.apiKey);
  const [pw, setPw] = useState({ current: "", next: "", again: "" });
  const reset = async () => {
    await confirm({
      title: "Replace the API key?", action: "Replace key", danger: true, body: <p>Scripts and tools that use the current key stop working until you give them the new one.</p>,
      run: async () => { boot.apiKey = (await api.resetKey()).data; setKey(boot.apiKey); toast("New API key created"); },
    });
  };
  const save = async () => {
    if (pw.next !== pw.again) throw new Error("The new passwords are not the same.");
    const res = await postForm("/settings", { current_password: pw.current, new_password: pw.next, confirm_new_password: pw.again });
    const body = (await res.json()) as { success: boolean; message: string; data?: string };
    if (!body.success) throw new Error(body.message);
    setPw({ current: "", next: "", again: "" });
    if (body.data) { boot.apiKey = body.data; setKey(body.data); }
    toast("Password changed, and the API key with it");
  };
  return (
    <div class="columns">
      <form class="panel form" onSubmit={(e) => e.preventDefault()}>
        <h2>Password</h2>
        <input type="text" name="username" autocomplete="username" value={boot.user} hidden />
        <Text label="Current password" type="password" autocomplete="current-password" value={pw.current} onValue={(current) => setPw({ ...pw, current })} />
        <NewPassword label="New password" hint="At least 8 characters." value={pw.next} onValue={(next) => setPw({ ...pw, next })} />
        <Text label="New password again" type="password" autocomplete="new-password" value={pw.again} onValue={(again) => setPw({ ...pw, again })} error={pw.again && pw.next !== pw.again ? "The passwords are not the same." : undefined} />
        <div><Button kind="primary" type="submit" disabled={!pw.current || !pw.next || !pw.again} onClick={save}>Change password</Button></div>
        <p class="soft">This signs you out in other browsers and replaces the API key, so scripts that use it need the new one.</p>
      </form>
      <div class="stack">
      <TwoFactor />
      <ReadCode />
      <section class="panel stack">
        <h2>API key</h2>
        <p>Gives full access to your account. Click to copy it.</p>
        <div><Copyable text={key} /></div>
        <div><Button icon="refresh" onClick={() => void reset()}>Replace the key</Button></div>
      </section>
      </div>
    </div>
  );
}

function Display() {
  const [map, setMap] = useState(localStorage.getItem("gophish.use_map") === "true");
  return (
    <section class="panel form">
      <Check label="Show a map in campaign results" hint="Locations are estimated from IP addresses. Saved in this browser." checked={map} onChange={(v) => { setMap(v); localStorage.setItem("gophish.use_map", String(v)); }} />
    </section>
  );
}

const blank: Imap = { enabled: false, host: "", port: "993", username: "", password: "", auth_type: "", tls: true, folder: "", restrict_domain: "", ignore_cert_errors: false, delete_reported_campaign_email: false, imap_freq: "" };

function Reporting() {
  const load = useLoad(async () => (await api.imap.get()) ?? blank);
  return <Ready load={load}>{(i) => <ReportingForm key={JSON.stringify(i)} imap={i} reload={load.reload} />}</Ready>;
}

function ReportingForm({ imap, reload }: { imap: Imap; reload: () => Promise<void> }) {
  const [i, setI] = useState(imap);
  const [result, setResult] = useState<{ ok: boolean; text: string }>();
  const set = (patch: Partial<Imap>) => setI({ ...i, ...patch });
  // The server expects the numbers as strings.
  const body = (): Imap => {
    const port = Number(i.port);
    if (!i.host.trim()) throw new Error("Enter the mail server.");
    if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error("The port must be a number from 1 to 65535.");
    return { ...trimLogin(i), ...(i.auth_type && { tls: true, ignore_cert_errors: false }), host: i.host.trim(), port: String(port), imap_freq: String(i.imap_freq || 60), last_login: undefined };
  };
  const connected = stillConnected(imap, i);
  const connect = async () => {
    await api.imap.save(body());
    await leaveToConnect(api.imap.connect);
  };
  const test = async () => {
    setResult(undefined);
    try {
      const r = await api.imap.validate(body());
      setResult({ ok: r.success, text: r.success ? `Signed in to ${i.host}.` : r.message });
    } catch (e) {
      setResult({ ok: false, text: errorText(e) });
    }
  };
  return (
    <section class="panel form">
      <p>gophish can watch a mailbox to which people forward suspicious emails, and mark the campaign recipients who did.</p>
      <Check label="Watch this mailbox" checked={i.enabled} onChange={(enabled) => set({ enabled })} />
      <Text label="Mail server (IMAP)" mono placeholder="imap.example.com" value={i.host} onValue={(host) => set({ host })} />
      <Text label="Port" type="number" value={String(i.port)} onValue={(port) => set({ port })} />
      <SignIn login={i} host={i.host} use="watch" set={set} onSwitch={(auth_type) => set({ auth_type, host: imapServer(auth_type, i.host), ...(auth_type && { port: "993" }) })} />
      <Connection saved={imap} login={i} connect={connect} />
      {!i.auth_type && <Check label="Use TLS" checked={i.tls} onChange={(tls) => set({ tls })} />}
      <Text label="Folder" placeholder="INBOX" value={i.folder} onValue={(folder) => set({ folder })} />
      <Text label="Check every (seconds)" type="number" min={30} placeholder="60" value={String(i.imap_freq)} onValue={(imap_freq) => set({ imap_freq })} hint="30 at the least." />
      <Text label="Only from this domain" mono placeholder="example.com" value={i.restrict_domain} onValue={(restrict_domain) => set({ restrict_domain })} hint="Empty means reports from anyone count." />
      <Check label="Delete campaign emails from the mailbox after counting them" checked={i.delete_reported_campaign_email} onChange={(v) => set({ delete_reported_campaign_email: v })} />
      {i.enabled && hasDate(i.last_login) && <p class="soft">Last successful sign-in: {fmtDate(i.last_login)}</p>}
      {result && <Notice level={result.ok ? "ok" : "error"}>{result.text}</Notice>}
      <div class="actions"><Button kind="primary" onClick={async () => { await api.imap.save(body()); toast("Settings saved"); await reload(); }}>Save</Button><Button disabled={!!i.auth_type && !connected} onClick={test}>Test the connection</Button></div>
    </section>
  );
}
