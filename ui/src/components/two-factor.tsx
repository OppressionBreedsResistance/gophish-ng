import { useEffect, useState } from "preact/hooks";
import { boot, postForm } from "../api.ts";
import { download, errorText, plural } from "../lib.ts";
import { Button, Copyable, Dialog, Notice, Text, toast } from "../ui.tsx";

type Step = { name: "password" } | { name: "scan"; secret: string; qr: string } | { name: "codes"; codes: string[] };

async function post<V>(action: string, fields: Record<string, string>): Promise<V> {
  const body = (await (await postForm(`/settings/two_factor/${action}`, fields)).json()) as { success: boolean; message: string; data: V };
  if (!body.success) throw new Error(body.message);
  return body.data;
}

/** The section of the settings about signing in with a code from the phone. */
export function TwoFactor() {
  const [on, setOn] = useState(boot.twoFactor);
  const [left, setLeft] = useState(boot.recoveryCodes);
  const [open, setOpen] = useState<"on" | "off" | "codes">();
  const close = () => setOpen(undefined);
  const created = () => { setOn(true); setLeft(10); };
  return (
    <section class="panel stack">
      <h2>Two-factor authentication</h2>
      {on ? <Notice level="ok">On. Signing in takes your password and a code from your phone.</Notice> : <p>Signing in takes your password and a code from an app on your phone, so a stolen password alone is not enough. Works with Google Authenticator, Microsoft Authenticator, Aegis, 1Password and others.</p>}
      {on && <p class={left < 3 ? "" : "soft"}>{left ? `${plural(left, "recovery code")} left.` : "No recovery codes left."} {left < 3 && "Create new ones, so that you can still sign in without your phone."}</p>}
      <div class="actions">
        {on ? <><Button onClick={() => setOpen("codes")}>New recovery codes</Button><Button kind="danger" onClick={() => setOpen("off")}>Turn off</Button></> : <Button kind="primary" onClick={() => setOpen("on")}>Turn on</Button>}
      </div>
      {on && <p class="soft">The API key works without a code. Replace it if someone else may have seen it.</p>}
      {open === "on" && <SetUp onClose={close} onDone={created} />}
      {open === "codes" && <Confirm title="Create new recovery codes" action="Create codes" text="The codes you have now stop working." onClose={close} run={async (f) => { const { codes } = await post<{ codes: string[] }>("codes", f); created(); return codes; }} />}
      {open === "off" && <Confirm title="Turn off two-factor authentication" action="Turn off" danger text="After this, your password alone is enough to sign in." onClose={close} run={async (f) => { await post("disable", f); setOn(false); toast("Two-factor authentication is off"); }} />}
    </section>
  );
}

function SetUp({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const [step, setStep] = useState<Step>({ name: "password" });
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const attempt = (run: () => Promise<Step>) => async () => {
    setError("");
    try { setStep(await run()); } catch (e) { setError(errorText(e)); }
  };
  const start = attempt(async () => ({ name: "scan", ...(await post<{ secret: string; qr: string }>("start", { password })) }));
  const enable = attempt(async () => { const { codes } = await post<{ codes: string[] }>("enable", { code }); onDone(); return { name: "codes", codes }; });
  useEffect(() => document.querySelector<HTMLInputElement>("dialog input:not([hidden])")?.focus(), [step.name]);
  if (step.name === "codes") return <Codes codes={step.codes} onClose={onClose} title="Two-factor authentication is on" />;
  const first = step.name === "password";
  const ready = first ? password : code.trim();
  const form = "two-factor";
  return (
    <Dialog title="Turn on two-factor authentication" onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button key={step.name} form={form} type="submit" kind="primary" disabled={!ready} onClick={first ? start : enable}>{first ? "Continue" : "Turn on"}</Button></>}>
      <form id={form} class="form" onSubmit={(e) => e.preventDefault()}>
        {step.name === "password"
          ? <><input type="text" name="username" autocomplete="username" value={boot.user} hidden /><Text key="password" label="Your password" type="password" autocomplete="current-password" value={password} onValue={setPassword} autofocus /></>
          : <>
            <p>Scan this with your authenticator app:</p>
            <img class="qr" src={`data:image/png;base64,${step.qr}`} width="200" height="200" alt="QR code for the authenticator app" />
            <div>Can't scan it? Enter this key: <Copyable text={step.secret} /></div>
            <Text key="code" label="Code the app shows" mono autocomplete="one-time-code" value={code} onValue={setCode} autofocus />
          </>}
        {error && <Notice level="error">{error}</Notice>}
      </form>
    </Dialog>
  );
}

/** Asks for the password and a code. The codes that run returns are shown. */
function Confirm({ title, action, text, danger, run, onClose }: { title: string; action: string; text: string; danger?: boolean; run: (fields: { password: string; code: string }) => Promise<string[] | void>; onClose: () => void }) {
  const [f, setF] = useState({ password: "", code: "" });
  const [codes, setCodes] = useState<string[]>();
  const [error, setError] = useState("");
  const submit = async () => {
    setError("");
    try {
      const now = await run(f);
      if (now) setCodes(now);
      else onClose();
    } catch (e) {
      setError(errorText(e));
    }
  };
  if (codes) return <Codes codes={codes} onClose={onClose} title="New recovery codes" />;
  const form = "two-factor";
  return (
    <Dialog title={title} onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button form={form} type="submit" kind={danger ? "danger" : "primary"} disabled={!f.password || !f.code.trim()} onClick={submit}>{action}</Button></>}>
      <form id={form} class="form" onSubmit={(e) => e.preventDefault()}>
        <p>{text}</p>
        <input type="text" name="username" autocomplete="username" value={boot.user} hidden />
        <Text label="Your password" type="password" autocomplete="current-password" value={f.password} onValue={(password) => setF({ ...f, password })} autofocus />
        <Text label="Code from the app" hint="Or one of your recovery codes." mono autocomplete="one-time-code" value={f.code} onValue={(code) => setF({ ...f, code })} />
        {error && <Notice level="error">{error}</Notice>}
      </form>
    </Dialog>
  );
}

function Codes({ title, codes, onClose }: { title: string; codes: string[]; onClose: () => void }) {
  const text = codes.join("\n");
  return (
    <Dialog title={title} onClose={onClose} footer={<><Button onClick={() => download(new Blob([`gophish-ng recovery codes of ${boot.user} (${location.host})\n\n${text}\n`], { type: "text/plain" }), "gophish-ng-recovery-codes.txt")}>Download</Button><Button onClick={async () => { await navigator.clipboard.writeText(text); toast("Copied"); }}>Copy</Button><Button kind="primary" onClick={onClose}>I saved the codes</Button></>}>
      <p>Keep these recovery codes somewhere safe, but not only on your phone. Each one signs you in once when you don't have the phone. <b>They are not shown again.</b></p>
      <ul class="codes mono">{codes.map((c) => <li key={c}>{c}</li>)}</ul>
    </Dialog>
  );
}
