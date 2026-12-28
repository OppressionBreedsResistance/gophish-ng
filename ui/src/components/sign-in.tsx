import { errorText, toastLater } from "../lib.ts";
import type { Login, Profile } from "../types.ts";
import { Button, Check, Copyable, Icon, Notice, Pick, Text } from "../ui.tsx";

type Provider = "google" | "microsoft";
const PROVIDERS: Record<Provider, { name: string; host: string; imap: string; console: string; consoleName: string }> = {
  google: { name: "Google", host: "smtp.gmail.com:587", imap: "imap.gmail.com", console: "https://console.cloud.google.com/auth/clients", consoleName: "Google Cloud console" },
  microsoft: { name: "Microsoft", host: "smtp.office365.com:587", imap: "outlook.office365.com", console: "https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade", consoleName: "Microsoft Entra admin center" },
};
const GUIDE = "https://oppressionbreedsresistance.github.io/gophish-ng/features/google-microsoft-accounts/";

/** What the account is for: sending emails, or watching a mailbox. */
type Use = "send" | "watch";

const redirectAddress = (): string => `${location.origin}/oauth/callback`;

/** Whether the connection of the saved settings is still good after the changes. Another account or client needs a new one. */
export const stillConnected = (saved: Login, now: Login): boolean =>
  !!saved.oauth_connected && now.auth_type === saved.auth_type && trimLogin(now).oauth_client_id === saved.oauth_client_id && (now.oauth_tenant?.trim() || "") === (saved.oauth_tenant || "") && (now.auth_type !== "google" || now.username?.trim().toLowerCase() === saved.username?.toLowerCase());

/** Without the spaces that come along when copying. Passwords stay as they are. */
export const trimLogin = <L extends Login>(s: L): L =>
  s.auth_type ? { ...s, username: s.username?.trim(), oauth_client_id: s.oauth_client_id?.trim(), oauth_client_secret: s.oauth_client_secret?.trim(), oauth_tenant: s.oauth_tenant?.trim() } : s;

/** Leaves for the page of the provider. What was entered has to be saved before. */
export async function leaveToConnect(start: (redirect: string) => Promise<string>): Promise<void> {
  let next = "";
  try {
    next = await start(redirectAddress());
  } catch (e) {
    toastLater(`Saved, but not connected: ${errorText(e)}`);
  }
  setTimeout(() => (next ? location.assign(next) : location.reload()));
}

/** What changes in a sending profile together with the way to sign in. */
export function switchTo(auth_type: Profile["auth_type"], s: Profile): Partial<Profile> {
  if (!auth_type) return { auth_type };
  const known = Object.values(PROVIDERS).some((p) => p.host === s.host);
  return {
    auth_type, ignore_cert_errors: false,
    host: s.host.trim() && !known ? s.host : PROVIDERS[auth_type].host,
    username: s.username?.includes("@") ? s.username : s.from_address,
  };
}

export const imapServer = (auth_type: Login["auth_type"], host: string): string => {
  const known = Object.values(PROVIDERS).some((p) => p.imap === host.trim());
  return auth_type && (!host.trim() || known) ? PROVIDERS[auth_type].imap : host;
};

