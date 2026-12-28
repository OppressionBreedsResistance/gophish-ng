import { api } from "../api.ts";
import { RowActions } from "../components/list-page.tsx";
import { deleteWarning, UsedBy, usedBy } from "../components/usage.tsx";
import { fmtDate, useLoad } from "../lib.ts";
import { Button, Empty, Head, Ready, Table } from "../ui.tsx";

export default function Profiles() {
  const load = useLoad(async () => { const [rows, active] = await Promise.all([api.profiles.list(), api.campaigns.active()]); return { rows, active }; });
  const add = <Button kind="primary" icon="plus" href="/sending_profiles/new">New profile</Button>;
  return (
    <>
      <Head title="Sending profiles" actions={add} />
      <Ready load={load}>{({ rows, active }) => rows.length === 0
        ? <Empty title="No sending profiles yet" action={add}>A profile holds the mail server that campaigns are sent through.</Empty>
        : <Table rows={rows} id={(s) => s.id} search={(s) => `${s.name} ${s.host} ${s.from_address}`} placeholder="Search profiles" sort={["modified", -1]} columns={[
          { key: "name", title: "Profile", sort: (s) => s.name, cell: (s) => <a href={`/sending_profiles/${s.id}`}>{s.name}</a> },
          { key: "from", title: "Sent from", sort: (s) => s.from_address, cell: (s) => <span class="mono break">{s.from_address}</span> },
          { key: "host", title: "Mail server", sort: (s) => s.host, cell: (s) => <><span class="mono break">{s.host}</span>{s.auth_type && !s.oauth_connected && <div><span class="badge warn">Not connected</span></div>}</> },
          { key: "used", title: "Used by", sort: (s) => usedBy(active, "smtp", s.id).length, cell: (s) => <UsedBy list={usedBy(active, "smtp", s.id)} /> },
          { key: "modified", title: "Changed", class: "nowrap", sort: (s) => s.modified_date, cell: (s) => fmtDate(s.modified_date) },
          { key: "actions", title: <span class="sr">Actions</span>, class: "shrink", cell: (s) => <RowActions name={s.name} what="profile" href={`/sending_profiles/${s.id}`} copyHref={`/sending_profiles/new?copy=${s.id}`} remove={() => api.profiles.remove(s.id)} reload={load.reload} warning={deleteWarning(usedBy(active, "smtp", s.id), "smtp")} /> },
        ]} />}
      </Ready>
    </>
  );
}
