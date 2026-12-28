import { api } from "../api.ts";
import { RowActions } from "../components/list-page.tsx";
import { deleteWarning, UsedBy, usedBy } from "../components/usage.tsx";
import { fmtDate, useLoad } from "../lib.ts";
import { Button, Empty, Head, Ready, Table } from "../ui.tsx";

export default function LandingPages() {
  const load = useLoad(async () => { const [rows, active] = await Promise.all([api.pages.list(), api.campaigns.active()]); return { rows, active }; });
  const add = <Button kind="primary" icon="plus" href="/landing_pages/new">New page</Button>;
  return (
    <>
      <Head title="Landing pages" actions={add} />
      <Ready load={load}>{({ rows, active }) => rows.length === 0
        ? <Empty title="No landing pages yet" action={add}>This is what recipients see after clicking the link. You can start from a copy of an existing website.</Empty>
        : <Table rows={rows} id={(p) => p.id} search={(p) => p.name} placeholder="Search pages" sort={["modified", -1]} columns={[
          { key: "name", title: "Page", sort: (p) => p.name, cell: (p) => <a href={`/landing_pages/${p.id}`}>{p.name}</a> },
          { key: "saves", title: "Saves", cell: (p) => (p.capture_passwords ? "Submitted data and passwords" : p.capture_credentials ? "Submitted data" : "Clicks only") },
          { key: "redirect", title: "Then goes to", cell: (p) => <span class="mono break">{p.redirect_url}</span> },
          { key: "used", title: "Used by", sort: (p) => usedBy(active, "page", p.id).length, cell: (p) => <UsedBy list={usedBy(active, "page", p.id)} /> },
          { key: "modified", title: "Changed", class: "nowrap", sort: (p) => p.modified_date, cell: (p) => fmtDate(p.modified_date) },
          { key: "actions", title: <span class="sr">Actions</span>, class: "shrink", cell: (p) => <RowActions name={p.name} what="page" href={`/landing_pages/${p.id}`} copyHref={`/landing_pages/new?copy=${p.id}`} remove={() => api.pages.remove(p.id)} reload={load.reload} warning={deleteWarning(usedBy(active, "page", p.id), "page")} /> },
        ]} />}
      </Ready>
    </>
  );
}
