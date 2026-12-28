import { api } from "../api.ts";
import { fmtDate, plural, useLoad } from "../lib.ts";
import type { ActiveCampaign } from "../types.ts";
import { Button, Empty, Head, Icon, type Kids, Ready, SubHead } from "../ui.tsx";
import { CampaignTable } from "./campaigns.tsx";

const OBJECTS = { template: "email template", page: "landing page", smtp: "sending profile" };
interface Item { key: string; level: "error" | "warn" | "info"; href: string; name: string; text: Kids; link: string }

/** What needs a decision, the most urgent first. */
function attention(active: ActiveCampaign[]): Item[] {
  const out: Item[] = [];
  for (const c of active) {
    const at = `/campaigns/${c.id}`;
    // A deleted template or profile only matters while there is something to send.
    const missing = c.missing.filter((m) => m === "page" || c.waiting > 0);
    if (missing.length) out.push({ key: `${c.id}m`, level: "error", href: `${at}#edit`, name: c.name, text: `The ${missing.map((m) => OBJECTS[m]).join(" and the ")} was deleted. ${missing.includes("page") ? "Its links don't work." : `${plural(c.waiting, "email")} can't be sent.`}`, link: "Choose another" });
    if (c.failed) out.push({ key: `${c.id}f`, level: "error", href: `${at}?show=failed`, name: c.name, text: `${plural(c.failed, "email")} failed.`, link: "Show who" });
    if (c.unsent) out.push({ key: `${c.id}u`, level: "warn", href: `${at}?show=unsent`, name: c.name, text: `${plural(c.unsent, "person", "people")} didn't get the email and ${c.unsent === 1 ? "isn't" : "aren't"} in the queue.`, link: "Show who" });
    if (c.status === "Queued") out.push({ key: `${c.id}s`, level: "info", href: `${at}#configuration`, name: c.name, text: `Starts sending on ${fmtDate(c.launch_date)}.`, link: "Check it" });
  }
  const order = { error: 0, warn: 1, info: 2 };
  return out.sort((a, b) => order[a.level] - order[b.level]);
}

export default function Dashboard() {
  const load = useLoad(async () => {
    const [all, active] = await Promise.all([api.campaigns.summary(), api.campaigns.active()]);
    return { all, items: attention(active) };
  });
  const add = <Button kind="primary" icon="plus" href="/campaigns/new">New campaign</Button>;
  return (
    <>
      <Head title="Dashboard" actions={add} />
      <Ready load={load}>{({ all, items }) => {
        if (!all.length) return <Empty title="No campaigns yet" action={add}>Your active campaigns, and anything that needs your attention, will be here.</Empty>;
        const running = all.filter((c) => c.status !== "Completed");
        const done = all.filter((c) => c.status === "Completed").sort((a, b) => b.completed_date.localeCompare(a.completed_date)).slice(0, 5);
        return (
          <>
            {items.length > 0 && (
              <section class="panel">
                <h2>Needs attention</h2>
                <ul class="rows">
                  {items.map((i) => <li key={i.key} class={i.level}><Icon name={i.level} /><span><b>{i.name}</b> {i.text}</span><a href={i.href}>{i.link}</a></li>)}
                </ul>
              </section>
            )}
            <SubHead title={`Active campaigns (${running.length})`} actions={<Button href="/campaigns">All campaigns</Button>} />
            {running.length ? <CampaignTable rows={running} reload={load.reload} searchable={false} /> : <p class="soft">No campaign is active now.</p>}
            {done.length > 0 && <><SubHead title="Recently completed" /><CampaignTable rows={done} reload={load.reload} searchable={false} /></>}
          </>
        );
      }}</Ready>
    </>
  );
}
