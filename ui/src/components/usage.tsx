import { useEffect, useState } from "preact/hooks";
import { api } from "../api.ts";
import { plural } from "../lib.ts";
import type { ActiveCampaign } from "../types.ts";
import { Notice } from "../ui.tsx";

type Kind = "template" | "page" | "smtp";

export const usedBy = (active: ActiveCampaign[], kind: Kind, id: number): ActiveCampaign[] =>
  active.filter((c) => c[`${kind}_id`] === id && (kind === "page" || c.campaign_type !== "sms"));

/** Links to the campaigns in a list cell. */
export function UsedBy({ list }: { list: ActiveCampaign[] }) {
  return <>{list.slice(0, 3).map((c) => <div key={c.id}><a href={`/campaigns/${c.id}`}>{c.name}</a></div>)}{list.length > 3 && <div class="soft">and {list.length - 3} more</div>}</>;
}

/** What to say before deleting something. */
export function deleteWarning(list: ActiveCampaign[], kind: Kind): string {
  if (!list.length) return "No active campaign uses it. Completed campaigns keep their results.";
  const names = list.map((c) => `“${c.name}”`).join(", ");
  const waiting = list.reduce((n, c) => n + c.waiting, 0);
  if (kind === "page") return `Used by ${plural(list.length, "active campaign")}: ${names}. Links in messages already sent will show an error.`;
  return `Used by ${plural(list.length, "active campaign")}: ${names}. ${waiting ? `${plural(waiting, "email")} still waiting won't be sent until you choose another one on the Edit tab of the campaign.` : "No emails are waiting there."}`;
}

/** The active campaigns that a change to this object reaches. */
export function useUsage(kind: Kind, id: number): ActiveCampaign[] {
  const [list, setList] = useState<ActiveCampaign[]>([]);
  // Without this list the form still works, so a failure isn't reported.
  useEffect(() => { if (id) api.campaigns.active().then((all) => setList(usedBy(all, kind, id)), () => {}); }, []);
  return list;
}

export function UsageNotice({ list, kind }: { list: ActiveCampaign[]; kind: Kind }) {
  if (!list.length) return null;
  return (
    <Notice level="warn">
      <b>Used by {plural(list.length, "active campaign")}.</b> {kind === "page" ? "Saving changes what people see when they open links they already have." : "Saving changes the emails that are still waiting."} To leave the campaigns alone, use “Save as a copy”.
      <ul class="plain-list">{list.map((c) => <li key={c.id}><a href={`/campaigns/${c.id}`}>{c.name}</a>{kind !== "page" && <span class="soft">, {c.waiting ? `${plural(c.waiting, "email")} waiting` : "no emails waiting"}</span>}</li>)}</ul>
    </Notice>
  );
}

/** The name to save a copy under. */
export const copyName = (name: string, original: string): string => (name.trim() === original.trim() ? `Copy of ${name.trim()}` : name.trim());
