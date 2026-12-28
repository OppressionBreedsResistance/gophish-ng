import { useState } from "preact/hooks";
import { api } from "../api.ts";
import { MiniFunnel } from "../components/charts.tsx";
import { fmtDate, hasDate, useLoad } from "../lib.ts";
import type { CampaignSummary } from "../types.ts";
import { Badge, Button, confirm, Empty, Head, Ready, Table, Tabs, toast } from "../ui.tsx";

export function CampaignTable({ rows, reload, searchable = true }: { rows: CampaignSummary[]; reload: () => Promise<void>; searchable?: boolean }) {
  const remove = async (c: CampaignSummary) => {
    if (await deleteCampaign(c.id, c.name, c.stats.total)) await reload();
  };
  return (
    <Table rows={rows} id={(c) => c.id} search={searchable ? (c) => `${c.name} ${c.status}` : undefined} placeholder="Search campaigns" sort={["created", -1]} columns={[
      { key: "name", title: "Campaign", sort: (c) => c.name, cell: (c) => <><a href={`/campaigns/${c.id}`}>{c.name}</a>{c.campaign_type === "sms" && <span class="tag">SMS</span>}</> },
      { key: "status", title: "Status", class: "nowrap", sort: (c) => c.status, cell: (c) => <Badge status={c.status} /> },
      { key: "created", title: "Started", class: "nowrap", sort: (c) => (hasDate(c.launch_date) ? c.launch_date : c.created_date), cell: (c) => fmtDate(hasDate(c.launch_date) ? c.launch_date : c.created_date) },
      { key: "total", title: "People", class: "num", sort: (c) => c.stats.total, cell: (c) => c.stats.total },
      { key: "funnel", title: "Progress", cell: (c) => <MiniFunnel s={c.stats} sms={c.campaign_type === "sms"} /> },
      { key: "sent", title: "Sent", class: "num", sort: (c) => emailOnly(c, c.stats.sent), cell: (c) => (c.campaign_type === "sms" ? NOT_KNOWN : c.stats.sent) },
      { key: "opened", title: "Opened", class: "num", sort: (c) => emailOnly(c, c.stats.opened), cell: (c) => (c.campaign_type === "sms" ? NOT_KNOWN : c.stats.opened) },
      { key: "clicked", title: "Clicked", class: "num", sort: (c) => c.stats.clicked, cell: (c) => c.stats.clicked },
      { key: "submitted", title: "Submitted", class: "num", sort: (c) => c.stats.submitted_data, cell: (c) => c.stats.submitted_data },
      { key: "reported", title: "Reported", class: "num", sort: (c) => c.stats.email_reported, cell: (c) => c.stats.email_reported },
      { key: "actions", title: <span class="sr">Actions</span>, class: "shrink", cell: (c) => (
        <div class="row-actions">
          <Button kind="quiet" icon="copy" label={`Copy ${c.name}`} href={`/campaigns/new?copy=${c.id}`} />
          <Button kind="quiet" icon="trash" label={`Delete ${c.name}`} onClick={() => void remove(c)} />
        </div>
      ) },
    ]} />
  );
}

// gophish doesn't send text messages, so it can't tell who got or read one.
const emailOnly = (c: CampaignSummary, n: number) => (c.campaign_type === "sms" ? -1 : n);
const NOT_KNOWN = <span class="soft" title="gophish doesn't send text messages, so this isn't known">–</span>;

export async function deleteCampaign(id: number, name: string, people: number): Promise<boolean> {
  const ok = await confirm({
    title: `Delete “${name}”?`, action: "Delete campaign", danger: true, run: () => api.campaigns.remove(id),
    body: <p>This deletes the results of {people} {people === 1 ? "person" : "people"} for good, and the links that were sent stop working. To only stop the campaign, complete it instead.</p>,
  });
  if (ok) toast(`Deleted “${name}”`);
  return ok;
}

export default function Campaigns() {
  const load = useLoad(api.campaigns.summary);
  const [tab, setTab] = useState<"active" | "done">(location.hash === "#completed" ? "done" : "active");
  const add = <Button kind="primary" icon="plus" href="/campaigns/new">New campaign</Button>;
  const pick = (t: "active" | "done") => { setTab(t); history.replaceState(null, "", t === "done" ? "#completed" : location.pathname); };
  return (
    <>
      <Head title="Campaigns" actions={add} />
      <Ready load={load}>{(all) => {
        if (!all.length) return <Empty title="No campaigns yet" action={add}>You need a sending profile, an email template, a landing page and a group of recipients first.</Empty>;
        const done = all.filter((c) => c.status === "Completed");
        const active = all.filter((c) => c.status !== "Completed");
        return (
          <>
            <Tabs value={tab} onValue={pick} tabs={[{ key: "active", label: `Active (${active.length})` }, { key: "done", label: `Completed (${done.length})` }]} />
            <CampaignTable key={tab} rows={tab === "active" ? active : done} reload={load.reload} />
          </>
        );
      }}</Ready>
    </>
  );
}
