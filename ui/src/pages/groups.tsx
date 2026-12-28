import { api } from "../api.ts";
import { RowActions } from "../components/list-page.tsx";
import { fmtDate, useLoad } from "../lib.ts";
import { Button, Empty, Head, Ready, Table } from "../ui.tsx";

export default function Groups() {
  const groups = useLoad(api.groups.summary);
  const add = <Button kind="primary" icon="plus" href="/groups/new">New group</Button>;
  return (
    <>
      <Head title="Recipients" actions={add} />
      <Ready load={groups}>{(rows) => rows.length === 0
        ? <Empty title="No recipients yet" action={add}>A group is a list of people. Type them in, paste them from a spreadsheet or import a CSV file.</Empty>
        : <Table rows={rows} id={(g) => g.id} search={(g) => g.name} placeholder="Search groups" sort={["modified", -1]} columns={[
          { key: "name", title: "Group", sort: (g) => g.name, cell: (g) => <a href={`/groups/${g.id}`}>{g.name}</a> },
          { key: "n", title: "People", class: "num shrink", sort: (g) => g.num_targets, cell: (g) => g.num_targets.toLocaleString("en-GB") },
          { key: "modified", title: "Changed", class: "nowrap", sort: (g) => g.modified_date, cell: (g) => fmtDate(g.modified_date) },
          { key: "actions", title: <span class="sr">Actions</span>, class: "shrink", cell: (g) => <RowActions name={g.name} what="group" href={`/groups/${g.id}`} copyHref={`/groups/new?copy=${g.id}`} remove={() => api.groups.remove(g.id)} reload={groups.reload} warning="Campaigns that already use this group keep their recipients." /> },
        ]} />}
      </Ready>
    </>
  );
}
