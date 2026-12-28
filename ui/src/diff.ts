import type { CampaignConfig } from "./types.ts";

export interface Change {
  /** Section and field, e.g. "Template: subject". */
  label: string;
  before: string;
  after: string;
}

const FIELDS: [string, (c: CampaignConfig) => unknown, boolean?][] = [
  ["Name", (c) => c.name],
  ["Link address", (c) => c.url],
  ["End of sending", (c) => (c.send_by_date.startsWith("0001-") ? "" : c.send_by_date)],
  ["Start of sending", (c) => c.launch_date],
  ["Recipients", (c) => c.recipients],
  ["Groups", (c) => c.groups.map((g) => g.name).join(", ")],
  ["Email template", (c) => c.template?.name],
  ["Subject", (c) => c.template?.subject],
  ["Visible sender", (c) => c.template?.envelope_sender],
  ["Email HTML", (c) => c.template?.html, true],
  ["Email plain text", (c) => c.template?.text, true],
  ["Attachments", (c) => c.template?.attachments.map((a) => `${a.name} (${a.sha256?.slice(0, 8)}${a.password_protected ? ", password" : ""})`).join(", ")],
  ["Landing page", (c) => c.page?.name],
  ["Landing page HTML", (c) => c.page?.html, true],
  ["Redirect after submitting", (c) => c.page?.redirect_url],
  ["Save submitted data", (c) => (c.page?.capture_credentials ? "yes" : "no")],
  ["Save passwords", (c) => (c.page?.capture_passwords ? "yes" : "no")],
  ["Sending profile", (c) => c.smtp?.name],
  ["Mail server", (c) => c.smtp?.host],
  ["Mail server user", (c) => c.smtp?.username],
  ["Sent from", (c) => c.smtp?.from_address],
  ["Extra headers", (c) => c.smtp?.headers?.map((h) => `${h.key}: ${h.value}`).join(", ")],
];

/** Lists what differs between two configurations of the same campaign. */
export function diffConfig(a: CampaignConfig, b: CampaignConfig): Change[] {
  return FIELDS.flatMap(([label, get, long]) => {
    const before = String(get(a) ?? "");
    const after = String(get(b) ?? "");
    if (before === after) return [];
    return [{ label, before: long ? `${before.length} characters` : before, after: long ? `${after.length} characters` : after }];
  });
}
