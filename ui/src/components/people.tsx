import { useEffect, useMemo, useState } from "preact/hooks";
import { api } from "../api.ts";
import { byName } from "../configs.ts";
import { errorText, plural } from "../lib.ts";
import { uniquePeople } from "../preflight.ts";
import type { GroupSummary, Person } from "../types.ts";
import { Dialog, Email, Table } from "../ui.tsx";

/** Loads the members of the chosen groups once each. */
export function usePeople(groups: GroupSummary[], names: string[]) {
  const [members, setMembers] = useState<Record<number, Person[]>>({});
  const [error, setError] = useState("");
  const ids = names.map((n) => byName(groups, n)?.id).filter((id) => id !== undefined);
  useEffect(() => {
    for (const id of ids.filter((i) => !(i in members))) {
      api.groups.get(id).then((g) => setMembers((m) => ({ ...m, [id]: g.targets ?? [] })), (e: unknown) => setError(errorText(e)));
    }
  }, [ids.join()]);
  const ready = ids.every((id) => id in members);
  const all = useMemo(() => ids.flatMap((id) => members[id] ?? []), [ids.join(), members]);
  return { ready, error, all, people: useMemo(() => uniquePeople(all), [all]) };
}

export function PeopleDialog({ people, onClose }: { people: Person[]; onClose: () => void }) {
  return (
    <Dialog title={plural(people.length, "recipient")} size="large" onClose={onClose}>
      <Table rows={people} id={(p) => p.email} search={(p) => `${p.email} ${p.first_name} ${p.last_name} ${p.position} ${p.phone}`} placeholder="Search people" columns={[
        { key: "email", title: "Email address", sort: (p) => p.email, cell: (p) => <Email address={p.email} /> },
        { key: "first", title: "First name", sort: (p) => p.first_name, cell: (p) => p.first_name },
        { key: "last", title: "Last name", sort: (p) => p.last_name, cell: (p) => p.last_name },
        { key: "position", title: "Position", sort: (p) => p.position, cell: (p) => p.position },
        { key: "phone", title: "Phone", cell: (p) => <span class="nowrap">{p.phone}</span> },
      ]} />
    </Dialog>
  );
}
