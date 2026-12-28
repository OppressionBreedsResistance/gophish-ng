import { api } from "../api.ts";
import { RowActions } from "../components/list-page.tsx";
import { deleteWarning, UsedBy, usedBy } from "../components/usage.tsx";
import { fmtDate, useLoad } from "../lib.ts";
import { Button, Empty, Head, Ready, Table } from "../ui.tsx";

export default function Templates() {
  const load = useLoad(async () => { const [rows, active] = await Promise.all([api.templates.list(), api.campaigns.active()]); return { rows, active }; });
  const add = <Button kind="primary" icon="plus" href="/templates/new">New template</Button>;
  return (
    <>
      <Head title="Email templates" actions={add} />
      <Ready load={load}>{({ rows, active }) => rows.length === 0
        ? <Empty title="No templates yet" action={add}>Write a message or import an existing email.</Empty>
        : <Table rows={rows} id={(t) => t.id} search={(t) => `${t.name} ${t.subject} ${t.envelope_sender}`} placeholder="Search templates" sort={["modified", -1]} columns={[
          { key: "name", title: "Template", sort: (t) => t.name, cell: (t) => <a href={`/templates/${t.id}`}>{t.name}</a> },
          { key: "subject", title: "Subject", sort: (t) => t.subject, cell: (t) => t.subject },
          { key: "sender", title: "Visible sender", sort: (t) => t.envelope_sender, cell: (t) => <span class="mono break">{t.envelope_sender}</span> },
          { key: "files", title: "Attachments", class: "num", sort: (t) => t.attachments?.length ?? 0, cell: (t) => t.attachments?.length || "" },
          { key: "used", title: "Used by", sort: (t) => usedBy(active, "template", t.id).length, cell: (t) => <UsedBy list={usedBy(active, "template", t.id)} /> },
          { key: "modified", title: "Changed", class: "nowrap", sort: (t) => t.modified_date, cell: (t) => fmtDate(t.modified_date) },
          { key: "actions", title: <span class="sr">Actions</span>, class: "shrink", cell: (t) => <RowActions name={t.name} what="template" href={`/templates/${t.id}`} copyHref={`/templates/new?copy=${t.id}`} remove={() => api.templates.remove(t.id)} reload={load.reload} warning={deleteWarning(usedBy(active, "template", t.id), "template")} /> },
        ]} />}
      </Ready>
    </>
  );
}
