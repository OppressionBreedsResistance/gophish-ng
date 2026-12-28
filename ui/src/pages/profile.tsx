import { useEffect, useState } from "preact/hooks";
import { api } from "../api.ts";
import { loadForForm } from "../components/list-page.tsx";
import { Connection, leaveToConnect, SignIn, stillConnected, switchTo, trimLogin } from "../components/sign-in.tsx";
import { TestEmailDialog } from "../components/test-email.tsx";
import { copyName, UsageNotice, useUsage } from "../components/usage.tsx";
import { toastLater, useLoad, useUnsaved } from "../lib.ts";
import type { Header, Profile } from "../types.ts";
import { Button, Head, Ready, Text } from "../ui.tsx";

const blank: Profile = { id: 0, name: "", interface_type: "SMTP", host: "", username: "", password: "", auth_type: "", from_address: "", ignore_cert_errors: false, headers: [], modified_date: "" };

export default function ProfilePage({ id }: { id: number }) {
  const load = useLoad(() => loadForForm(id, api.profiles.get, blank));
  return <Ready load={load}>{(s) => <ProfileForm profile={s} />}</Ready>;
}

function ProfileForm({ profile }: { profile: Profile }) {
  const [s, setS] = useState(profile);
  const [dirty, setDirty] = useState(false);
  const [testing, setTesting] = useState(false);
  useUnsaved(dirty);
  const usage = useUsage("smtp", profile.id);
  const set = (patch: Partial<Profile>) => { setS((v) => ({ ...v, ...patch })); setDirty(true); };
  const headers = s.headers ?? [];
  const header = (i: number, patch: Partial<Header>) => set({ headers: headers.map((h, j) => (j === i ? { ...h, ...patch } : h)) });
  const cleaned = {
    ...trimLogin(s), name: s.name.trim(), from_address: s.from_address.trim(), host: s.host.trim(),
    headers: headers.filter((h) => h.key.trim() && h.value.trim()),
  };
  const connected = stillConnected(profile, s);
  const save = async (copy: boolean) => {
    if (!cleaned.name) throw new Error("Give the profile a name.");
    const name = copy ? copyName(cleaned.name, profile.name) : cleaned.name;
    await api.profiles.save({ ...cleaned, ...(copy && { id: 0 }), name });
    setDirty(false);
    toastLater(`Saved “${name}”`);
    setTimeout(() => location.assign("/sending_profiles"));
  };
  // After coming back with the Back button the browser may show the page as it was before saving.
  useEffect(() => {
    const back = (e: PageTransitionEvent) => { if (e.persisted) location.reload(); };
    addEventListener("pageshow", back);
    return () => removeEventListener("pageshow", back);
  }, []);
  const connect = async () => {
    if (!cleaned.name) throw new Error("Give the profile a name.");
    const { id } = await api.profiles.save(cleaned);
    setDirty(false);
    history.replaceState(null, "", `/sending_profiles/${id}`);
    await leaveToConnect((back) => api.profiles.connect(id, back));
  };
  return (
    <>
      <Head title={profile.id ? profile.name : "New sending profile"} back={{ href: "/sending_profiles", label: "Sending profiles" }} actions={<Button icon="send" disabled={!cleaned.host || !cleaned.from_address || (!!s.auth_type && !connected)} onClick={() => setTesting(true)}>Send a test email</Button>} />
      <UsageNotice list={usage} kind="smtp" />
      <section class="panel form">
        <Text label="Profile name" value={s.name} onValue={(name) => set({ name })} autofocus={!profile.id} />
        <Text label="Sent from" type="email" mono placeholder="noreply@example.com" value={s.from_address} onValue={(from_address) => set({ from_address })} hint="Only the address. The name recipients see is set in the email template. Use a domain this server may send for, or SPF will fail." />
        <Text label="Mail server" mono placeholder="smtp.example.com:587" value={s.host} onValue={(host) => set({ host })} hint="With the port. Without one, port 25 is used." />
        <SignIn login={s} host={s.host} use="send" set={set} onSwitch={(v) => set(switchTo(v, s))} />
        <Connection saved={profile} login={s} disabled={!cleaned.from_address} connect={connect} />
      </section>
      <section class="panel stack">
        <h2>Extra headers</h2>
        <p class="soft">Added to every email. Variables such as {"{{.RId}}"} work here too.</p>
        {headers.map((h, i) => (
          <div key={i} class="with-button">
            <Text label="Name" mono placeholder="X-Custom-Header" value={h.key} onValue={(key) => header(i, { key })} />
            <Text label="Value" mono value={h.value} onValue={(value) => header(i, { value })} />
            <Button kind="quiet" icon="trash" label="Remove header" onClick={() => set({ headers: headers.filter((_, j) => j !== i) })} />
          </div>
        ))}
        <div><Button icon="plus" onClick={() => set({ headers: [...headers, { key: "", value: "" }] })}>Add a header</Button></div>
      </section>
      <div class="savebar"><span>{dirty ? "Unsaved changes" : ""}</span><Button href="/sending_profiles">Cancel</Button>{usage.length > 0 && <Button icon="copy" onClick={() => save(true)}>Save as a copy</Button>}<Button kind="primary" onClick={() => save(false)}>Save profile</Button></div>
      {testing && <TestEmailDialog request={{ template: {}, url: "", smtp: cleaned }} onClose={() => setTesting(false)} />}
    </>
  );
}
