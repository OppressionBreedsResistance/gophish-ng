import { useState } from "preact/hooks";
import { api } from "../api.ts";
import { plural, useLoad } from "../lib.ts";
import { Button, Check, Dialog, Notice, Ready, toast } from "../ui.tsx";

/** Asks before the recipients of a completed campaign are made anonymous. */
export function RemoveDataDialog({ id, name, onClose, onDone }: { id: number; name: string; onClose: () => void; onDone: () => Promise<void> }) {
  const load = useLoad(() => api.campaigns.groups(id));
  const [groups, setGroups] = useState<number[]>([]);
  const remove = async () => {
    await api.campaigns.removePersonalData(id, groups);
    toast("Personal data removed");
    await onDone();
  };
  return (
    <Dialog title={`Remove personal data from “${name}”?`} onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button kind="danger" disabled={!load.data} onClick={remove}>Remove personal data</Button></>}>
      <p>Names, addresses, phone numbers, positions, IP addresses and everything people typed are deleted for good. How many people did what stays, but not who it was or when.</p>
      <Notice level="warn">Finish your report and export what you need first. The campaign can't be resumed afterwards.</Notice>
      <Ready load={load}>{(list) => list.length > 0 && (
        <div class="stack">
          <p>People of this campaign are also in these groups:</p>
          {list.map((g) => <Check key={g.id} label={`Delete the group “${g.name}” (${plural(g.num_targets, "person", "people")})`} hint={g.in_campaign < g.num_targets && `Only ${g.in_campaign.toLocaleString("en-GB")} of them ${g.in_campaign === 1 ? "is" : "are"} in this campaign.`} checked={groups.includes(g.id)} onChange={(on) => setGroups(on ? [...groups, g.id] : groups.filter((x) => x !== g.id))} />)}
        </div>
      )}</Ready>
      <p class="soft">Backups, exported files, data sent to webhooks and the logs of the server are not changed.</p>
    </Dialog>
  );
}
