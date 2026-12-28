import { useState } from "preact/hooks";
import { fmtDate, fmtSize, hasDate, plural } from "../lib.ts";
import type { Step } from "../preflight.ts";
import type { CampaignConfig } from "../types.ts";
import { Button, Dialog, type Kids } from "../ui.tsx";
import { MailPreview, PagePreview } from "./preview.tsx";

const Row = ({ label, children }: { label: string; children: Kids }) => <><dt>{label}</dt><dd>{children}</dd></>;
const yes = (v: boolean) => (v ? "Yes" : "No");

/** What the first recipient's link will look like. */
export function linkExample(url: string): string {
  if (!url) return "–";
  return `${url}${url.includes("?") ? "&" : "?"}keyname=…`;
}

type SectionProps = { title: string; step: Step; onEdit?: (s: Step) => void; action?: Kids; children: Kids };
const Section = ({ title, step, onEdit, action, children }: SectionProps) => (
  <section class="config-section">
    <header><h3>{title}</h3><div>{action}{onEdit && <Button kind="quiet" icon="pencil" label={`Change: ${title}`} onClick={() => onEdit(step)}>Change</Button>}</div></header>
    <dl>{children}</dl>
  </section>
);

/** The complete configuration of a campaign, written out. */
export function ConfigView({ config: c, onEdit, recipients, draft }: { config: CampaignConfig; onEdit?: (s: Step) => void; recipients?: Kids; draft?: boolean }) {
  const [preview, setPreview] = useState<"mail" | "page">();
  const sms = c.campaign_type === "sms";
  const { template: t, page: p, smtp: s } = c;
  return (
    <div class="config">
      <Section title="Campaign" step="basics" onEdit={onEdit}>
        <Row label="Name">{c.name || "–"}</Row>
        <Row label="Type">{sms ? "SMS, sent by you from the exported list" : "Email"}</Row>
      </Section>
      {!sms && (
        <Section title="Sender" step="message" onEdit={onEdit}>
          <Row label="Recipients see"><span class="mono">{t?.envelope_sender || s?.from_address || "–"}</span></Row>
          <Row label="Sent from"><span class="mono">{s?.from_address || "–"}</span></Row>
          <Row label="Sending profile">{s?.name || "–"}</Row>
          <Row label="Mail server"><span class="mono">{s?.host || "–"}{s?.username ? `, ${s.username}` : ""}</span></Row>
          {s?.ignore_cert_errors && <Row label="Certificate errors">Ignored</Row>}
          {!!s?.headers?.length && <Row label="Extra headers">{s.headers.map((h) => <div key={h.key} class="mono">{h.key}: {h.value}</div>)}</Row>}
        </Section>
      )}
      {!sms && (
        <Section title="Email" step="message" onEdit={onEdit} action={t && t.name !== "[Deleted]" && <Button kind="quiet" icon="eye" onClick={() => setPreview("mail")}>Preview</Button>}>
          <Row label="Template">{t?.name || "–"}</Row>
          <Row label="Subject">{t?.subject || "–"}</Row>
          <Row label="Attachments">
            {t?.attachments.length ? t.attachments.map((a) => <div key={a.name}><span class="mono">{a.name}</span> <span class="soft">{fmtSize(a.size)}{a.password_protected ? ", ZIP password set" : ""}</span></div>) : "None"}
          </Row>
          {!!t?.attachments.length && <Row label="Delivery">{c.host_attachment ? "Hosted: the link in the email downloads the file" : "Attached to the email"}</Row>}
        </Section>
      )}
      <Section title="Link and landing page" step="message" onEdit={onEdit} action={p && p.name !== "[Deleted]" && <Button kind="quiet" icon="eye" onClick={() => setPreview("page")}>Preview</Button>}>
        <Row label="Link"><span class="mono break">{linkExample(c.url)}</span></Row>
        <Row label="Landing page">{p?.name || "–"}{c.host_attachment && <span class="soft"> (not shown: the link downloads the file)</span>}</Row>
        <Row label="Saves submitted data">{p ? (p.capture_credentials ? (p.capture_passwords ? "Yes, including passwords" : "Yes, without passwords") : "No") : "–"}</Row>
        <Row label="Then goes to">{p?.redirect_url ? <span class="mono break">{p.redirect_url}</span> : "Stays on the page"}</Row>
      </Section>
      <Section title="Recipients" step="recipients" onEdit={onEdit}>
        <Row label="Number"><b>{c.recipients.toLocaleString("en-GB")}</b></Row>
        <Row label="Groups">{c.groups.length ? c.groups.map((g) => <div key={g.name}>{g.name} <span class="soft">{plural(g.num_targets, "person", "people")}</span></div>) : draft ? "None chosen" : "Not recorded"}</Row>
        {recipients}
      </Section>
      {!sms && (
        <Section title="Sending" step="sending" onEdit={onEdit}>
          <Row label="Starts">{hasDate(c.launch_date) ? fmtDate(c.launch_date) : "Right after launch"}</Row>
          <Row label="Pace">{hasDate(c.send_by_date) ? `Spread evenly until ${fmtDate(c.send_by_date)}` : "As fast as the mail server accepts"}</Row>
          <Row label="Hosted attachment">{yes(c.host_attachment)}</Row>
        </Section>
      )}
      {preview === "mail" && t && <Dialog size="large" title={`Email: ${t.name}`} onClose={() => setPreview(undefined)}><MailPreview template={t} from={s?.from_address} url={c.url} /></Dialog>}
      {preview === "page" && p && <Dialog size="large" title={`Landing page: ${p.name}`} onClose={() => setPreview(undefined)}><PagePreview html={p.html} url={c.url} /></Dialog>}
    </div>
  );
}
