// The checks shown before a campaign is launched.
import { checkPeople, domainOf } from "./recipients.ts";
import type { CampaignConfig, Person } from "./types.ts";

export type Step = "basics" | "message" | "recipients" | "sending";

export interface Check {
  level: "error" | "warn" | "info";
  step: Step;
  text: string;
  /** About single addresses, which the recipients step lists itself. */
  addresses?: boolean;
}

const addressOf = (s: string): string => (s.match(/<([^<>]+)>/)?.[1] ?? s).trim();
const plural = (n: number, one: string, many: string): string => `${n} ${n === 1 ? one : many}`;

/** People after removing repeated addresses, the way the server does it. */
export function uniquePeople(people: Person[]): Person[] {
  const seen = new Set<string>();
  return people.filter((p) => !seen.has(p.email.toLowerCase()) && seen.add(p.email.toLowerCase()));
}

export function preflight(c: CampaignConfig, people: Person[], now: Date, readCode: boolean): Check[] {
  const out: Check[] = [];
  const add = (level: Check["level"], step: Step, text: string) => void out.push({ level, step, text });
  const sms = c.campaign_type === "sms";

  if (!c.name.trim()) add("error", "basics", "Give the campaign a name.");
  if (!c.page) add("error", "message", "Choose a landing page.");
  if (!sms && !c.template) add("error", "message", "Choose an email template.");
  if (!sms && !c.smtp) add("error", "message", "Choose a sending profile.");
  else if (!sms && c.smtp?.not_connected) add("error", "message", "The sending profile isn't connected to its account yet. Open the profile and connect it.");

  if (!c.url.trim()) add("error", "message", "Enter the link address (URL).");
  else {
    try {
      const u = new URL(c.url);
      if (u.protocol !== "https:" && u.protocol !== "http:") add("error", "message", "The link must start with https:// or http://.");
      else if (u.protocol === "http:") add("warn", "message", "The link uses http://, so browsers will mark the page as not secure.");
      if (/^(localhost|127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(u.hostname)) {
        add("warn", "message", `The link points to ${u.hostname}, which recipients outside your network can't reach.`);
      }
      if (u.searchParams.has("keyname")) add("error", "message", "Remove “keyname” from the link. It is added for every recipient.");
    } catch {
      add("error", "message", "The link is not a complete address. It should look like https://portal.example.com/login.");
    }
  }

  const t = c.template;
  if (!sms && t) {
    const body = t.html + t.text;
    const attachments = t.attachments;
    if (!/\{\{[^}]*\.(URL|QR|BaseURL|RId)\b/.test(body)) {
      add(attachments.length ? "info" : "warn", "message", "The template has no {{.URL}} or {{.QR}}, so the email contains no tracked link.");
    }
    if (!/\{\{[^}]*\.(Tracker|TrackingURL)\b/.test(t.html)) add("info", "message", "The template has no tracking image, so opened emails won't be counted.");
    if (!t.subject.trim()) add("warn", "message", "The email has no subject.");
    if (c.host_attachment && !attachments.length) add("error", "message", "“Host the attachment” needs a template with an attachment.");
    if (c.host_attachment && attachments.length > 1) add("warn", "message", `Only the first attachment (${attachments[0]!.name}) is hosted. The others are not delivered.`);
    if (c.smtp && t.envelope_sender) {
      const shown = domainOf(addressOf(t.envelope_sender));
      const real = domainOf(c.smtp.from_address);
      if (c.smtp.auth_type === "google") {
        const account = c.smtp.username ?? "";
        if (addressOf(t.envelope_sender).toLowerCase() !== account.toLowerCase()) add("warn", "message", `Gmail will show ${account} as the sender, unless ${addressOf(t.envelope_sender)} is an alias of that account.`);
      } else if (shown !== real) add("warn", "message", `The visible sender uses ${shown}, but the email is sent from ${real}. SPF/DMARC may reject it.`);
    }
    for (const [field, re, label] of [["first_name", /\.FirstName\b/, "first name"], ["last_name", /\.LastName\b/, "last name"], ["position", /\.Position\b/, "position"], ["phone", /\.Phone\b/, "phone number"]] as const) {
      const missing = people.filter((p) => !p[field].trim()).length;
      if (missing && re.test(body + t.subject)) add("warn", "recipients", `The template uses the ${label}, but ${plural(missing, "recipient has", "recipients have")} none.`);
    }
  }
  if (c.page?.capture_passwords) {
    if (readCode) add("info", "message", "The page saves passwords. They are stored encrypted.");
    else add("error", "message", "The page saves passwords, which takes a read code. Create one in Settings.");
  }
  if (c.page && !c.page.capture_credentials && /<form/i.test(c.page.html)) add("info", "message", "The page has a form, but submitted data won't be saved.");

  if (!c.groups.length) add("error", "recipients", "Choose at least one group.");
  else if (!people.length) add("error", "recipients", "The chosen groups are empty.");
  const issues = checkPeople(people).flat();
  const bad = issues.filter((i) => i.level === "error" && !i.text.startsWith("Duplicate")).length;
  const suspicious = issues.filter((i) => i.level === "warn").length;
  if (bad) out.push({ level: "error", step: "recipients", text: `${plural(bad, "address is", "addresses are")} not valid.`, addresses: true });
  if (suspicious) out.push({ level: "warn", step: "recipients", text: `${plural(suspicious, "address looks", "addresses look")} like a typo.`, addresses: true });
  if (sms) {
    const noPhone = people.filter((p) => !p.phone.trim()).length;
    if (noPhone) add("warn", "recipients", `${plural(noPhone, "recipient has", "recipients have")} no phone number.`);
  } else {
    const start = c.launch_date ? new Date(c.launch_date) : now;
    if (c.launch_date && start < now) add("warn", "sending", "The start time has passed, so sending begins right away.");
    if (c.send_by_date && new Date(c.send_by_date) <= (start < now ? now : start)) add("error", "sending", "The end of sending must be after its start.");
  }
  return out;
}