/** The fields about signing in to a mail server. */
export function SignIn({ login: s, host: address, use, set, onSwitch }: { login: Login; host: string; use: Use; set: (patch: Partial<Login>) => void; onSwitch: (v: Login["auth_type"]) => void }) {
  const host = address.toLowerCase();
  const own = host.includes("gmail.com") ? "Gmail" : host.includes("office365.com") || host.includes("outlook.com") ? "Microsoft" : "";
  return (
    <>
      <Pick label="Sign in with" value={s.auth_type} onValue={(v) => onSwitch(v as Login["auth_type"])} options={[{ value: "", label: "Username and password" }, { value: "google", label: "Google account (Gmail, Google Workspace)" }, { value: "microsoft", label: "Microsoft account (Microsoft 365, Outlook)" }]} />
      {s.auth_type ? <Account login={s} use={use} set={set} provider={s.auth_type} /> : <>
        <Text label="Username" autocomplete="off" value={s.username ?? ""} onValue={(username) => set({ username })} />
        <Text label="Password" type="password" autocomplete="new-password" value={s.password ?? ""} onValue={(password) => set({ password })} />
        {own === "Gmail" && <Notice level="info">Gmail doesn't accept the password of the account here. Choose “Google account” above, or enter an app password, which needs 2-Step Verification on that account.</Notice>}
        {own === "Microsoft" && <Notice level="info">{use === "send" ? "Microsoft is switching off passwords for sending." : "Microsoft doesn't accept passwords here any more."} Choose “Microsoft account” above.</Notice>}
        <Check label="Ignore certificate errors" hint="Needed for a server with a self-signed certificate. Anyone on the way could then read the password." checked={s.ignore_cert_errors} onChange={(ignore_cert_errors) => set({ ignore_cert_errors })} />
      </>}
    </>
  );
}

function Account({ login: s, use, set, provider }: { login: Login; use: Use; set: (patch: Partial<Login>) => void; provider: Provider }) {
  const p = PROVIDERS[provider];
  const google = provider === "google";
  const publicIP = /^(\d+\.){3}\d+$|^\[/.test(location.hostname) && !location.hostname.startsWith("127.") && location.hostname !== "[::1]";
  return (
    <>
      <Text label="Account" type="email" mono placeholder="name@gmail.com" value={s.username ?? ""} onValue={(username) => set({ username })} hint={use === "watch" ? "The mailbox to which people forward suspicious emails." : google ? "Gmail shows recipients this address, or one of the account's aliases, whatever sender the template has." : "The mailbox that sends. It can be a shared mailbox that the connected account may send from."} />
      {publicIP && <Notice level="warn">{p.name} doesn't accept a panel opened by its IP address. Open it as localhost through an SSH tunnel, or under a domain name.</Notice>}
      <details class="guide" open={!s.oauth_client_id}>
        <summary><Icon name="chevron" />How to get the client ID and secret</summary>
        <ol>
          <li>Open the <a href={p.console} target="_blank" rel="noreferrer">{p.consoleName}</a> and {google ? <>create a client of the type <b>Web application</b>.</> : <>register an application with a redirect address of the type <b>Web</b>.</>}</li>
          <li>Enter this redirect address there: <Copyable text={redirectAddress()} /></li>
          <li>{google ? <>Under Audience choose <b>Personal</b> if the application belongs to this account, or publish the application. In testing, the connection ends after 7 days.</> : <>Under API permissions add the delegated permission <b>{use === "send" ? "SMTP.Send" : "IMAP.AccessAsUser.All"}</b>, and create a client secret. {use === "send" ? "SMTP" : "IMAP"} has to be allowed for the mailbox.</>}</li>
          <li>Copy the client ID and secret to the fields below. One application can serve sending profiles and the mailbox with reported emails.</li>
        </ol>
        <a href={GUIDE} target="_blank" rel="noreferrer">Step by step guide</a>
      </details>
      <Text label="Client ID" mono value={s.oauth_client_id ?? ""} onValue={(v) => set({ oauth_client_id: v })} />
      <Text label="Client secret" type="password" autocomplete="new-password" value={s.oauth_client_secret ?? ""} onValue={(v) => set({ oauth_client_secret: v })} />
      {!google && <Text label="Tenant" mono placeholder="contoso.onmicrosoft.com" value={s.oauth_tenant ?? ""} onValue={(v) => set({ oauth_tenant: v })} hint="Needed if the application is only for one organisation." />}
    </>
  );
}

/** Shows whether the account is connected, and the button to do it. */
export function Connection({ saved, login: s, disabled, connect }: { saved: Login; login: Login; disabled?: boolean; connect: () => Promise<void> }) {
  if (!s.auth_type) return null;
  const connected = stillConnected(saved, s);
  const name = PROVIDERS[s.auth_type].name;
  return (
    <>
      {connected
        ? <Notice level="ok">Connected to {saved.oauth_account}.</Notice>
        : <Notice level="warn">Not connected yet. {name} will ask the owner of the account to allow it.</Notice>}
      <div><Button kind={connected ? "plain" : "primary"} disabled={disabled || !s.username?.trim() || !s.oauth_client_id?.trim() || !s.oauth_client_secret?.trim()} onClick={connect}>{connected ? "Save and connect again" : `Save and connect to ${name}`}</Button></div>
    </>
  );
}
