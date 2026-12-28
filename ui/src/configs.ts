// Conversions from the stored objects to the parts of a CampaignConfig.
import type { CampaignConfig, Page, Profile, Template } from "./types.ts";

export const templateConfig = (t: Template): CampaignConfig["template"] => ({
  name: t.name, envelope_sender: t.envelope_sender, subject: t.subject, text: t.text, html: t.html,
  attachments: (t.attachments ?? []).map((a) => ({ name: a.name, type: a.type, size: Math.floor((a.content.replace(/=+$/, "").length * 3) / 4), password_protected: !!a.password })),
});
export const pageConfig = (p: Page): CampaignConfig["page"] => ({
  name: p.name, html: p.html, capture_credentials: p.capture_credentials, capture_passwords: p.capture_passwords, redirect_url: p.redirect_url,
});
export const profileConfig = (s: Profile): CampaignConfig["smtp"] => ({
  name: s.name, host: s.host, username: s.username ?? "", from_address: s.from_address, ignore_cert_errors: s.ignore_cert_errors, headers: s.headers ?? [],
  auth_type: s.auth_type, not_connected: !!s.auth_type && !s.oauth_connected,
});
export const byName = <V extends { name: string }>(list: V[], name: string): V | undefined => list.findLast((v) => v.name === name);
/** Names to choose from. Campaigns refer to things by name, and the newest one with a name is used. */
export function options(list: { name: string }[]): { value: string; label: string }[] {
  const count = new Map<string, number>();
  for (const { name } of list) count.set(name, (count.get(name) ?? 0) + 1);
  return [...count].sort(([a], [b]) => a.localeCompare(b)).map(([value, n]) => ({ value, label: n > 1 ? `${value} (newest of ${n})` : value }));
}
